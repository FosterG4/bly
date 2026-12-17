package backuply

import (
	"bytes"
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gbackup/gbackup/proto"
)

// ParseTasksJSON parses `backuply --api act=tasks`.
//
// Verified 1.3.8 shape:
//
//	{"tasks": {"<actid>": {actid, uuid, user, display_user, action, action_txt,
//	   status, status_txt, progress, created, started, updated, ended, logs}},
//	 "num_res": 1319, "cur_page": 0, "title": "Admin Panel"}
//
// `tasks` is a dict keyed by actid (a plain list is also accepted). Returns the
// newest tasks first (numeric actid descending) capped at limit, plus the total
// number of tasks Backuply reports (num_res).
func ParseTasksJSON(raw []byte, limit int) ([]proto.Task, int) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, 0
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, 0
	}
	total := intOfAny(doc["num_res"])
	var items []map[string]any
	switch t := doc["tasks"].(type) {
	case map[string]any:
		for k, v := range t {
			m, ok := v.(map[string]any)
			if !ok {
				continue
			}
			if _, has := m["actid"]; !has {
				m["actid"] = k
			}
			items = append(items, m)
		}
	case []any:
		for _, v := range t {
			if m, ok := v.(map[string]any); ok {
				items = append(items, m)
			}
		}
	}
	out := make([]proto.Task, 0, len(items))
	for _, m := range items {
		out = append(out, proto.Task{
			ActID:       taskStr(m["actid"], 32),
			UUID:        taskStr(m["uuid"], 64),
			User:        taskStr(m["user"], 120),
			DisplayUser: taskStr(m["display_user"], 120),
			Action:      taskStr(m["action"], 200),
			ActionTxt:   taskStr(m["action_txt"], 200),
			Status:      taskStr(m["status"], 32),
			StatusTxt:   taskStr(m["status_txt"], 300),
			Progress:    taskStr(m["progress"], 16),
			Created:     taskTime(m["created"]),
			Started:     taskTime(m["started"]),
			Updated:     taskTime(m["updated"]),
			Ended:       taskTime(m["ended"]),
			Logs:        taskLogs(m["logs"]),
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return actIDNewer(out[i].ActID, out[j].ActID) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	if total == 0 {
		total = len(out)
	}
	return out, total
}

// taskStr converts a JSON value to a trimmed, control-stripped string.
func taskStr(v any, max int) string {
	var s string
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		s = x
	case json.Number:
		s = x.String()
	case float64:
		s = strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			s = "1"
		} else {
			s = "0"
		}
	default:
		return ""
	}
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s))
	if len(s) > max {
		s = s[:max]
	}
	return s
}

// taskTime turns unix-second timestamps (number or numeric string) into
// RFC3339 UTC. Other values are Backuply display strings that can contain HTML
// markup (e.g. "<b> Today </b> at 2:20 am"); tags are stripped so only text
// reaches the hub and UI.
func taskTime(v any) string {
	s := taskStr(v, 120)
	if s == "" || s == "0" {
		return ""
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 1_000_000_000 {
		return time.Unix(n, 0).UTC().Format(time.RFC3339)
	}
	s = stripHTMLTags(s)
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

// stripHTMLTags removes <...> segments from an untrusted display string.
func stripHTMLTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func taskLogs(v any) string {
	s := taskStr(v, 4000)
	if len(s) > 3000 {
		s = s[:3000]
	}
	return s
}

// actIDNewer reports whether a is newer than b by numeric actid (string
// comparison as fallback).
func actIDNewer(a, b string) bool {
	ai, aerr := strconv.ParseInt(a, 10, 64)
	bi, berr := strconv.ParseInt(b, 10, 64)
	if aerr == nil && berr == nil {
		return ai > bi
	}
	return a > b
}

func intOfAny(v any) int {
	switch x := v.(type) {
	case json.Number:
		n, _ := strconv.Atoi(x.String())
		return n
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	}
	return 0
}

// collectTasks reads the Backuply task list (includes cron and panel tasks).
func (r *Real) collectTasks(ctx context.Context) ([]proto.Task, int, error) {
	out, _, err := r.run(ctx, "--api", "act=tasks")
	if err != nil {
		return nil, 0, err
	}
	tasks, total := ParseTasksJSON([]byte(out), 50)
	return tasks, total, nil
}
