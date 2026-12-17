package backuply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// RunJob triggers an existing Backuply job immediately with the cron-style
// invocation verified on 1.3.8, once per selected user:
//
//	backuply --backup --user=U --type=T --admin_backup=1 --schedule_id=ID --schedule_type=TYPE --auto=1
func (r *Real) RunJob(ctx context.Context, jobName string) (string, error) {
	if strings.TrimSpace(jobName) == "" {
		return "", errors.New("backuply: job name is required")
	}
	jobs, _, err := r.listJobsWithServers(ctx)
	if err != nil {
		return "", err
	}
	var jr *jobRecord
	for i := range jobs {
		if jobs[i].Name == jobName {
			jr = &jobs[i]
			break
		}
	}
	if jr == nil {
		return "", fmt.Errorf("backuply: job %q not found", jobName)
	}
	sid := strings.TrimSpace(jr.ScheduleID)
	if sid == "" || sid == "<nil>" {
		return "", fmt.Errorf("backuply: job %q has no schedule_id", jobName)
	}
	jtype := "full"
	if v, ok := jr.Raw["type"]; ok && v != nil && strings.TrimSpace(fmt.Sprint(v)) != "" {
		jtype = fmt.Sprint(v)
	}
	switch jtype {
	case "full", "home", "databases", "mail", "data", "custom":
	default:
		return "", fmt.Errorf("backuply: job %q has unsupported type %q", jobName, jtype)
	}
	stype := scheduleTypeOf(jr.Raw)
	users, err := r.jobUsers(ctx, jr.Raw)
	if err != nil {
		return "", err
	}
	if len(users) == 0 {
		return "", fmt.Errorf("backuply: job %q has no users to run", jobName)
	}
	var out strings.Builder
	for _, u := range users {
		args := []string{"--backup", "--user=" + u, "--type=" + jtype, "--admin_backup=1", "--schedule_id=" + sid}
		if stype != "" {
			args = append(args, "--schedule_type="+stype)
		}
		args = append(args, "--auto=1")
		o, stderr, err := r.run(ctx, args...)
		if o != "" {
			out.WriteString(o)
		}
		if err != nil {
			return out.String(), fmt.Errorf("backuply: run job %q for %s: %w: %s", jobName, u, err, truncate(strings.TrimSpace(stderr), 300))
		}
	}
	if out.Len() == 0 {
		return fmt.Sprintf("Job %s started for %d user(s)", jobName, len(users)), nil
	}
	return out.String(), nil
}

// scheduleTypeOf picks the Backuply --schedule_type value from a job record.
func scheduleTypeOf(raw map[string]any) string {
	for _, st := range []string{"hourly", "daily", "weekly", "monthly"} {
		for _, k := range []string{st + "_schedule", st} {
			if v, ok := raw[k]; ok && v != nil {
				s := strings.TrimSpace(fmt.Sprint(v))
				if s != "" && s != "0" && s != "false" && s != "<nil>" {
					return st
				}
			}
		}
	}
	return ""
}

// jobUsers resolves a job's selected_users into validated usernames. "all" or
// empty means every account Backuply lists.
func (r *Real) jobUsers(ctx context.Context, raw map[string]any) ([]string, error) {
	switch v := raw["selected_users"].(type) {
	case string:
		s := strings.TrimSpace(v)
		if s != "" && !strings.EqualFold(s, "all") && s != "<nil>" {
			if strings.HasPrefix(s, "[") {
				var arr []string
				if json.Unmarshal([]byte(s), &arr) == nil && len(arr) > 0 {
					return validRunUsers(arr), nil
				}
			}
			return validRunUsers(strings.Split(s, ",")), nil
		}
	case []any:
		arr := make([]string, 0, len(v))
		for _, x := range v {
			arr = append(arr, fmt.Sprint(x))
		}
		if len(arr) > 0 && !(len(arr) == 1 && strings.EqualFold(strings.TrimSpace(arr[0]), "all")) {
			return validRunUsers(arr), nil
		}
	case map[string]any:
		arr := make([]string, 0, len(v))
		for _, x := range v {
			arr = append(arr, fmt.Sprint(x))
		}
		if len(arr) > 0 {
			return validRunUsers(arr), nil
		}
	}
	accts, err := r.listAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("backuply: list accounts for run: %w", err)
	}
	users := make([]string, 0, len(accts))
	for _, a := range accts {
		users = append(users, a.Username)
	}
	return validRunUsers(users), nil
}

// validRunUsers keeps usernames that are safe to pass as --user=... values.
func validRunUsers(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		u := strings.TrimSpace(raw)
		if u == "" || len(u) > 64 || seen[u] || !validRunUser(u) {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	return out
}

func validRunUser(u string) bool {
	if strings.HasPrefix(u, "-") {
		return false
	}
	for _, r := range u {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			continue
		}
		return false
	}
	return true
}
