package backuply

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gbackup/gbackup/proto"
)

var (
	versionRe = regexp.MustCompile(`(?i)v?(\d+\.\d+(?:\.\d+)?)`)
	// Matches a row like: demo  daily-full  full  completed  2026-12-16 01:00  1.8 GB
	runRowRe = regexp.MustCompile(`^(\S+)\s+(\S+)\s+(\S+)\s+(\S+)\s+(\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}(?::\d{2})?)\s*(.*)$`)
	// Also tolerate a row without the date (started missing).
	runRowNoDateRe = regexp.MustCompile(`^(\S+)\s+(\S+)\s+(\S+)\s+(completed|failed|running|pending|paused|success|error)\s+(.*)$`)
	taskPendingRe  = regexp.MustCompile(`(?i)(\d+)\s+pending`)
	taskRunningRe  = regexp.MustCompile(`(?i)(\d+)\s+running`)
	taskFailedRe   = regexp.MustCompile(`(?i)(\d+)\s+failed`)
	errorLineRe    = regexp.MustCompile(`(?i)\b(error|fatal|failed|exception|critical)\b`)
	logTimeRe      = regexp.MustCompile(`^\[?(\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}:\d{2})`)
)

// ParseVersion extracts the installed Backuply version from `backuply -v`.
func ParseVersion(out string) string {
	m := versionRe.FindStringSubmatch(out)
	if len(m) >= 2 {
		return m[1]
	}
	return ""
}

// ParseLicense parses the `key : value` output of `backuply -l`.
func ParseLicense(out string) proto.License {
	lic := proto.License{}
	for _, line := range strings.Split(out, "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(parts[0]))
		val := strings.TrimSpace(parts[1])
		switch {
		case strings.Contains(key, "type"):
			lic.Type = val
		case strings.Contains(key, "status"):
			lic.Status = val
		case strings.Contains(key, "licensed to"), strings.Contains(key, "licensee"), strings.Contains(key, "license ip"):
			lic.LicensedTo = val
		case strings.Contains(key, "valid till"), strings.Contains(key, "expiry"), strings.Contains(key, "valid until"), strings.Contains(key, "expires"):
			lic.ValidTill = normalizeDate(val)
		case strings.Contains(key, "updates till"), strings.Contains(key, "updates until"):
			lic.UpdatesTill = normalizeDate(val)
		}
	}
	return lic
}

// normalizeDate converts Backuply's DD/MM/YYYY into ISO YYYY-MM-DD; ISO values
// are returned unchanged.
func normalizeDate(s string) string {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"02/01/2006", "2/1/2006", "02-01-2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02")
		}
	}
	return s
}

// ParseLicenseStatus derives Active/Expired from the expiry date when the
// license output does not carry an explicit status line (Backuply Server 1.3.x
// prints Type/Expires/License IP only).
func ParseLicenseStatus(lic proto.License, now time.Time) string {
	if lic.Status != "" {
		return lic.Status
	}
	if lic.ValidTill != "" {
		if t, err := time.Parse("2006-01-02", lic.ValidTill); err == nil {
			if !now.After(t.Add(24 * time.Hour)) {
				return "Active"
			}
			return "Expired"
		}
	}
	return ""
}

var timeLayouts = []string{
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04",
	"2006-01-02T15:04",
	time.RFC3339,
	"02 Jan 2006 15:04",
}

// ParseTime tries a set of common Backuply timestamp layouts.
func ParseTime(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	for _, layout := range timeLayouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return &t
		}
	}
	return nil
}

// ParseBackupStatus parses `backuply --backup_status` output. It accepts both
// plain table output and the JSON emitted by `--recent`.
func ParseBackupStatus(out string) []proto.BackupRun {
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var row struct {
			User     string `json:"user"`
			Job      string `json:"job"`
			Type     string `json:"type"`
			Status   string `json:"status"`
			Started  string `json:"started"`
			Finished string `json:"finished"`
			Size     string `json:"size"`
		}
		if err := json.Unmarshal([]byte(trimmed), &row); err == nil && (row.Job != "" || row.User != "") {
			started := row.Started
			if started == "" {
				started = row.Finished
			}
			return []proto.BackupRun{makeRun(row.User, row.Job, row.Type, row.Status, started, row.Size)}
		}
	}
	var runs []proto.BackupRun
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(strings.ToUpper(line), "USER ") {
			continue
		}
		if m := runRowRe.FindStringSubmatch(line); m != nil {
			runs = append(runs, makeRun(m[1], m[2], m[3], m[4], m[5], strings.TrimSpace(m[6])))
			continue
		}
		if m := runRowNoDateRe.FindStringSubmatch(line); m != nil {
			runs = append(runs, makeRun(m[1], m[2], m[3], m[4], "", strings.TrimSpace(m[5])))
		}
	}
	return runs
}

// ParseBackupStatusJSON parses `backuply --backup_status --all --json`:
//
//	{"summary":{"running":0,"pending":0,"failed":1,"warnings":0,"successful":4},
//	 "tasks":{"failed":[{"actid":1,"action":"...","status_txt":"...","started":1797378095,
//	                    "ended":1797378096,"status":-1,"display_user":"root","status_label":"FAILED"}]}}
//
// Tasks in the "successful" bucket may include both the master process and
// per-user backup tasks (action "creating_backup_<user>").
func ParseBackupStatusJSON(out string) []proto.BackupRun {
	trimmed := strings.TrimSpace(out)
	if !strings.HasPrefix(trimmed, "{") {
		return nil
	}
	var doc struct {
		Tasks map[string][]struct {
			ActID        int    `json:"actid"`
			User         string `json:"user"`
			Action       string `json:"action"`
			StatusTxt    string `json:"status_txt"`
			Started      int64  `json:"started"`
			Ended        int64  `json:"ended"`
			Status       int    `json:"status"`
			DisplayUser  string `json:"display_user"`
			StatusLabel  string `json:"status_label"`
			Progress     int    `json:"progress"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(trimmed), &doc); err != nil {
		return nil
	}
	var runs []proto.BackupRun
	for bucket, list := range doc.Tasks {
		for _, t := range list {
			user := t.DisplayUser
			if user == "" {
				user = t.User
			}
			status := strings.ToLower(bucket)
			label := strings.ToLower(t.StatusLabel)
			switch {
			case strings.Contains(label, "fail") || t.Status < 0:
				status = "failed"
			case strings.Contains(label, "success") || t.Status == 100:
				status = "completed"
			case strings.Contains(label, "warn"):
				status = "warning"
			}
			// Derive the job name from the action (creating_backup_<user>) or use
			// the action itself for master processes.
			job := t.Action
			if strings.HasPrefix(t.Action, "creating_backup_") {
				job = "manual"
			}
			var started *time.Time
			if t.Started > 0 {
				ts := time.Unix(t.Started, 0).Local()
				started = &ts
			}
			startedRaw := ""
			if started != nil {
				startedRaw = started.Format("2006-01-02 15:04:05")
			}
			run := proto.BackupRun{
				ExternalKey: fmt.Sprintf("actid:%d", t.ActID),
				User:        user,
				Job:         job,
				Status:      status,
				StartedAt:   started,
				StartedRaw:  startedRaw,
			}
			runs = append(runs, run)
		}
	}
	return runs
}

func makeRun(user, job, typ, status, started, size string) proto.BackupRun {
	r := proto.BackupRun{
		User:       user,
		Job:        job,
		Type:       typ,
		Status:     strings.ToLower(status),
		StartedRaw: started,
		Size:       size,
		StartedAt:  ParseTime(started),
	}
	key := user + "|" + job
	if r.StartedRaw != "" {
		key += "|" + r.StartedRaw
	}
	r.ExternalKey = key
	return r
}

// ParseTaskDB extracts pending/running/failed counts from `--check_task_db`.
func ParseTaskDB(out string) (pending, running, failed int) {
	if m := taskPendingRe.FindStringSubmatch(out); m != nil {
		pending, _ = strconv.Atoi(m[1])
	}
	if m := taskRunningRe.FindStringSubmatch(out); m != nil {
		running, _ = strconv.Atoi(m[1])
	}
	if m := taskFailedRe.FindStringSubmatch(out); m != nil {
		failed, _ = strconv.Atoi(m[1])
	}
	return
}

// ParseLogErrors extracts error-like lines from a Backuply log tail.
func ParseLogErrors(source, out string, max int) []proto.LogError {
	if max <= 0 {
		max = 20
	}
	var errs []proto.LogError
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		// Skip table headers and benign "0 failed" summaries.
		if strings.HasPrefix(strings.ToUpper(line), "USER ") {
			continue
		}
		if !errorLineRe.MatchString(line) {
			continue
		}
		if regexp.MustCompile(`(?i)\b0\s+failed\b`).MatchString(line) {
			continue
		}
		e := proto.LogError{Source: source, Line: line}
		if m := logTimeRe.FindStringSubmatch(line); m != nil {
			e.At = ParseTime(m[1])
		}
		errs = append(errs, e)
	}
	// Keep the newest lines.
	if len(errs) > max {
		errs = errs[len(errs)-max:]
	}
	return errs
}

// ParseResticSnapshots parses `restic snapshots --json` into a count.
func ParseResticSnapshots(out string) (int, error) {
	var snaps []map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &snaps); err != nil {
		return 0, err
	}
	return len(snaps), nil
}
