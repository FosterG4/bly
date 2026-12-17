package backuply

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gbackup/gbackup/proto"
)

// Fake is an in-memory Backuply adapter used by the agent integration tests
// and for demo servers. It behaves like a real Backuply instance without
// needing one installed.
type Fake struct {
	mu       sync.Mutex
	Version  string
	License  proto.License
	DataPath string
	Host     string
	Jobs     map[string]map[string]any
	Runs     []proto.BackupRun
	Errors   []proto.LogError
	Enabled  map[string]bool
	// If FailSave is true ApplyJob returns an unsupported error (simulates the
	// real Backuply while the job API is undocumented).
	FailSave bool
	Now      func() time.Time
}

func NewFake() *Fake {
	return &Fake{
		Version:  "1.4.1",
		License:  proto.License{Type: "Premium", Status: "Active", LicensedTo: "demo-host.example.com"},
		DataPath: "/backup",
		Host:     "demo-host",
		Jobs:     map[string]map[string]any{},
		Enabled:  map[string]bool{},
		Now:      time.Now,
	}
}

func (f *Fake) Capabilities() []string { return []string{"cli", "backup_status", "logs", "fake"} }

func (f *Fake) CollectState(ctx context.Context) (proto.Report, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.Now()
	rep := proto.Report{
		CollectedAt: now,
		Inventory: proto.Inventory{
			Hostname:        f.Host,
			OS:              "linux/amd64",
			Panel:           "cpanel",
			PanelVersion:    "118.0.20",
			BackuplyVersion: f.Version,
			License:         f.License,
			BackupDataPath:  f.DataPath,
		},
		Adapter:      proto.AdapterInfo{Name: "backuply", Version: AdapterVersion, Mode: "fake"},
		Capabilities: f.Capabilities(),
		Settings: map[string]any{
			"soft_email": "ops@example.test", "timezone": "UTC", "language": "english",
			"mail": float64(1), "notify_via_slack": float64(0),
		},
		TasksTotal: 1319,
		Tasks: []proto.Task{
			{ActID: "1201", User: "demo", DisplayUser: "demo", Action: "creating_backup_demo", ActionTxt: "Creating Backup", Status: "100", StatusTxt: "Completed", Progress: "100", Started: "2026-12-16T01:00:00Z", Ended: "2026-12-16T01:02:00Z", Logs: "Backup completed"},
		},
		Logs: []proto.LogFile{
			{Name: "error_log.log", Size: 48, Modified: "2026-12-16T01:00:00Z", Tail: "no errors\n"},
		},
		BackupRuns: append([]proto.BackupRun(nil), f.Runs...),
		Errors:     append([]proto.LogError(nil), f.Errors...),
		Accounts: []proto.Account{
			{Username: "demo", Status: "Active", BackupsCount: 1},
		},
		Destinations: []proto.Destination{
			{ID: "-1", Name: "Local", Type: "local", Location: f.DataPath},
		},
		RestorePoints: []proto.RestorePoint{
			{User: "demo", Filename: "demo_backup_full_2026-12-16_01-00-00.tar.gz", Type: "full", BackupMethod: "compressed", Date: "2026-12-16", Tech: "tar", Size: 128 << 20, SizeHuman: "128 MB"},
		},
		Disk: []proto.DiskUsage{
			{Path: f.DataPath, TotalBytes: 500 << 30, FreeBytes: 200 << 30, UsedBytes: 300 << 30},
		},
	}
	for name, spec := range f.Jobs {
		enabled := f.Enabled[name]
		rep.Jobs = append(rep.Jobs, proto.ActualJob{
			Name:    name,
			Enabled: &enabled,
			Spec:    spec,
			Source:  "fake",
		})
	}
	return rep, nil
}

func (f *Fake) ApplyJob(ctx context.Context, spec map[string]any) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.FailSave {
		return "", fmt.Errorf("%w: fake adapter configured to reject job apply (simulates undocumented Backuply job API)", ErrUnsupported)
	}
	name := fmt.Sprint(spec["job_name"])
	if name == "" || name == "<nil>" {
		return "", fmt.Errorf("fake: job_name is required")
	}
	f.Jobs[name] = spec
	if _, ok := f.Enabled[name]; !ok {
		f.Enabled[name] = true
	}
	return fmt.Sprintf("job %q applied", name), nil
}

func (f *Fake) BackupNow(ctx context.Context, user string) (string, error) {
	if !validUser(user) {
		return "", fmt.Errorf("fake: invalid username")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.Now()
	f.Runs = append(f.Runs, proto.BackupRun{
		ExternalKey: "manual|" + user + "|" + now.Format(time.RFC3339),
		User:        user,
		Job:         "manual",
		Type:        "full",
		Status:      "completed",
		StartedAt:   &now,
		Size:        "128 MB",
	})
	return "Backup started for " + user + " (fake adapter)", nil
}

func (f *Fake) RunJob(ctx context.Context, jobName string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.Jobs[jobName]; !ok {
		return "", fmt.Errorf("fake: job %q not found", jobName)
	}
	now := f.Now()
	f.Runs = append(f.Runs, proto.BackupRun{
		ExternalKey: "job|" + jobName + "|" + now.Format(time.RFC3339),
		User:        "demo",
		Job:         jobName,
		Type:        "full",
		Status:      "completed",
		StartedAt:   &now,
		Size:        "128 MB",
	})
	return "Job " + jobName + " started (fake adapter)", nil
}

func (f *Fake) SetJobEnabled(ctx context.Context, jobName string, enabled bool) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.Jobs[jobName]; !ok {
		return "", fmt.Errorf("fake: job %q not found", jobName)
	}
	f.Enabled[jobName] = enabled
	return fmt.Sprintf("job %q enabled=%v", jobName, enabled), nil
}

func (f *Fake) DeleteJob(ctx context.Context, jobName string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.Jobs[jobName]; !ok {
		return "", fmt.Errorf("fake: job %q not found", jobName)
	}
	delete(f.Jobs, jobName)
	delete(f.Enabled, jobName)
	return fmt.Sprintf("job %q deleted", jobName), nil
}

func (f *Fake) RefreshLicense(ctx context.Context) (string, error) {
	return "license refreshed (fake adapter)", nil
}

func (f *Fake) Update(ctx context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	parts := strings.Split(f.Version, ".")
	if len(parts) == 3 {
		var patch int
		fmt.Sscanf(parts[2], "%d", &patch)
		f.Version = fmt.Sprintf("%s.%s.%d", parts[0], parts[1], patch+1)
	}
	return "updated to " + f.Version + " (fake adapter)", nil
}

func (f *Fake) UpdateSettings(ctx context.Context, softEmail, backupDataPath string) error {
	if softEmail == "" {
		return fmt.Errorf("fake: soft_email is required")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if backupDataPath != "" {
		f.DataPath = backupDataPath
	}
	return nil
}

func (f *Fake) CheckRestore(ctx context.Context, user, filename string) (RestoreCheckResult, error) {
	if !validUser(user) {
		return RestoreCheckResult{}, fmt.Errorf("fake: invalid username")
	}
	res := RestoreCheckResult{Username: user}
	if filename != "" {
		res.Filename = filename
	} else {
		// The fake simulates an account that has a readable backup archive, so
		// one-shot agents and tests can exercise restore_check without a prior
		// backup_now in the same process.
		res.Filename = user + "_backup_full_2026-01-01_00-00-00.tar.gz"
	}
	if strings.Contains(res.Filename, "missing") {
		res.Message = fmt.Sprintf("backup %q not found for user", res.Filename)
		return res, nil
	}
	res.OK = true
	res.Archive = true
	res.Entries = 3
	res.MetaOK = true
	res.Message = fmt.Sprintf("backup %q readable (fake adapter)", res.Filename)
	return res, nil
}

func (f *Fake) Restore(ctx context.Context, user, filename string) (RestoreResult, error) {
	if !validUser(user) {
		return RestoreResult{}, fmt.Errorf("fake: invalid username")
	}
	res := RestoreResult{Username: user, Filename: filename, BackupType: "full", BackupMethod: "compressed"}
	if res.Filename == "" {
		res.Filename = user + "_backup_full_2026-01-01_00-00-00.tar.gz"
	}
	if strings.Contains(res.Filename, "missing") {
		return res, fmt.Errorf("fake: backup %q not found for user %q", res.Filename, user)
	}
	res.Message = fmt.Sprintf("restored %q for user %q (fake adapter)", res.Filename, user)
	res.Output = res.Message
	return res, nil
}
