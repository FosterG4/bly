package backuply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gbackup/gbackup/proto"
)

// Adapter is the only interface the rest of the system uses for Backuply.
type Adapter interface {
	// Read-only state discovery.
	CollectState(ctx context.Context) (proto.Report, error)
	// Whitelisted control operations.
	ApplyJob(ctx context.Context, spec map[string]any) (string, error)
	DeleteJob(ctx context.Context, jobName string) (string, error)
	RunJob(ctx context.Context, jobName string) (string, error)
	BackupNow(ctx context.Context, user string) (string, error)
	SetJobEnabled(ctx context.Context, jobName string, enabled bool) (string, error)
	RefreshLicense(ctx context.Context) (string, error)
	Update(ctx context.Context) (string, error)
	UpdateSettings(ctx context.Context, softEmail, backupDataPath string) error
	CheckRestore(ctx context.Context, user, filename string) (RestoreCheckResult, error)
	Restore(ctx context.Context, user, filename string) (RestoreResult, error)
	// DownloadBackup fetches one archive via the local WHM session bridge and
	// returns the path of a temp file (caller removes it).
	DownloadBackup(ctx context.Context, user, filename, serverID string) (string, error)
	// Remote backup destination management (panel HTTP bridge).
	TestDestination(ctx context.Context, destID string) (string, error)
	DeleteDestination(ctx context.Context, destID string) (string, error)
	AddDestination(ctx context.Context, spec map[string]any) (string, error)
	// StartOAuth begins Backuply cloud OAuth; returns the provider consent URL.
	StartOAuth(ctx context.Context, provider, name, backupLocation, diskLimit, authCode string) (string, error)
}

// Real is the real Backuply adapter (CLI + optional API + read-only SQLite).
type Real struct {
	bridgeVerOnce sync.Once
	bridgeVerOK   bool
	bridgeVerText string
	observedVer   string
	opts          Options
	api           *APIClient
	sqlite        sqliteInspector

	lastCheckAt  time.Time
	lastCheckOk  bool
	lastCheckMsg string

	// Inventory snapshot (accounts, restore points); see inventorySnapshot.
	invMu      sync.Mutex
	invAt      time.Time
	invValid   bool
	accounts   []proto.Account
	restorePts []proto.RestorePoint
}

// NewReal builds a real adapter. Optional capabilities (API, SQLite, restic)
// are enabled only when configured.
func NewReal(opts Options) *Real {
	opts = opts.withDefaults()
	r := &Real{
		opts:   opts,
		sqlite: sqliteInspector{path: opts.SQLitePath},
	}
	if opts.APIURL != "" && opts.APIKey != "" {
		if api, err := NewAPIClient(opts); err == nil {
			r.api = api
		}
	}
	return r
}

func (r *Real) Capabilities() []string {
	caps := []string{"cli", "backup_status", "logs", "job_api", "job_cli"}
	if r.api != nil {
		caps = append(caps, "settings_api")
	}
	if r.opts.SQLitePath != "" {
		caps = append(caps, "sqlite_readonly")
	}
	if r.opts.ResticRepo != "" {
		caps = append(caps, "restic_integrity")
	}
	return caps
}

// run executes backuply with argv (never a shell string).
func (r *Real) run(ctx context.Context, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, r.opts.CommandTimeout)
	defer cancel()
	return r.opts.Exec(ctx, r.opts.BackuplyBin, args...)
}

func (r *Real) restic(ctx context.Context, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, r.opts.CommandTimeout)
	defer cancel()
	var env []string
	if r.opts.ResticPassword != "" {
		// Pass the password only to restic's own environment; never set it on
		// the agent process (other children must not inherit it).
		env = append(env, "RESTIC_PASSWORD="+r.opts.ResticPassword)
	}
	return r.opts.ExecWithEnv(ctx, r.opts.ResticBin, env, args...)
}

// ---- Read-only state discovery ------------------------------------------

func (r *Real) CollectState(ctx context.Context) (proto.Report, error) {
	now := r.opts.Now()
	rep := proto.Report{
		CollectedAt:  now,
		Adapter:      proto.AdapterInfo{Name: "backuply", Version: AdapterVersion, Mode: "real"},
		Capabilities: r.Capabilities(),
	}
	// Never fail the whole report because one probe failed.
	warn := func(format string, a ...any) {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf(format, a...))
	}

	rep.Inventory.Hostname = hostname()
	rep.Inventory.OS = osLabel()
	rep.Inventory.Panel = detectPanel()
	rep.Inventory.PanelVersion = detectPanelVersion(rep.Inventory.Panel)
	rep.Inventory.BackupDataPath = r.opts.BackupDataPath
	// Client-local UTC offset, used to evaluate Backuply cron schedules in the
	// server's own timezone (the hub may run in UTC).
	if _, off := now.Zone(); off != 0 {
		rep.Inventory.UTCOffsetMinutes = off / 60
	}

	if out, _, err := r.run(ctx, "-v"); err == nil {
		rep.Inventory.BackuplyVersion = ParseVersion(out)
		if rep.Inventory.BackuplyVersion == "" {
			rep.Inventory.BackuplyVersion = strings.TrimSpace(out)
		}
		r.observedVer = rep.Inventory.BackuplyVersion
	} else {
		warn("backuply -v failed: %v", err)
	}

	if out, _, err := r.run(ctx, "-l"); err == nil {
		rep.Inventory.License = ParseLicense(out)
		if rep.Inventory.License.Status == "" {
			rep.Inventory.License.Status = ParseLicenseStatus(rep.Inventory.License, now)
		}
	} else {
		warn("backuply -l failed: %v", err)
	}

	if out, _, err := r.run(ctx, "--backup_status", "--all", "--json"); err == nil {
		rep.BackupStatusRaw = truncate(out, 16<<10)
		rep.BackupRuns = ParseBackupStatusJSON(out)
		if len(rep.BackupRuns) == 0 {
			rep.BackupRuns = ParseBackupStatus(out)
		}
	} else {
		// Fall back to plain output for older versions.
		if out2, _, err2 := r.run(ctx, "--backup_status"); err2 == nil {
			rep.BackupStatusRaw = truncate(out2, 16<<10)
			rep.BackupRuns = ParseBackupStatus(out2)
		} else {
			warn("backuply --backup_status failed: %v", err)
		}
	}

	if out, _, err := r.run(ctx, "--check_task_db"); err == nil {
		rep.TaskDBRaw = truncate(out, 4<<10)
	} else {
		warn("backuply --check_task_db failed: %v", err)
	}

	// Jobs: prefer the Backuply CLI API (1.3.x `--api act=backup`); fall back
	// to read-only SQLite when the API is not available.
	if jobs, servers, err := r.listJobsWithServers(ctx); err == nil {
		rep.Destinations = destinationsFromJobs(jobs, servers)
		for _, jr := range jobs {
			enabled := jr.Enabled
			spec := map[string]any{}
			for k, v := range jr.Spec {
				spec[k] = v
			}
			spec["backup_path"] = jr.Raw["local_backup_path"]
			if v, ok := jr.Raw["default_local_path"]; ok && v != nil {
				spec["backup_path"] = v
			}
			if jr.BackupServerID != "" {
				// Display label resolved back to the numeric id (-1 local, N remote).
				spec["backup_server"] = jr.BackupServerID
			} else if v, ok := jr.Raw["backup_server"]; ok && v != nil {
				spec["backup_server"] = fmt.Sprint(v)
			}
			rep.Jobs = append(rep.Jobs, proto.ActualJob{
				Key:     jr.Key,
				Name:    jr.Name,
				Enabled: &enabled,
				Spec:    spec,
				Source:  "api",
			})
		}
	} else if r.opts.SQLitePath != "" {
		if rows, err := r.sqlite.inspectJobs(ctx); err == nil {
			for _, row := range rows {
				rep.Jobs = append(rep.Jobs, jobFromSQLite(row))
			}
		} else if !errors.Is(err, ErrNotConfigured) {
			warn("sqlite job inspection failed: %v", err)
		}
	} else {
		warn("job listing unavailable: %v", err)
	}

	// Accounts, destinations and restore points (inventory). Restore point
	// listing is cached by inventorySnapshot so it is not run every poll.
	{
		accts, dests, rps, invWarns := r.inventorySnapshot(ctx, rep.Destinations)
		for _, w := range invWarns {
			warn("%s", w)
		}
		rep.Accounts = accts
		rep.Destinations = dests
		rep.RestorePoints = rps
	}

	// Current Backuply settings (read-only, secrets removed by the allowlist).
	if st, err := r.collectSettings(ctx); err == nil {
		if len(st) > 0 {
			rep.Settings = st
		}
	} else {
		warn("backuply settings read failed: %v", err)
	}

	// Backuply tasks (includes cron and panel tasks, not only dashboard commands).
	if tasks, total, err := r.collectTasks(ctx); err == nil {
		rep.Tasks = tasks
		rep.TasksTotal = total
	} else {
		warn("backuply tasks read failed: %v", err)
	}

	// Backuply log tails (regular *.log files directly in the log dir only;
	// names allowlisted, symlinks refused, last 16 KiB / 200 lines per file).
	if logs, err := r.collectLogs(ctx); err == nil {
		rep.Logs = logs
	} else if !os.IsNotExist(err) {
		warn("backuply log read failed: %v", err)
	}

	// Errors from logs.
	for _, src := range []string{"error_log.log", "admin_backup.log", "admin_enduser_backup.log"} {
		path := filepath.Join(r.opts.LogDir, src)
		out, err := tailFile(path, 300)
		if err != nil {
			continue
		}
		rep.Errors = append(rep.Errors, ParseLogErrors(src, out, 10)...)
	}
	if len(rep.Errors) > 30 {
		rep.Errors = rep.Errors[len(rep.Errors)-30:]
	}

	// Disk usage of backup data path (and a sensible default).
	paths := []string{}
	if r.opts.BackupDataPath != "" {
		paths = append(paths, r.opts.BackupDataPath)
	}
	if r.opts.LogDir != "" {
		paths = append(paths, filepath.Dir(r.opts.LogDir))
	}
	for _, p := range paths {
		if d, ok := diskUsage(p); ok {
			rep.Disk = append(rep.Disk, d)
		}
	}

	// Restic integrity (only when configured and the repo exists locally).
	if r.opts.ResticRepo != "" {
		// Keep the summary on failure too, so the hub raises its restic alert.
		sum, err := r.resticSummary(ctx)
		rep.Restic = sum
		if err != nil {
			warn("restic check failed: %v", err)
		}
	}
	return rep, nil
}

func jobFromSQLite(row map[string]any) proto.ActualJob {
	j := proto.ActualJob{Source: "sqlite"}
	if v, ok := row["name"]; ok {
		j.Name = fmt.Sprint(v)
	}
	if j.Name == "" {
		if v, ok := row["job_name"]; ok {
			j.Name = fmt.Sprint(v)
		}
	}
	enabled := true
	if v, ok := row["enabled"]; ok {
		enabled = sqlBool(v)
	} else if v, ok := row["active"]; ok {
		enabled = sqlBool(v)
	} else if v, ok := row["status"]; ok {
		s := strings.ToLower(fmt.Sprint(v))
		enabled = s == "active" || s == "enabled" || s == "1" || s == "on"
	}
	j.Enabled = &enabled
	spec := map[string]any{}
	for k, v := range row {
		if k == "name" || k == "job_name" || k == "enabled" || k == "active" || k == "status" {
			continue
		}
		if v != nil {
			spec[k] = v
		}
	}
	if len(spec) > 0 {
		j.Spec = spec
	}
	if v, ok := row["last_run"]; ok && v != nil {
		if t := ParseTime(fmt.Sprint(v)); t != nil {
			j.LastRun = &proto.JobRun{At: t}
		}
	}
	return j
}

func sqlBool(v any) bool {
	switch x := v.(type) {
	case int64:
		return x != 0
	case bool:
		return x
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return s == "1" || s == "true" || s == "yes" || s == "on" || s == "enabled"
	}
	return false
}

func (r *Real) resticSummary(ctx context.Context) (*proto.ResticSummary, error) {
	sum := &proto.ResticSummary{Ok: true}
	out, stderr, err := r.restic(ctx, "-r", r.opts.ResticRepo, "snapshots", "--json")
	if err != nil {
		sum.Ok = false
		sum.Message = truncate(strings.TrimSpace(stderr+out), 500)
		return sum, err
	}
	n, err := ParseResticSnapshots(out)
	if err != nil {
		sum.Ok = false
		sum.Message = "cannot parse restic snapshots JSON"
		return sum, err
	}
	sum.Snapshots = n
	// `restic check` is expensive; run only when the interval elapsed.
	now := r.opts.Now()
	if r.lastCheckAt.IsZero() || now.Sub(r.lastCheckAt) >= r.opts.ResticCheckInterval {
		checkOut, checkErr, checkRunErr := r.restic(ctx, "-r", r.opts.ResticRepo, "check")
		r.lastCheckAt = now
		r.lastCheckOk = checkRunErr == nil
		if checkRunErr != nil {
			r.lastCheckMsg = truncate(strings.TrimSpace(checkErr+checkOut), 500)
		} else {
			r.lastCheckMsg = ""
		}
	}
	sum.Ok = r.lastCheckOk
	sum.Message = r.lastCheckMsg
	if !r.lastCheckAt.IsZero() {
		t := r.lastCheckAt
		sum.LastCheckAt = &t
	}
	return sum, nil
}

// ---- Control operations --------------------------------------------------

// ApplyJob creates or updates a backup job via the Backuply CLI job API
// (`backuply --api act=add_backup`). Existing jobs with the same backup_name
// are edited in place; otherwise a new schedule is created.
func (r *Real) ApplyJob(ctx context.Context, spec map[string]any) (string, error) {
	js := specFromMap(spec)
	if js.JobName == "" {
		return "", errors.New("backuply: job_name is required")
	}
	// If a job with this name already exists, edit it by record key.
	// Without the list we cannot tell create from edit, so fail rather than
	// risk a duplicate schedule.
	existing, err := r.listJobs(ctx)
	if err != nil {
		return "", fmt.Errorf("backuply job apply: %w", err)
	}
	for _, jr := range existing {
		if jr.Name == js.JobName {
			js.EditKey = jr.Key
			break
		}
	}
	if (js.Schedule == "custom" || js.Cron != "") && len(strings.Fields(js.Cron)) != 5 {
		return "", errors.New("backuply: cron must have 5 fields")
	}
	args := js.toArgs()
	out, stderr, err := r.run(ctx, args...)
	if err != nil {
		msg := apiError(out)
		if msg == "" {
			msg = strings.TrimSpace(stderr + " " + out)
		}
		return "", fmt.Errorf("backuply job apply failed: %s", truncate(msg, 400))
	}
	if msg := apiError(out); msg != "" {
		return "", fmt.Errorf("backuply job apply rejected: %s", msg)
	}
	if !apiDone(out) {
		return "", fmt.Errorf("backuply job apply failed: %s", truncate(strings.TrimSpace(out), 400))
	}
	// Backuply 1.3.8's CLI ignores selected_users/all_users for scheduled jobs
	// (it always stores "all"). Verify the per-user selection actually stuck so
	// the operator is not told a job is applied while drift will keep flagging it.
	if len(js.Users) > 0 {
		want := strings.Join(js.Users, ",")
		jobs, lerr := r.listJobs(ctx)
		if lerr != nil {
			// The apply itself succeeded, but the per-user check could not run.
			// Say so instead of reporting a clean success.
			return fmt.Sprintf("job %q applied, but per-user selection could not be verified: %v. Check the job in Backuply before relying on it; Backuply 1.3.8 CLI ignores selected_users for scheduled jobs", js.JobName, lerr), nil
		}
		if lerr == nil {
			for _, jr := range jobs {
				if jr.Name != js.JobName {
					continue
				}
				got := selectedUsersValue(jr.Raw["selected_users"])
				if got != "" && got != "all" && !usersEqual(got, want) {
					return "", fmt.Errorf("job %q saved but Backuply did not apply per-user selection (selected_users=%q, want %q); Backuply 1.3.8 CLI ignores selected_users for scheduled jobs — create a Backuply Account Filter and use account_filter, or use backup_now for a single user", js.JobName, got, want)
				}
				if got == "all" {
					return "", fmt.Errorf("job %q saved but Backuply ignored per-user selection (selected_users=all, want %q); Backuply 1.3.8 CLI ignores selected_users for scheduled jobs — create a Backuply Account Filter and use account_filter, or use backup_now for a single user", js.JobName, want)
				}
			}
		}
	}
	if js.EditKey != "" {
		return fmt.Sprintf("job %q updated (key %s)", js.JobName, js.EditKey), nil
	}
	return fmt.Sprintf("job %q created", js.JobName), nil
}

// selectedUsersValue normalizes Backuply's selected_users field, which may be
// a comma-separated string or a JSON array of usernames.
func selectedUsersValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			if s := strings.TrimSpace(fmt.Sprint(e)); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ",")
	case []string:
		return strings.Join(x, ",")
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
}

func usersEqual(a, b string) bool {
	norm := func(s string) string {
		parts := strings.Split(s, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	return norm(a) == norm(b)
}

// DeleteJob removes a backup job by name via the CLI job API.
func (r *Real) DeleteJob(ctx context.Context, jobName string) (string, error) {
	jobs, err := r.listJobs(ctx)
	if err != nil {
		return "", err
	}
	for _, jr := range jobs {
		if jr.Name == jobName {
			out, stderr, err := r.run(ctx, "--api", "act=backup", "remove_schedule=1", "delete_record="+jr.Key)
			if err != nil {
				return "", fmt.Errorf("delete job: %w: %s", err, truncate(strings.TrimSpace(stderr+out), 300))
			}
			if msg := apiError(out); msg != "" {
				return "", fmt.Errorf("delete job rejected: %s", msg)
			}
			return fmt.Sprintf("job %q deleted (key %s)", jobName, jr.Key), nil
		}
	}
	return "", fmt.Errorf("backuply: job %q not found", jobName)
}

// BackupNow triggers a manual backup for one account. The documented CLI is
// `backuply --backup --user=USER --type=TYPE --admin_backup=1`.
func (r *Real) BackupNow(ctx context.Context, user string) (string, error) {
	if !validUser(user) {
		return "", errors.New("backuply: invalid username")
	}
	args := []string{
		"--backup", "--user=" + user, "--type=full", "--admin_backup=1",
		"--backup_method=compressed", "--backup_server=-1",
	}
	if r.opts.BackupDataPath != "" {
		args = append(args, "--local_backup_path="+r.opts.BackupDataPath)
	} else {
		args = append(args, "--local_backup_path=/backup")
	}
	// Long running: bounded by the caller's deadline, not CommandTimeout.
	out, stderr, err := r.opts.Exec(ctx, r.opts.BackuplyBin, args...)
	if err != nil {
		return out + stderr, err
	}
	combined := strings.TrimSpace(out + "\n" + stderr)
	// Backuply exits 0 when the account does not exist and silently skips the
	// backup. Report that as an error so a phantom successful run is not
	// recorded in monitoring.
	lower := strings.ToLower(combined)
	if strings.Contains(lower, "does not exist on this server") || strings.Contains(lower, "skipping backup") {
		return combined, fmt.Errorf("backuply: backup was skipped: %s", truncate(tailLines(combined, 3), 300))
	}
	return combined, nil
}

// SetJobEnabled toggles a job by name via `backuply --api act=backup`.
func (r *Real) SetJobEnabled(ctx context.Context, jobName string, enabled bool) (string, error) {
	jobs, err := r.listJobs(ctx)
	if err != nil {
		return "", err
	}
	for _, jr := range jobs {
		if jr.Name != jobName {
			continue
		}
		do := "0"
		if enabled {
			do = "1"
		}
		out, stderr, err := r.run(ctx, "--api", "act=backup", "update_status=1", "do="+do, "schedule_id="+jr.Key)
		if err != nil {
			return "", fmt.Errorf("toggle job: %w: %s", err, truncate(strings.TrimSpace(stderr+out), 300))
		}
		if msg := apiError(out); msg != "" {
			return "", fmt.Errorf("toggle job rejected: %s", msg)
		}
		return fmt.Sprintf("job %q (key %s) enabled=%v", jobName, jr.Key, enabled), nil
	}
	return "", fmt.Errorf("backuply: job %q not found", jobName)
}

// RefreshLicense runs the documented maintenance command.
func (r *Real) RefreshLicense(ctx context.Context) (string, error) {
	out, stderr, err := r.run(ctx, "--refresh-license")
	return strings.TrimSpace(out + stderr), err
}

// Update runs the documented update command.
func (r *Real) Update(ctx context.Context) (string, error) {
	out, stderr, err := r.opts.Exec(ctx, r.opts.BackuplyBin, "--update")
	return strings.TrimSpace(out + stderr), err
}

// UpdateSettings calls the one documented Admin API endpoint.
func (r *Real) UpdateSettings(ctx context.Context, softEmail, backupDataPath string) error {
	return r.updateSettingsViaPanel(ctx, softEmail, backupDataPath)
}

// ---- helpers -------------------------------------------------------------

func validUser(u string) bool {
	if u == "" || len(u) > 64 {
		return false
	}
	for _, c := range u {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

func hostname() string {
	h, _ := os.Hostname()
	return h
}

func osLabel() string {
	if b, err := os.ReadFile("/etc/os-release"); err == nil {
		if name := parseOSRelease(string(b)); name != "" {
			return name
		}
	}
	return runtime.GOOS + "/" + runtime.GOARCH
}

// parseOSRelease returns the human-readable distribution from os-release
// content (PRETTY_NAME, falling back to NAME + VERSION_ID).
func parseOSRelease(content string) string {
	val := func(key string) string {
		for _, line := range strings.Split(content, "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, key+"=") {
				continue
			}
			v := strings.TrimPrefix(line, key+"=")
			return strings.Trim(v, "\"'")
		}
		return ""
	}
	if pretty := strings.TrimSpace(val("PRETTY_NAME")); pretty != "" {
		return pretty
	}
	name := strings.TrimSpace(val("NAME"))
	ver := strings.TrimSpace(val("VERSION_ID"))
	if name == "" {
		return ""
	}
	if ver != "" {
		return name + " " + ver
	}
	return name
}

// detectPanelVersion reads the installed panel's version file when there is
// one (cPanel stores it in /usr/local/cpanel/version).
func detectPanelVersion(panel string) string {
	var path string
	switch panel {
	case "cpanel":
		path = "/usr/local/cpanel/version"
	default:
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func detectPanel() string {
	for path, name := range map[string]string{
		"/usr/local/cpanel":      "cpanel",
		"/usr/local/directadmin": "directadmin",
		"/usr/local/webuzo":      "webuzo",
	} {
		if _, err := os.Stat(path); err == nil {
			return name
		}
	}
	return ""
}

func tailFile(path string, lines int) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	// Logs can be huge: read at most the last 256 KiB.
	const window = 256 << 10
	if st, err := f.Stat(); err == nil && st.Size() > window {
		if _, err := f.Seek(-window, io.SeekEnd); err != nil {
			return "", err
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, window))
	if err != nil {
		return "", err
	}
	parts := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(parts) > lines {
		parts = parts[len(parts)-lines:]
	}
	return strings.Join(parts, "\n"), nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "") + "\n[truncated]"
}

// resolveExisting walks up to the nearest existing parent so a not-yet-created
// backup path still produces a disk reading.
func resolveExisting(path string) string {
	probe := path
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(probe); err == nil {
			return probe
		}
		next := filepath.Dir(probe)
		if next == probe {
			return path
		}
		probe = next
	}
	return probe
}

// SortedCapabilities is useful in tests.
func SortedCapabilities(caps []string) []string {
	out := append([]string(nil), caps...)
	sort.Strings(out)
	return out
}

// MarshalJSONString is a small helper for tests that need stable JSON args.
func MarshalJSONString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
