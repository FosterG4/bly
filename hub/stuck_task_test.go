package main

import "testing"

func TestRunningTaskProgress(t *testing.T) {
	tasks := []map[string]any{
		{"actid": "1", "status": "0", "status_txt": "Running", "progress": "42", "action_txt": "Creating backup"},
		{"actid": "2", "status": "-1", "status_txt": "FAILED", "progress": "0"},
		{"actid": "3", "status": "1", "status_txt": "Completed", "progress": "100"},
		{"actid": "4", "status": "0", "status_txt": "Running", "progress": "100"},
		{"actid": "5", "status": "0", "status_txt": "Running", "progress": "55", "ended": "Today at 2:00 am"},
		{"actid": "6", "status": "0", "status_txt": "Pending", "progress": "5%", "action": "restoring"},
	}
	got := runningTaskProgress(tasks)
	if len(got) != 2 {
		t.Fatalf("running = %+v", got)
	}
	if got["1"].progress != 42 || got["1"].action != "Creating backup" {
		t.Errorf("task 1 = %+v", got["1"])
	}
	if got["6"].progress != 5 || got["6"].action != "restoring" {
		t.Errorf("task 6 = %+v", got["6"])
	}
}
