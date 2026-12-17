package main

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	jobNameRe     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _().-]{0,127}$`)
	jobPathRe     = regexp.MustCompile(`^/[A-Za-z0-9_./-]{0,199}$`)
	jobNumRe      = regexp.MustCompile(`^-?[0-9]{1,9}$`)
	jobCronRe     = regexp.MustCompile(`^[0-9A-Za-z*/,:-]{1,20}$`)
	jobUserListRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}(,[A-Za-z0-9_.-]{1,64})*$`)
	jobFilterRe   = regexp.MustCompile(`^[A-Za-z0-9_., -]{0,128}$`)
)

// sanitizeJobSpec validates and normalizes a job spec submitted with save_job.
// Only allowlisted keys survive; unknown keys are rejected loudly so the
// dashboard and agent cannot drift on field names. Values become argv tokens on
// the agent (`backuply --api act=add_backup ...`), so every field is pattern
// checked here at the trust boundary.
func sanitizeJobSpec(in map[string]any) (map[string]any, error) {
	if len(in) == 0 {
		return nil, errors.New("spec is required for save_job")
	}
	allowed := map[string]bool{
		"job_name": true, "backup_method": true, "backup_type": true,
		"backup_server": true, "backup_path": true, "schedule": true, "cron": true,
		"minute": true, "hour": true, "day": true, "month": true, "weekday": true,
		"users": true, "exclude_paths": true, "max_retries": true,
		"rotation_limit": true, "enabled": true, "account_filter": true,
	}
	for k := range in {
		if !allowed[k] {
			return nil, fmt.Errorf("spec.%s is not a supported field", k)
		}
	}
	str := func(k string) string {
		v, ok := in[k]
		if !ok || v == nil {
			return ""
		}
		return strings.TrimSpace(fmt.Sprint(v))
	}
	clean := map[string]any{}

	name := str("job_name")
	if name == "" {
		return nil, errors.New("spec.job_name is required")
	}
	if !jobNameRe.MatchString(name) {
		return nil, errors.New("spec.job_name has invalid characters (letters, digits, space, _ - . ( ) only, max 128)")
	}
	clean["job_name"] = name

	method := strings.ToLower(str("backup_method"))
	if method == "" {
		method = "compressed"
	}
	if method != "compressed" && method != "incremental" {
		return nil, errors.New("spec.backup_method must be compressed or incremental")
	}
	clean["backup_method"] = method

	typ := strings.ToLower(str("backup_type"))
	if typ == "" {
		typ = "full"
	}
	switch typ {
	case "full", "home", "data", "mail", "directory", "custom":
	default:
		return nil, errors.New("spec.backup_type must be full, home, data, mail, directory or custom")
	}
	clean["backup_type"] = typ

	server := str("backup_server")
	if server == "" {
		server = "-1"
	}
	if !jobNumRe.MatchString(server) {
		return nil, errors.New("spec.backup_server must be a numeric server id (-1 for local)")
	}
	clean["backup_server"] = server

	path := str("backup_path")
	if path == "" {
		path = "/backup"
	}
	if !jobPathRe.MatchString(path) || strings.Contains(path, "..") {
		return nil, errors.New("spec.backup_path must be an absolute path of letters, digits, _ . / - (max 200)")
	}
	clean["backup_path"] = path

	cron := str("cron")
	sched := strings.ToLower(str("schedule"))
	if sched == "" {
		if cron != "" {
			sched = "custom"
		} else {
			sched = "daily"
		}
	}
	if cron != "" {
		fields := strings.Fields(cron)
		if len(fields) != 5 {
			return nil, errors.New("spec.cron must have 5 fields")
		}
		for _, f := range fields {
			if !jobCronRe.MatchString(f) {
				return nil, errors.New("spec.cron has invalid characters")
			}
		}
		clean["cron"] = strings.Join(fields, " ")
		clean["schedule"] = "custom"
	} else {
		switch sched {
		case "daily", "weekly", "monthly", "hourly":
		case "custom":
			return nil, errors.New("spec.cron is required when schedule is custom")
		default:
			return nil, errors.New("spec.schedule must be hourly, daily, weekly, monthly or custom")
		}
		clean["schedule"] = sched
		defaults := map[string]string{"minute": "0", "hour": "0", "day": "*", "month": "*", "weekday": "*"}
		switch sched {
		case "weekly":
			defaults["weekday"] = "0"
		case "monthly":
			defaults["day"] = "1"
		case "hourly":
			defaults["hour"] = "*"
		}
		for _, k := range []string{"minute", "hour", "day", "month", "weekday"} {
			v := str(k)
			if v == "" {
				v = defaults[k]
			}
			if !jobCronRe.MatchString(v) {
				return nil, fmt.Errorf("spec.%s has invalid characters", k)
			}
			clean[k] = v
		}
	}

	users := str("users")
	if users == "" || strings.EqualFold(users, "all") {
		clean["users"] = "all"
	} else {
		if !jobUserListRe.MatchString(users) {
			return nil, errors.New("spec.users must be 'all' or comma-separated usernames")
		}
		clean["users"] = users
	}

	if ex := str("exclude_paths"); ex != "" {
		if len(ex) > 2000 || strings.ContainsAny(ex, "\r\n\x00") {
			return nil, errors.New("spec.exclude_paths is too long or has control characters")
		}
		clean["exclude_paths"] = ex
	}
	if af := str("account_filter"); af != "" {
		if !jobFilterRe.MatchString(af) {
			return nil, errors.New("spec.account_filter has invalid characters")
		}
		clean["account_filter"] = af
	}
	for _, k := range []string{"max_retries", "rotation_limit"} {
		v, ok := in[k]
		if !ok || v == nil || fmt.Sprint(v) == "" {
			continue
		}
		n, err := specInt(v)
		if err != nil {
			return nil, fmt.Errorf("spec.%s must be an integer", k)
		}
		if k == "max_retries" && (n < 0 || n > 100) {
			return nil, errors.New("spec.max_retries must be 0..100")
		}
		if k == "rotation_limit" && (n < 0 || n > 365) {
			return nil, errors.New("spec.rotation_limit must be 0..365")
		}
		if n > 0 {
			clean[k] = n
		}
	}
	enabled := true
	if v, ok := in["enabled"]; ok {
		b, ok := v.(bool)
		if !ok {
			return nil, errors.New("spec.enabled must be a boolean")
		}
		enabled = b
	}
	clean["enabled"] = enabled
	return clean, nil
}

func specInt(v any) (int, error) {
	switch x := v.(type) {
	case float64:
		if x != float64(int(x)) {
			return 0, errors.New("not an integer")
		}
		return int(x), nil
	case int:
		return x, nil
	case string:
		return strconv.Atoi(strings.TrimSpace(x))
	}
	return 0, errors.New("not a number")
}
