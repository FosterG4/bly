package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// canonicalList normalizes a comma-separated string or a list into a sorted,
// trimmed, slash-preserving string list for drift comparison.
func canonicalList(v any) []string {
	var items []string
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		items = strings.Split(x, ",")
	case []string:
		items = append(items, x...)
	case []any:
		for _, e := range x {
			if e == nil {
				continue
			}
			items = append(items, fmt.Sprint(e))
		}
	default:
		items = strings.Split(fmt.Sprint(x), ",")
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		s := strings.TrimSpace(it)
		if s == "" {
			continue
		}
		// Users/items are case-insensitive identifiers; trailing slashes on
		// paths are not significant.
		s = strings.TrimRight(s, "/")
		if s == "" {
			s = "/"
		}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func listEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !strings.EqualFold(a[i], b[i]) {
			return false
		}
	}
	return true
}

func intValue(v any) (int, bool) {
	switch x := v.(type) {
	case nil:
		return 0, false
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		return int(x), true
	case string:
		x = strings.TrimSpace(x)
		if x == "" {
			return 0, false
		}
		n, err := strconv.Atoi(x)
		if err != nil {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

func fieldString(m map[string]any, keys ...string) (string, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			s := strings.TrimSpace(fmt.Sprint(v))
			if s != "" {
				return s, true
			}
		}
	}
	return "", false
}

// normalizeCron canonicalises a 5-field cron expression for comparison:
// whitespace is collapsed and zero-padded numbers ("00" vs "0") are made
// equal, because Backuply stores UI-created schedules as "00 00 * * 0".
func normalizeCron(s string) string {
	fields := strings.Fields(s)
	for i, f := range fields {
		fields[i] = canonicalCronField(f)
	}
	return strings.Join(fields, " ")
}

func canonicalCronField(f string) string {
	if len(f) < 2 {
		return f
	}
	for _, c := range f {
		if c < '0' || c > '9' {
			return f
		}
	}
	if t := strings.TrimLeft(f, "0"); t != "" {
		return t
	}
	return "0"
}

// expectedCron derives the cron Backuply should have for a template spec using
// the same defaults as the adapter's add_backup argument builder.
func expectedCron(spec map[string]any) string {
	if cron, ok := fieldString(spec, "cron"); ok {
		if f := strings.Fields(cron); len(f) == 5 {
			return normalizeCron(cron)
		}
	}
	sched, _ := fieldString(spec, "schedule")
	get := func(keys []string, def string) string {
		if s, ok := fieldString(spec, keys...); ok {
			return s
		}
		return def
	}
	switch strings.ToLower(sched) {
	case "hourly":
		return strings.Join([]string{
			get([]string{"minute"}, "0"),
			get([]string{"hour"}, "*"),
			get([]string{"day"}, "*"),
			get([]string{"month"}, "*"),
			get([]string{"weekday"}, "*"),
		}, " ")
	case "daily":
		return strings.Join([]string{
			get([]string{"minute"}, "0"),
			get([]string{"hour"}, "0"),
			get([]string{"day"}, "*"),
			get([]string{"month"}, "*"),
			get([]string{"weekday"}, "*"),
		}, " ")
	case "weekly":
		return strings.Join([]string{
			get([]string{"minute"}, "0"),
			get([]string{"hour"}, "0"),
			get([]string{"day"}, "*"),
			get([]string{"month"}, "*"),
			get([]string{"weekday"}, "0"),
		}, " ")
	case "monthly":
		return strings.Join([]string{
			get([]string{"minute"}, "0"),
			get([]string{"hour"}, "0"),
			get([]string{"day"}, "1"),
			get([]string{"month"}, "*"),
			get([]string{"weekday"}, "*"),
		}, " ")
	case "custom":
		return ""
	default:
		// The adapter's default branch is daily.
		return strings.Join([]string{
			get([]string{"minute"}, "0"),
			get([]string{"hour"}, "0"),
			get([]string{"day"}, "*"),
			get([]string{"month"}, "*"),
			get([]string{"weekday"}, "*"),
		}, " ")
	}
}

// jobSpecDiffs compares a desired template spec against an actual job spec as
// returned by an agent and returns human-readable differences.
func jobSpecDiffs(desired, actual map[string]any) []string {
	if desired == nil || actual == nil {
		return nil
	}
	var diffs []string
	strAliases := map[string][]string{
		"backup_method":  {"backup_method"},
		"backup_type":    {"backup_type", "type"},
		"backup_server":  {"backup_server"},
		"backup_path":    {"backup_path", "local_backup_path", "local_path"},
		"users":          {"users", "selected_users"},
		"account_filter": {"account_filter", "account_filters"},
	}
	for _, key := range []string{"backup_method", "backup_type", "backup_server", "backup_path", "users", "account_filter"} {
		want, ok := desired[key]
		if !ok || want == nil {
			continue
		}
		wantS := strings.TrimSpace(fmt.Sprint(want))
		if wantS == "" {
			continue
		}
		gotV, gotOK := any(nil), false
		for _, alias := range strAliases[key] {
			if v, ok := actual[alias]; ok && v != nil {
				gotV, gotOK = v, true
				break
			}
		}
		if !gotOK {
			continue
		}
		gotS := strings.TrimSpace(fmt.Sprint(gotV))
		// Lists such as users are compared order-insensitively.
		if key == "users" {
			if listEqual(canonicalList(wantS), canonicalList(gotS)) {
				continue
			}
		} else if strings.EqualFold(wantS, gotS) {
			continue
		} else if strings.TrimRight(wantS, "/") == strings.TrimRight(gotS, "/") {
			continue
		}
		diffs = append(diffs, fmt.Sprintf("%s: want %v, got %v", key, want, gotV))
	}

	// Schedule: compare the effective cron expression.
	if wantCron := expectedCron(desired); wantCron != "" {
		wantCron = normalizeCron(wantCron)
		if gotCron, ok := fieldString(actual, "cron"); ok {
			if normalizeCron(gotCron) != wantCron {
				diffs = append(diffs, fmt.Sprintf("schedule: want %q, got %q", wantCron, normalizeCron(gotCron)))
			}
		} else if gotSched, ok := fieldString(actual, "schedule"); ok {
			wantSched, _ := fieldString(desired, "schedule")
			if wantSched == "" && strings.Contains(wantCron, "*") {
				wantSched = "custom"
			}
			if !strings.EqualFold(wantSched, gotSched) {
				diffs = append(diffs, fmt.Sprintf("schedule: want %q, got %q", wantSched, gotSched))
			}
		}
	}

	// Exclude paths (sorted, comma separated on both sides).
	if want, ok := desired["exclude_paths"]; ok {
		wantL := canonicalList(want)
		var gotV any
		gotOK := false
		for _, alias := range []string{"exclude_files", "exclude_paths"} {
			if v, ok := actual[alias]; ok {
				gotV, gotOK = v, true
				break
			}
		}
		if gotOK || len(wantL) > 0 {
			gotL := canonicalList(gotV)
			if !listEqual(wantL, gotL) {
				diffs = append(diffs, fmt.Sprintf("exclude_paths: want %v, got %v", wantL, gotL))
			}
		}
	}

	// Retry limit (Backuply stores it as retry_limit, default 0).
	if wantV, ok := desired["max_retries"]; ok {
		want, okWant := intValue(wantV)
		if okWant {
			got := 0
			gotOK := false
			for _, alias := range []string{"max_retries", "retry_limit"} {
				if v, ok := actual[alias]; ok {
					if n, okN := intValue(v); okN {
						got, gotOK = n, true
						break
					}
				}
			}
			if !gotOK {
				got, gotOK = 0, true
			}
			if want != got {
				diffs = append(diffs, fmt.Sprintf("max_retries: want %d, got %d", want, got))
			}
		}
	}
	return diffs
}
