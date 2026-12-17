package main

import "time"

type Client struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Notes     string    `json:"notes"`
	CreatedAt time.Time `json:"created_at"`
}

type Group struct {
	ID         string `json:"id"`
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
	Name       string `json:"name"`
}

type Server struct {
	ID                string                `json:"id"`
	ClientID          string                `json:"client_id"`
	ClientName        string                `json:"client_name"`
	GroupID           string                `json:"group_id"`
	GroupName         string                `json:"group_name"`
	Name              string                `json:"name"`
	Hostname          string                `json:"hostname"`
	Status            string                `json:"status"`
	LastSeenAt        *time.Time            `json:"last_seen_at"`
	AgentVersion      string                `json:"agent_version"`
	AdapterVersion    string                `json:"adapter_version"`
	AdapterMode       string                `json:"adapter_mode"`
	Capabilities      []string              `json:"capabilities"`
	Inventory         map[string]any        `json:"inventory"`
	BackuplyVersion   string                `json:"backuply_version"`
	Panel             string                `json:"panel"`
	PanelVersion      string                `json:"panel_version"`
	OS                string                `json:"os"`
	LicenseType       string                `json:"license_type"`
	LicenseStatus     string                `json:"license_status"`
	LicenseLicensedTo string                `json:"license_licensed_to"`
	LicenseValidTill  string                `json:"license_valid_till"`
	BackupDataPath    string                `json:"backup_data_path"`
	Disk              []map[string]any      `json:"disk"`
	Accounts          []map[string]any      `json:"accounts"`
	Destinations      []map[string]any      `json:"destinations"`
	RestorePoints     []map[string]any      `json:"restore_points"`
	Settings          map[string]any        `json:"settings"`
	Tasks             []map[string]any      `json:"tasks"`
	TasksTotal        int                   `json:"tasks_total"`
	Logs              []map[string]any      `json:"logs"`
	Jobs              []map[string]any      `json:"jobs"`
	BackupStatusRaw   string                `json:"backup_status_raw"`
	TaskDBRaw         string                `json:"task_db_raw"`
	Restic            map[string]any        `json:"restic"`
	Errors            []map[string]any      `json:"errors"`
	Warnings          []string              `json:"warnings"`
	Tags              []string              `json:"tags"`
	Notes             string                `json:"notes"`
	PanelHint         string                `json:"panel_hint"`
	InstallStatus     string                `json:"install_status"`
	InstallMessage    string                `json:"install_message"`
	InstallStepAt     *time.Time            `json:"install_step_at"`
	HeartbeatHealthy  bool                  `json:"heartbeat_healthy"`
	HeartbeatAgeSec   int64                 `json:"heartbeat_age_sec"`
	Metrics           *ServerMetricsSummary `json:"metrics,omitempty"`
}

type Template struct {
	ID          string         `json:"id"`
	ClientID    string         `json:"client_id"`
	ClientName  string         `json:"client_name"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Spec        map[string]any `json:"spec"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
}

type Assignment struct {
	ID             string         `json:"id"`
	TemplateID     string         `json:"template_id"`
	TemplateName   string         `json:"template_name"`
	GroupID        string         `json:"group_id"`
	GroupName      string         `json:"group_name"`
	ServerID       string         `json:"server_id"`
	ServerName     string         `json:"server_name"`
	CanaryServerID string         `json:"canary_server_id"`
	CanaryName     string         `json:"canary_name"`
	Promoted       bool           `json:"promoted"`
	RolloutCanary  bool           `json:"rollout_canary"`
	Enabled        bool           `json:"enabled"`
	Spec           map[string]any `json:"spec"`
}

type Drift struct {
	ServerID   string         `json:"server_id"`
	ServerName string         `json:"server_name"`
	TemplateID string         `json:"template_id"`
	JobName    string         `json:"job_name"`
	Kind       string         `json:"kind"`
	Detail     map[string]any `json:"detail"`
	UpdatedAt  time.Time      `json:"updated_at"`
}

type Run struct {
	ID          string         `json:"id"`
	ServerID    string         `json:"server_id"`
	ServerName  string         `json:"server_name"`
	Kind        string         `json:"kind"`
	ExternalKey string         `json:"external_key"`
	UserName    string         `json:"user_name"`
	JobName     string         `json:"job_name"`
	BackupType  string         `json:"backup_type"`
	Status      string         `json:"status"`
	StartedAt   *time.Time     `json:"started_at"`
	StartedRaw  string         `json:"started_raw"`
	FinishedAt  *time.Time     `json:"finished_at"`
	Size        string         `json:"size"`
	Message     string         `json:"message"`
	Details     map[string]any `json:"details"`
	CreatedAt   time.Time      `json:"created_at"`
}

type Command struct {
	ID           string         `json:"id"`
	ServerID     string         `json:"server_id"`
	ServerName   string         `json:"server_name"`
	Type         string         `json:"type"`
	Args         map[string]any `json:"args"`
	ArgsRaw      string         `json:"args_raw"`
	Status       string         `json:"status"`
	Confirmed    bool           `json:"confirmed"`
	Signature    string         `json:"signature"`
	KeyID        string         `json:"key_id"`
	IssuedAt     *time.Time     `json:"issued_at"`
	DispatchedAt *time.Time     `json:"dispatched_at"`
	FinishedAt   *time.Time     `json:"finished_at"`
	ExitCode     *int           `json:"exit_code"`
	Output       string         `json:"output"`
	Error        string         `json:"error"`
	RequestedBy  string         `json:"requested_by"`
	CreatedAt    time.Time      `json:"created_at"`
	Destructive  bool           `json:"destructive"`
}

type AuditEntry struct {
	ID         int64          `json:"id"`
	At         time.Time      `json:"at"`
	Actor      string         `json:"actor"`
	Action     string         `json:"action"`
	EntityType string         `json:"entity_type"`
	EntityID   string         `json:"entity_id"`
	Detail     map[string]any `json:"detail"`
}

type DriftSummary struct {
	JobName    string `json:"job_name"`
	TemplateID string `json:"template_id"`
	Kind       string `json:"kind"`
	Detail     string `json:"detail"`
	CanApply   bool   `json:"can_apply"`
}

type Alert struct {
	Level    string `json:"level"`
	Kind     string `json:"kind"`
	ServerID string `json:"server_id"`
	Server   string `json:"server"`
	Message  string `json:"message"`
	Since    string `json:"since,omitempty"`
}

type DashboardData struct {
	TotalServers   int
	ActiveServers  int
	OfflineServers int
	TotalClients   int
	TotalTemplates int
	DriftCount     int
	FailedRuns24h  int
	Alerts         []Alert
	Servers        []Server
}
