// Package proto defines the versioned agent <-> hub protocol (v1).
//
// The OpenAPI description lives next to this file in openapi.yaml.
package proto

import (
	"encoding/json"
	"strconv"
	"time"
)

const ProtocolVersion = "1"

// Command types accepted from the hub. Both the hub (when enqueuing) and the
// agent (when executing) enforce this whitelist.
const (
	CmdApplyTemplate     = "apply_template"
	CmdBackupNow         = "backup_now"
	CmdEnableJob         = "enable_job"
	CmdDisableJob        = "disable_job"
	CmdDeleteJob         = "delete_job"
	CmdRunJob            = "run_job"
	CmdSaveJob           = "save_job"
	CmdRestartService    = "restart_service"
	CmdRefreshLicense    = "refresh_license"
	CmdUpdate            = "update"
	CmdSettingsUpdate    = "settings_update"
	CmdCollectState      = "collect_state"
	CmdRestoreCheck      = "restore_check"
	CmdRestore           = "restore"
	CmdDownloadBackup    = "download_backup"
	CmdTestDestination   = "test_destination"
	CmdDeleteDestination = "delete_destination"
	CmdAddDestination    = "add_destination"
	CmdOAuthStart        = "oauth_start"
	CmdServiceLogs       = "service_logs"
)

var allowedCommandTypes = map[string]bool{
	CmdApplyTemplate:     true,
	CmdBackupNow:         true,
	CmdEnableJob:         true,
	CmdDisableJob:        true,
	CmdDeleteJob:         true,
	CmdRunJob:            true,
	CmdSaveJob:           true,
	CmdRestartService:    true,
	CmdRefreshLicense:    true,
	CmdUpdate:            true,
	CmdSettingsUpdate:    true,
	CmdCollectState:      true,
	CmdRestoreCheck:      true,
	CmdRestore:           true,
	CmdDownloadBackup:    true,
	CmdTestDestination:   true,
	CmdDeleteDestination: true,
	CmdAddDestination:    true,
	CmdOAuthStart:        true,
	CmdServiceLogs:       true,
}

// AllowedCommandTypes returns the whitelisted command types.
func AllowedCommandTypes() []string {
	return []string{
		CmdApplyTemplate,
		CmdBackupNow,
		CmdEnableJob,
		CmdDisableJob,
		CmdDeleteJob,
		CmdRunJob,
		CmdSaveJob,
		CmdRestartService,
		CmdRefreshLicense,
		CmdUpdate,
		CmdSettingsUpdate,
		CmdCollectState,
		CmdRestoreCheck,
		CmdRestore,
		CmdDownloadBackup,
		CmdTestDestination,
		CmdDeleteDestination,
		CmdAddDestination,
		CmdOAuthStart,
		CmdServiceLogs,
	}
}

// IsAllowedCommandType reports whether typ is in the command whitelist.
func IsAllowedCommandType(typ string) bool {
	return allowedCommandTypes[typ]
}

// DestructiveCommandTypes require an explicit two-step confirmation in the hub UI.
// DestructiveCommands lists the command types that require an explicit admin
// confirmation and expire shortly after that confirmation.
var DestructiveCommands = []string{CmdUpdate, CmdApplyTemplate, CmdDeleteJob, CmdRestore, CmdRestartService, CmdDeleteDestination}

func DestructiveCommandTypes() []string { return append([]string(nil), DestructiveCommands...) }

func IsDestructiveCommandType(typ string) bool {
	for _, d := range DestructiveCommands {
		if d == typ {
			return true
		}
	}
	return false
}

type License struct {
	Type        string `json:"type,omitempty"`
	Status      string `json:"status,omitempty"`
	LicensedTo  string `json:"licensed_to,omitempty"`
	ValidTill   string `json:"valid_till,omitempty"`
	UpdatesTill string `json:"updates_till,omitempty"`
}

type Inventory struct {
	Hostname         string  `json:"hostname"`
	OS               string  `json:"os,omitempty"`
	Panel            string  `json:"panel,omitempty"`
	PanelVersion     string  `json:"panel_version,omitempty"`
	BackuplyVersion  string  `json:"backuply_version,omitempty"`
	License          License `json:"license"`
	BackupDataPath   string  `json:"backup_data_path,omitempty"`
	UTCOffsetMinutes int     `json:"utc_offset_minutes,omitempty"`
}

type DiskUsage struct {
	Path       string `json:"path"`
	TotalBytes uint64 `json:"total_bytes"`
	FreeBytes  uint64 `json:"free_bytes"`
	UsedBytes  uint64 `json:"used_bytes"`
}

type JobRun struct {
	Status  string     `json:"status,omitempty"`
	At      *time.Time `json:"at,omitempty"`
	Size    string     `json:"size,omitempty"`
	Message string     `json:"message,omitempty"`
}

// ActualJob is a backup job observed on the server.
type ActualJob struct {
	Key     string         `json:"key,omitempty"` // Backuply record key (position in backup.json)
	Name    string         `json:"name"`
	Enabled *bool          `json:"enabled,omitempty"`
	Spec    map[string]any `json:"spec,omitempty"`
	LastRun *JobRun        `json:"last_run,omitempty"`
	Source  string         `json:"source,omitempty"`
}

// BackupRun is one row parsed from `backuply --backup_status`.
type BackupRun struct {
	ExternalKey string     `json:"external_key"`
	User        string     `json:"user,omitempty"`
	Job         string     `json:"job,omitempty"`
	Type        string     `json:"type,omitempty"`
	Status      string     `json:"status,omitempty"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	StartedRaw  string     `json:"started_raw,omitempty"`
	Size        string     `json:"size,omitempty"`
}

type LogError struct {
	Source string     `json:"source"`
	Line   string     `json:"line"`
	At     *time.Time `json:"at,omitempty"`
}

// LogFile is the bounded tail of one file from Backuply's log directory.
type LogFile struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Modified  string `json:"modified,omitempty"`
	Tail      string `json:"tail"`
	Truncated bool   `json:"truncated,omitempty"`
}

type ResticSummary struct {
	Snapshots   int        `json:"snapshots"`
	LastCheckAt *time.Time `json:"last_check_at,omitempty"`
	Ok          bool       `json:"ok"`
	Message     string     `json:"message,omitempty"`
}

type AdapterInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Mode    string `json:"mode,omitempty"` // real | fake
}

// Account is a hosting account reported by `backuply --list_accounts --json`.
type Account struct {
	Username     string `json:"username"`
	Status       string `json:"status,omitempty"`
	BackupsCount int    `json:"backups_count"`
}

// Destination is a Backuply backup destination: the local path (-1) or a
// configured remote backup server. Credentials are never included.
type Destination struct {
	ID       string `json:"id"` // "-1" local, otherwise Backuply server id
	Name     string `json:"name"`
	Type     string `json:"type,omitempty"`
	Location string `json:"location,omitempty"`
}

// RestorePoint is one backup archive listed for an account
// (`backuply --list_accounts --user=U --json`).
type RestorePoint struct {
	User         string `json:"user"`
	Filename     string `json:"filename"`
	Type         string `json:"type,omitempty"`
	BackupMethod string `json:"backup_method,omitempty"`
	Date         string `json:"date,omitempty"`
	Tech         string `json:"tech,omitempty"`
	Size         int64  `json:"size,omitempty"`
	SizeHuman    string `json:"size_human,omitempty"`
}

// Task is one Backuply task from `backuply --api act=tasks` (includes cron and
// panel tasks, not only dashboard commands). Times are RFC3339 UTC strings.
type Task struct {
	ActID       string `json:"actid"`
	UUID        string `json:"uuid,omitempty"`
	User        string `json:"user,omitempty"`
	DisplayUser string `json:"display_user,omitempty"`
	Action      string `json:"action,omitempty"`
	ActionTxt   string `json:"action_txt,omitempty"`
	Status      string `json:"status,omitempty"`
	StatusTxt   string `json:"status_txt,omitempty"`
	Progress    string `json:"progress,omitempty"`
	Created     string `json:"created,omitempty"`
	Started     string `json:"started,omitempty"`
	Updated     string `json:"updated,omitempty"`
	Ended       string `json:"ended,omitempty"`
	Logs        string `json:"logs,omitempty"`
}

// Report is the actual state pushed by an agent.
type Report struct {
	CollectedAt     time.Time      `json:"collected_at"`
	Inventory       Inventory      `json:"inventory"`
	Disk            []DiskUsage    `json:"disk,omitempty"`
	Accounts        []Account      `json:"accounts,omitempty"`
	Destinations    []Destination  `json:"destinations,omitempty"`
	Settings        map[string]any `json:"settings,omitempty"`
	RestorePoints   []RestorePoint `json:"restore_points,omitempty"`
	Tasks           []Task         `json:"tasks,omitempty"`
	TasksTotal      int            `json:"tasks_total,omitempty"`
	Logs            []LogFile      `json:"logs,omitempty"`
	Jobs            []ActualJob    `json:"jobs,omitempty"`
	BackupRuns      []BackupRun    `json:"backup_runs,omitempty"`
	BackupStatusRaw string         `json:"backup_status_raw,omitempty"`
	Errors          []LogError     `json:"errors,omitempty"`
	Restic          *ResticSummary `json:"restic,omitempty"`
	TaskDBRaw       string         `json:"task_db_raw,omitempty"`
	Adapter         AdapterInfo    `json:"adapter"`
	Capabilities    []string       `json:"capabilities,omitempty"`
	Warnings        []string       `json:"warnings,omitempty"`
}

type SyncRequest struct {
	ProtocolVersion string `json:"protocol_version"`
	AgentVersion    string `json:"agent_version"`
	Report          Report `json:"report"`
}

type RunReport struct {
	Kind       string         `json:"kind"`
	UserName   string         `json:"user,omitempty"`
	JobName    string         `json:"job,omitempty"`
	Status     string         `json:"status"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt time.Time      `json:"finished_at"`
	Message    string         `json:"message,omitempty"`
	Details    map[string]any `json:"details,omitempty"`
}

type CommandResultRequest struct {
	Status     string     `json:"status"` // succeeded | failed | rejected
	ExitCode   int        `json:"exit_code"`
	Output     string     `json:"output,omitempty"`
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt time.Time  `json:"finished_at"`
	Run        *RunReport `json:"run,omitempty"`
	Report     *Report    `json:"report,omitempty"`
}

type ServerConfig struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	BackupDataPath string `json:"backup_data_path,omitempty"`
	PollSeconds    int    `json:"poll_seconds"`
}

// DesiredJob is the declarative job state the hub wants a server to have.
type DesiredJob struct {
	JobName      string         `json:"job_name"`
	TemplateID   string         `json:"template_id"`
	TemplateName string         `json:"template_name,omitempty"`
	Spec         map[string]any `json:"spec"`
}

// SignedCommand is a whitelisted command signed with the hub's ed25519 key.
type SignedCommand struct {
	ID        string          `json:"id"`
	ServerID  string          `json:"server_id"`
	Type      string          `json:"type"`
	Args      json.RawMessage `json:"args"`
	IssuedAt  time.Time       `json:"issued_at"`
	Signature string          `json:"signature"`
	KeyID     string          `json:"key_id"`
}

type SyncResponse struct {
	ProtocolVersion string          `json:"protocol_version"`
	Server          ServerConfig    `json:"server"`
	HubPublicKey    string          `json:"hub_public_key"` // base64 raw 32-byte ed25519 public key
	DesiredJobs     []DesiredJob    `json:"desired_jobs"`
	Commands        []SignedCommand `json:"commands"`
	NextPollSeconds int             `json:"next_poll_seconds"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

// CanonicalCommandBytes is the exact byte string signed by the hub and
// verified by the agent. Args must be the exact JSON bytes transmitted.
func CanonicalCommandBytes(id, serverID, typ string, args json.RawMessage, issuedAt time.Time) []byte {
	return []byte(id + "\n" + serverID + "\n" + typ + "\n" + string(args) + "\n" + strconv.FormatInt(issuedAt.Unix(), 10))
}
