package backuply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/gbackup/gbackup/proto"
)

// The Backuply 1.3.x CLI exposes the admin panel's job actions through
// `backuply --api`. These are the real parameter names discovered on a live
// cPanel/WHM server (Backuply 1.3.8). Backuply keys schedules by their record
// key (the position in /var/backuply/conf/backup.json), not by schedule_id.
//
//	read    : backuply --api act=backup
//	create  : backuply --api act=add_backup schedule_backup=1 ...
//	edit    : backuply --api act=add_backup schedule_backup=1 edit_backup_schedule=<key> ...
//	enable  : backuply --api act=backup update_status=1 do=1 schedule_id=<key>
//	disable : backuply --api act=backup update_status=1 do=0 schedule_id=<key>
//	delete  : backuply --api act=backup remove_schedule=1 delete_record=<key>
//	run now : backuply --api act=backup backup_now=1 backup_id=<key>

// apiError extracts the error field from a JSON CLI response.
func apiError(raw string) string {
	var resp struct {
		Error json.RawMessage `json:"error"`
		Done  json.RawMessage `json:"done"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &resp); err != nil {
		return ""
	}
	if len(resp.Error) == 0 || string(resp.Error) == "null" {
		return ""
	}
	var list []string
	if err := json.Unmarshal(resp.Error, &list); err == nil && len(list) > 0 {
		return strings.Join(list, "; ")
	}
	var obj map[string]string
	if err := json.Unmarshal(resp.Error, &obj); err == nil && len(obj) > 0 {
		parts := make([]string, 0, len(obj))
		for k, v := range obj {
			parts = append(parts, k+": "+v)
		}
		return strings.Join(parts, "; ")
	}
	var s string
	if err := json.Unmarshal(resp.Error, &s); err == nil {
		return s
	}
	return string(resp.Error)
}

func apiDone(raw string) bool {
	var resp struct {
		Done json.RawMessage `json:"done"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &resp); err != nil {
		return false
	}
	return len(resp.Done) > 0 && string(resp.Done) != "null"
}

// jobSpec is the internal normalized job representation.
type jobSpec struct {
	JobName       string
	BackupMethod  string
	BackupType    string
	BackupServer  string
	BackupPath    string
	Schedule      string // daily | weekly | monthly | hourly | custom
	Cron          string // full 5-field cron when Schedule == custom or explicit
	Minute        string
	Hour          string
	Day           string
	Month         string
	Weekday       string
	Users         []string
	AllUsers      bool
	ExcludePaths  string
	MaxRetries    int
	RotationLimit int
	Enabled       bool
	AccountFilter string
	EditKey       string // record key when editing
}

func specFromMap(m map[string]any) jobSpec {
	s := jobSpec{Enabled: true}
	get := func(k string) string {
		if v, ok := m[k]; ok && v != nil {
			return strings.TrimSpace(fmt.Sprint(v))
		}
		return ""
	}
	s.JobName = get("job_name")
	if s.JobName == "" {
		s.JobName = get("backup_name")
	}
	s.BackupMethod = strings.ToLower(get("backup_method"))
	if s.BackupMethod == "" {
		s.BackupMethod = "compressed"
	}
	s.BackupType = strings.ToLower(get("backup_type"))
	if s.BackupType == "" {
		s.BackupType = "full"
	}
	s.BackupServer = get("backup_server")
	if s.BackupServer == "" {
		s.BackupServer = "-1"
	}
	s.BackupPath = get("backup_path")
	if s.BackupPath == "" {
		s.BackupPath = s.LocalPathFromAny(m)
	}
	s.Schedule = strings.ToLower(get("schedule"))
	s.Cron = get("cron")
	s.Minute, s.Hour, s.Day, s.Month, s.Weekday = get("minute"), get("hour"), get("day"), get("month"), get("weekday")
	s.ExcludePaths = joinAny(m["exclude_paths"])
	if s.ExcludePaths == "" {
		s.ExcludePaths = get("exclude_files")
	}
	s.AccountFilter = get("account_filter")
	if v, ok := m["max_retries"]; ok {
		s.MaxRetries = atoiSafe(fmt.Sprint(v))
	}
	if v, ok := m["rotation_limit"]; ok {
		s.RotationLimit = atoiSafe(fmt.Sprint(v))
	}
	if v, ok := m["enabled"]; ok {
		if b, ok := v.(bool); ok {
			s.Enabled = b
		}
	}
	users := strings.TrimSpace(get("users"))
	if users != "" && users != "all" {
		for _, u := range strings.Split(users, ",") {
			if u = strings.TrimSpace(u); u != "" {
				s.Users = append(s.Users, u)
			}
		}
	}
	s.AllUsers = len(s.Users) == 0
	return s
}

func (s jobSpec) LocalPathFromAny(m map[string]any) string {
	for _, k := range []string{"local_path", "local_backup_path"} {
		if v, ok := m[k]; ok && v != nil {
			if str := strings.TrimSpace(fmt.Sprint(v)); str != "" {
				return str
			}
		}
	}
	return "/backup"
}

// toArgs builds the `backuply --api` argv for add_backup / edit.
func (s jobSpec) toArgs() []string {
	args := []string{
		"--api", "act=add_backup", "schedule_backup=1",
		"backup_name=" + s.JobName,
		"type=" + s.BackupType,
		"backup_method=" + s.BackupMethod,
		"backup_server=" + s.BackupServer,
		"local_path=" + s.BackupPath,
	}
	if s.EditKey != "" {
		args = append(args, "edit_backup_schedule="+s.EditKey)
	}
	if s.AllUsers {
		args = append(args, "all_users=1")
	} else {
		args = append(args, "all_users=0", "selected_users="+strings.Join(s.Users, ","))
	}
	if s.RotationLimit > 0 {
		args = append(args, fmt.Sprintf("auto_backup_limit=%d", s.RotationLimit))
	}
	if s.MaxRetries > 0 {
		args = append(args, fmt.Sprintf("retry_limit=%d", s.MaxRetries))
	}
	if s.ExcludePaths != "" {
		args = append(args, "exclude_files="+s.ExcludePaths)
	}
	if s.AccountFilter != "" {
		args = append(args, "account_filters="+s.AccountFilter)
	}
	if s.Cron != "" {
		fields := strings.Fields(s.Cron)
		if len(fields) == 5 {
			args = append(args, "schedule_type=custom", "minute="+fields[0], "hour="+fields[1], "day="+fields[2], "month="+fields[3], "weekday="+fields[4])
			return args
		}
	}
	switch s.Schedule {
	case "hourly":
		args = append(args, "schedule_type=hourly",
			"minute="+defaultStr(s.Minute, "0"),
			"hour="+defaultStr(s.Hour, "*"),
			"day="+defaultStr(s.Day, "*"),
			"month="+defaultStr(s.Month, "*"),
			"weekday="+defaultStr(s.Weekday, "*"))
	case "weekly":
		args = append(args, "schedule_type=weekly",
			"minute="+defaultStr(s.Minute, "0"), "hour="+defaultStr(s.Hour, "0"),
			"day="+defaultStr(s.Day, "*"), "month="+defaultStr(s.Month, "*"),
			"weekday="+defaultStr(s.Weekday, "0"))
	case "monthly":
		args = append(args, "schedule_type=monthly",
			"minute="+defaultStr(s.Minute, "0"), "hour="+defaultStr(s.Hour, "0"),
			"day="+defaultStr(s.Day, "1"), "month="+defaultStr(s.Month, "*"),
			"weekday="+defaultStr(s.Weekday, "*"))
	default: // daily
		args = append(args, "schedule_type=daily",
			"minute="+defaultStr(s.Minute, "0"), "hour="+defaultStr(s.Hour, "0"),
			"day="+defaultStr(s.Day, "*"), "month="+defaultStr(s.Month, "*"),
			"weekday="+defaultStr(s.Weekday, "*"))
	}
	return args
}

func defaultStr(v, fb string) string {
	if strings.TrimSpace(v) == "" {
		return fb
	}
	return v
}

func joinAny(v any) string {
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
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

func atoiSafe(s string) int {
	n := 0
	for _, c := range strings.TrimSpace(s) {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// listJobs runs `backuply --api act=backup` and parses the job map. Backuply
// returns the jobs as an object keyed by record key (which may come back as a
// list when indices are contiguous). Both shapes are handled.
func (r *Real) listJobs(ctx context.Context) ([]jobRecord, error) {
	jobs, _, err := r.listJobsWithServers(ctx)
	return jobs, err
}

func (r *Real) listJobsWithServers(ctx context.Context) ([]jobRecord, map[string]backupServerLabel, error) {
	out, stderr, err := r.run(ctx, "--api", "act=backup")
	if err != nil {
		return nil, nil, fmt.Errorf("list jobs: %w: %s", err, truncate(strings.TrimSpace(stderr), 300))
	}
	return parseJobListFull(out)
}

type jobRecord struct {
	Key        string
	ScheduleID string
	Name       string
	Enabled    bool
	// BackupServerID is the numeric id Backuply stores for the job's backup
	// server ("-1" local, "N" remote), resolved from the display label the
	// CLI list prints ("Local (/backup)" or "NAME (path)"). Empty when unknown.
	BackupServerID string
	Spec           map[string]any
	Raw            map[string]any
}

type backupServerLabel struct {
	Name           string `json:"name"`
	Type           string `json:"type"`
	BackupLocation string `json:"backup_location"`
}

// localPathFromLabel extracts the path from Backuply's "Local (/backup)" job
// label; it returns "" when the label carries no path.
func localPathFromLabel(label string) string {
	l := strings.TrimSpace(label)
	low := strings.ToLower(l)
	if !strings.HasPrefix(low, "local (") || !strings.HasSuffix(l, ")") {
		return ""
	}
	return strings.TrimSpace(l[len("local (") : len(l)-1])
}

// destinationsFromJobs builds the destination inventory: distinct local paths
// used by local jobs plus every remote backup server from `--api act=backup`.
// Only name/type/location are copied — the API response also contains
// credentials (tokens, secrets) which must never leave the adapter.
func destinationsFromJobs(jobs []jobRecord, servers map[string]backupServerLabel) []proto.Destination {
	out := []proto.Destination{}
	seenLocal := map[string]bool{}
	for _, j := range jobs {
		if j.BackupServerID != "-1" {
			continue
		}
		p := localPathFromLabel(fmt.Sprint(j.Raw["backup_server"]))
		if p == "" {
			if v, ok := j.Raw["local_backup_path"]; ok && v != nil {
				p = strings.TrimSpace(fmt.Sprint(v))
			}
		}
		if p == "" || p == "<nil>" || seenLocal[p] {
			continue
		}
		seenLocal[p] = true
		out = append(out, proto.Destination{ID: "-1", Name: "Local", Type: "local", Location: p})
	}
	ids := make([]string, 0, len(servers))
	for id := range servers {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(a, b int) bool {
		na, ea := strconv.Atoi(ids[a])
		nb, eb := strconv.Atoi(ids[b])
		if ea == nil && eb == nil {
			return na < nb
		}
		return ids[a] < ids[b]
	})
	for _, id := range ids {
		sv := servers[id]
		out = append(out, proto.Destination{
			ID:       id,
			Name:     strings.TrimSpace(sv.Name),
			Type:     strings.TrimSpace(sv.Type),
			Location: strings.TrimSpace(sv.BackupLocation),
		})
	}
	return out
}

// resolveBackupServerID maps the display label printed by `backuply --api
// act=backup` back to the numeric id Backuply stores in backup.json. Remote
// servers are printed as "<name> (<path>)" and appear in the same response's
// backup_servers map keyed by id.
func resolveBackupServerID(label string, servers map[string]backupServerLabel) string {
	l := strings.TrimSpace(label)
	if l == "" || l == "<nil>" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(l), "local") {
		return "-1"
	}
	for id, sv := range servers {
		name := strings.TrimSpace(sv.Name)
		if name != "" && (l == name || strings.HasPrefix(l, name+" ")) {
			return id
		}
	}
	return ""
}

func parseJobList(out string) ([]jobRecord, error) {
	recs, _, err := parseJobListFull(out)
	return recs, err
}

func parseJobListFull(out string) ([]jobRecord, map[string]backupServerLabel, error) {
	var resp struct {
		Jobs    json.RawMessage              `json:"list_autobackup_crons"`
		Servers map[string]backupServerLabel `json:"backup_servers"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		return nil, nil, fmt.Errorf("parse job list: %w", err)
	}
	if len(resp.Jobs) == 0 || string(resp.Jobs) == "null" {
		return nil, resp.Servers, nil
	}
	var records []jobRecord
	add := func(key string, raw map[string]any) {
		rec := jobRecord{Key: key, Raw: raw}
		rec.ScheduleID = fmt.Sprint(raw["schedule_id"])
		rec.Name = fmt.Sprint(raw["backup_name"])
		enabled := true
		if v, ok := raw["schedule_status"]; ok {
			enabled = truthyValue(v)
		}
		rec.Enabled = enabled
		rec.Spec = normalizeJobSpec(raw)
		if v, ok := raw["backup_server"]; ok && v != nil {
			if id := resolveBackupServerID(fmt.Sprint(v), resp.Servers); id != "" {
				rec.BackupServerID = id
				rec.Spec["backup_server"] = id
			}
		}
		records = append(records, rec)
	}
	// Try object shape first.
	var obj map[string]map[string]any
	if err := json.Unmarshal(resp.Jobs, &obj); err == nil {
		// Preserve order by numeric key where possible.
		for i := 0; i < len(obj); i++ {
			if raw, ok := obj[fmt.Sprint(i)]; ok {
				add(fmt.Sprint(i), raw)
			}
		}
		seen := map[string]bool{}
		for i := 0; i < len(obj); i++ {
			seen[fmt.Sprint(i)] = true
		}
		for k, raw := range obj {
			if !seen[k] {
				add(k, raw)
			}
		}
		return records, resp.Servers, nil
	}
	var list []map[string]any
	if err := json.Unmarshal(resp.Jobs, &list); err == nil {
		for i, raw := range list {
			add(fmt.Sprint(i), raw)
		}
		return records, resp.Servers, nil
	}
	return nil, nil, errors.New("unrecognized job list shape")
}

func normalizeJobSpec(raw map[string]any) map[string]any {
	spec := map[string]any{}
	for k, v := range raw {
		if v != nil {
			spec[k] = v
		}
	}
	if v, ok := raw["backup_name"]; ok {
		spec["job_name"] = v
	}
	if v, ok := raw["cron"]; ok && v != nil {
		spec["cron"] = v
	}
	// Jobs created in the Backuply UI keep the cron inside the schedule map
	// (e.g. weekly_schedule.cron = "00 00 * * 0"), not at the top level.
	// Lift it so the hub's drift comparison sees the real schedule.
	if _, has := spec["cron"]; !has {
		for _, key := range []string{"weekly_schedule", "daily_schedule", "monthly_schedule", "hourly_schedule", "custom_schedule"} {
			m, ok := raw[key].(map[string]any)
			if !ok {
				continue
			}
			if c, ok := m["cron"]; ok && c != nil && strings.TrimSpace(fmt.Sprint(c)) != "" {
				spec["cron"] = c
				break
			}
		}
	}
	// backup_server comes back as "Local (/backup)" or "Local (\/backup)" in
	// the CLI list, while the raw record holds the numeric ID.
	if raw != nil {
		if v, ok := raw["local_backup_path"]; ok {
			spec["backup_path"] = v
		}
	}
	return spec
}

func truthyValue(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case int:
		return x != 0
	case int64:
		return x != 0
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return s == "1" || s == "true" || s == "yes" || s == "on" || s == "active" || s == "enabled"
	}
	return false
}

var runJobAllowedFlags = map[string]bool{
	"admin_enduser_backup": true, "backup": true, "auto": true, "type": true,
	"backup_method": true, "backup_server": true, "local_backup_path": true,
	"remote_backup": true, "max_bg_process": true, "retry_limit": true,
	"all_users": true, "rotation_limit": true, "schedule_id": true, "schedule_type": true,
	"exclude_files": true, "backup_contains": true, "user": true, "skip_softaculous": true,
	"backup_scheme": true, "skip_checks": true, "user_import": true,
}

var runJobValueRe = regexp.MustCompile(`^[A-Za-z0-9_./,@:=+%-]+$`)

// ParseCronJobArgs extracts and validates the cli.php argv from Backuply's own
// generated cron line for scheduleID. Only allowlisted flags and safe token
// values pass; the tokens are executed with argv (never a shell).
func ParseCronJobArgs(cronText, scheduleID string) ([]string, error) {
	if scheduleID == "" {
		return nil, errors.New("backuply: empty schedule id")
	}
	for _, line := range strings.Split(cronText, "\n") {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if i := strings.Index(l, ">>"); i >= 0 {
			l = strings.TrimSpace(l[:i])
		}
		l = strings.TrimSpace(strings.TrimSuffix(l, "2>&1"))
		if !strings.Contains(l, "--schedule_id="+scheduleID) {
			continue
		}
		fields := strings.Fields(l)
		idx := -1
		for i, f := range fields {
			if f == "cli.php" || strings.HasSuffix(f, "/cli.php") {
				idx = i
				break
			}
		}
		if idx < 0 || idx+1 >= len(fields) {
			return nil, errors.New("backuply: cron line has no cli.php arguments")
		}
		argv := make([]string, 0, len(fields)-idx-1)
		foundSID := false
		for _, f := range fields[idx+1:] {
			if !strings.HasPrefix(f, "--") {
				return nil, fmt.Errorf("backuply: unexpected token %q in cron line", f)
			}
			name, val, hasVal := strings.Cut(strings.TrimPrefix(f, "--"), "=")
			if !runJobAllowedFlags[name] {
				return nil, fmt.Errorf("backuply: cron flag %q is not allowed", name)
			}
			if hasVal {
				if len(val) > 512 || !runJobValueRe.MatchString(val) {
					return nil, fmt.Errorf("backuply: unsafe value for cron flag %q", name)
				}
				if name == "schedule_id" && val == scheduleID {
					foundSID = true
				}
			}
			argv = append(argv, f)
		}
		if foundSID {
			return argv, nil
		}
	}
	return nil, fmt.Errorf("backuply: no Backuply cron entry found for schedule %q", scheduleID)
}

// findJobCronArgs searches the cron directory for a regular file whose name
// starts with "backuply" containing a validated line for scheduleID.
func (r *Real) findJobCronArgs(scheduleID string) ([]string, error) {
	dir := r.opts.CronDir
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("backuply: read cron dir: %w", err)
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "backuply") || strings.Contains(name, "..") {
			continue
		}
		full := filepath.Join(dir, name)
		st, err := os.Lstat(full)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		f, err := os.Open(full)
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(f, 64<<10))
		_ = f.Close()
		if err != nil {
			continue
		}
		if argv, err := ParseCronJobArgs(string(data), scheduleID); err == nil {
			return argv, nil
		}
	}
	return nil, fmt.Errorf("backuply: no Backuply cron entry found for schedule %q", scheduleID)
}

// RunJob triggers an existing Backuply job now by replaying that job's own
// Backuply-generated cron invocation (cli.php --admin_enduser_backup ...) with
// argv — never a shell. Verified on 1.3.8: the cron line writes the archive to
// the job's destination and logs to admin_enduser_backup.log. (A plain
// `backuply --backup --schedule_id=... --auto=1` is NOT equivalent: it wrote
// to the data temp dir instead of the job's destination.)
func (r *Real) RunJob(ctx context.Context, jobName string) (string, error) {
	jobName = strings.TrimSpace(jobName)
	if jobName == "" {
		return "", errors.New("backuply: job name is required")
	}
	jobs, _, err := r.listJobsWithServers(ctx)
	if err != nil {
		return "", err
	}
	scheduleID := ""
	for _, j := range jobs {
		if j.Name == jobName {
			scheduleID = strings.TrimSpace(j.ScheduleID)
			break
		}
	}
	if scheduleID == "" || scheduleID == "<nil>" {
		return "", fmt.Errorf("backuply: job %q not found or has no schedule_id", jobName)
	}
	argv, err := r.findJobCronArgs(scheduleID)
	if err != nil {
		return "", err
	}
	out, stderr, err := r.opts.Exec(ctx, r.opts.BackuplyPHP, append([]string{r.opts.BackuplyCLI}, argv...)...)
	if err != nil {
		return out, fmt.Errorf("backuply: run job %q: %w: %s", jobName, err, truncate(strings.TrimSpace(stderr), 300))
	}
	return out, nil
}
