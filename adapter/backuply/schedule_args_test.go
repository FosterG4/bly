package backuply

import (
	"strings"
	"testing"
)

// The drift package derives the effective cron from schedule fields and must
// agree with what toArgs sends. Hourly must include every schedule field with
// its adapter default so Backuply keeps them at "*" (observed on 1.3.8).
func TestToArgsHourlyDefaultsMatchDrift(t *testing.T) {
	s := jobSpec{JobName: "h", BackupMethod: "compressed", BackupType: "full", BackupPath: "/backup", AllUsers: true, Schedule: "hourly"}
	got := strings.Join(s.toArgs(), " ")
	for _, want := range []string{
		"schedule_type=hourly", "minute=0", "hour=*", "day=*", "month=*", "weekday=*",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("hourly args missing %q: %s", want, got)
		}
	}
	s.Minute = "20"
	got = strings.Join(s.toArgs(), " ")
	if !strings.Contains(got, "minute=20") || !strings.Contains(got, "hour=*") {
		t.Errorf("custom hourly minute not passed with defaults: %s", got)
	}
}

func TestToArgsScheduleDefaults(t *testing.T) {
	base := jobSpec{JobName: "j", BackupMethod: "compressed", BackupType: "full", BackupPath: "/backup", AllUsers: true}
	cases := []struct {
		name string
		s    jobSpec
		want []string
	}{
		{"daily default", jobSpec{Schedule: "daily"}, []string{"schedule_type=daily", "minute=0", "hour=0", "day=*", "month=*", "weekday=*"}},
		{"weekly default", jobSpec{Schedule: "weekly"}, []string{"schedule_type=weekly", "minute=0", "hour=0", "day=*", "month=*", "weekday=0"}},
		{"monthly default", jobSpec{Schedule: "monthly"}, []string{"schedule_type=monthly", "minute=0", "hour=0", "day=1", "month=*", "weekday=*"}},
		{"blank default is daily", jobSpec{}, []string{"schedule_type=daily", "minute=0", "hour=0", "day=*", "month=*", "weekday=*"}},
		{"custom cron", jobSpec{Schedule: "daily", Cron: "15 3 * * 2"}, []string{"schedule_type=custom", "minute=15", "hour=3", "day=*", "month=*", "weekday=2"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := base
			s.Schedule = c.s.Schedule
			s.Minute, s.Hour, s.Day, s.Month, s.Weekday = c.s.Minute, c.s.Hour, c.s.Day, c.s.Month, c.s.Weekday
			s.Cron = c.s.Cron
			got := strings.Join(s.toArgs(), " ")
			for _, w := range c.want {
				if !strings.Contains(got, w) {
					t.Errorf("args missing %q: %s", w, got)
				}
			}
		})
	}
}
