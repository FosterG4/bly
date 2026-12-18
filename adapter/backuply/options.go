// Package backuply is the single, versioned adapter for every interaction
// with Backuply Server (CLI, Admin API, read-only SQLite inspection).
//
// All other packages (agent, hub) talk to Backuply only through this package.
// When Backuply changes its CLI or an undocumented API action is discovered,
// this is the only package that needs to change.
package backuply

import (
	"context"
	"errors"
	"time"
)

// AdapterVersion is reported by every agent heartbeat so the hub can detect
// adapter drift.
const AdapterVersion = "1.0.0"

// ErrNotConfigured marks an optional capability (for example the job API,
// which is undocumented at the time of writing).
var ErrNotConfigured = errors.New("backuply: capability not configured in adapter")

// ErrUnsupported means Backuply does not expose this capability.
var ErrUnsupported = errors.New("backuply: unsupported by this Backuply version")

// ExecFunc runs a command and returns combined stdout. It is injectable so
// tests never need a real Backuply installation.
type ExecFunc func(ctx context.Context, name string, args ...string) (stdout string, stderr string, err error)

// ExecEnvFunc runs a command with additional environment variables.
type ExecEnvFunc func(ctx context.Context, name string, env []string, args ...string) (stdout string, stderr string, err error)

// Options configures a real adapter instance. Every field maps to an agent
// environment variable so nothing is hard-coded.
type Options struct {
	// Executor for CLI and restic commands. Defaults to os/exec.
	Exec ExecFunc
	// ExecWithEnv runs restic with an explicit environment (RESTIC_PASSWORD is
	// passed only to restic, never set on the agent process). Defaults to
	// os/exec with a filtered environment; tests may inject it separately.
	ExecWithEnv ExecEnvFunc

	// CLI binaries and paths.
	BackuplyBin string // BACKUPLY_BIN (default "backuply")
	ResticBin   string // BACKUPLY_RESTIC_BIN (default "restic")
	LogDir      string // BACKUPLY_LOG_DIR (default "/var/backuply/logs")

	// Backup data path used for disk usage monitoring.
	BackupDataPath string // BACKUPLY_DATA_PATH

	// Admin API (used ONLY by the co-located agent; the API key is restricted
	// to 127.0.0.1 in the Backuply panel).
	APIURL    string // BACKUPLY_API_URL, e.g. https://127.0.0.1:2087/backuply/index.php
	APIUser   string // BACKUPLY_API_USER (default "root")
	APIKey    string // BACKUPLY_API_KEY
	APICAFile string // BACKUPLY_API_CA — optional PEM CA for the local panel cert

	// Restic integrity checks. Empty repo disables them.
	ResticRepo          string        // BACKUPLY_RESTIC_REPO
	ResticPassword      string        // BACKUPLY_RESTIC_PASSWORD
	ResticCheckInterval time.Duration // default 6h

	// SQLite database path for read-only job discovery.
	SQLitePath string // BACKUPLY_SQLITE_PATH

	// Run-job-now: Backuply's own cron invocation (cli.php) and the directory
	// holding Backuply-generated cron lines (/etc/cron.d/backuply*).
	BackuplyPHP string // default "/usr/local/backuply/bin/php"
	BackuplyCLI string // default "/usr/local/backuply/cli.php"
	CronDir     string // default "/etc/cron.d"
	Whmapi1Bin  string // default "whmapi1" (WHM session bridge for downloads)
	WhmPerlBin  string // default "/usr/local/cpanel/3rdparty/bin/perl" (WHM session purge)

	// Timeout for a single CLI invocation (default 2 minutes; backups may run
	// asynchronously via Backuply so this only waits for command acceptance).
	CommandTimeout time.Duration

	// InventoryEvery bounds how often accounts/restore points are re-listed
	// (restore points cost one backuply call per account); default 60s.
	InventoryEvery time.Duration

	// Now is injectable for tests.
	Now func() time.Time
}

func (o Options) withDefaults() Options {
	if o.Exec == nil {
		o.Exec = defaultExec
		if o.ExecWithEnv == nil {
			o.ExecWithEnv = defaultExecWithEnv
		}
	}
	if o.ExecWithEnv == nil {
		ev := o.Exec
		o.ExecWithEnv = func(ctx context.Context, name string, env []string, args ...string) (string, string, error) {
			return ev(ctx, name, args...)
		}
	}
	if o.BackuplyBin == "" {
		o.BackuplyBin = "backuply"
	}
	if o.ResticBin == "" {
		o.ResticBin = "restic"
	}
	if o.LogDir == "" {
		o.LogDir = "/var/backuply/logs"
	}
	if o.APIUser == "" {
		o.APIUser = "root"
	}
	if o.BackuplyPHP == "" {
		o.BackuplyPHP = "/usr/local/backuply/bin/php"
	}
	if o.BackuplyCLI == "" {
		o.BackuplyCLI = "/usr/local/backuply/cli.php"
	}
	if o.CronDir == "" {
		o.CronDir = "/etc/cron.d"
	}
	if o.Whmapi1Bin == "" {
		o.Whmapi1Bin = "whmapi1"
	}
	if o.WhmPerlBin == "" {
		o.WhmPerlBin = "/usr/local/cpanel/3rdparty/bin/perl"
	}
	if o.ResticCheckInterval <= 0 {
		o.ResticCheckInterval = 6 * time.Hour
	}
	if o.CommandTimeout <= 0 {
		o.CommandTimeout = 2 * time.Minute
	}
	if o.InventoryEvery <= 0 {
		o.InventoryEvery = 60 * time.Second
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}
