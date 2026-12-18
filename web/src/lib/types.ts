// Hand-written mirror of proto/dashboard-openapi.yaml. Keep in sync with the
// Go types in hub/models.go, hub/auth.go, hub/api.go.

export type Role = 'viewer' | 'operator' | 'admin';

export interface User {
  id: string;
  username: string;
  role: Role;
}

export interface MeResponse {
  user: User;
  hub_url: string;
  hub_version: string;
  protocol: string;
  command_types: string[];
  operator_commands: string[];
  session_idle_seconds: number;
  session_absolute_seconds: number;
}

export interface Client {
  id: string;
  name: string;
  notes: string;
  created_at: string;
}

export interface Group {
  id: string;
  client_id: string;
  client_name: string;
  name: string;
}

export interface DiskUsage {
  path: string;
  total_bytes: number;
  free_bytes: number;
  used_bytes: number;
}

export interface InventoryAccount {
  username: string;
  status?: string;
  backups_count: number;
}

export interface InventoryDestination {
  id: string;
  name: string;
  type?: string;
  location?: string;
}

export interface RestorePoint {
  user: string;
  filename: string;
  type?: string;
  backup_method?: string;
  date?: string;
  tech?: string;
  size?: number;
  size_human?: string;
}

export interface ActualJob {
  key?: string;
  name: string;
  enabled?: boolean;
  spec?: Record<string, unknown>;
  source?: string;
}

export interface ResticSummary {
  snapshots: number;
  last_check_at?: string;
  ok: boolean;
  message?: string;
}

export interface LogError {
  source: string;
  line: string;
  at?: string;
}

export interface Server {
  id: string;
  client_id: string;
  client_name: string;
  group_id: string;
  group_name: string;
  name: string;
  hostname: string;
  status: string;
  last_seen_at: string | null;
  agent_version: string;
  adapter_version: string;
  adapter_mode: string;
  capabilities: string[];
  inventory: Record<string, unknown>;
  backuply_version: string;
  panel: string;
  panel_version: string;
  os: string;
  license_type: string;
  license_status: string;
  license_licensed_to: string;
  license_valid_till: string;
  backup_data_path: string;
  tags: string[];
  notes: string;
  panel_hint: string;
  install_status: string;
  install_message: string;
  install_step_at: string | null;
  settings: Record<string, string | number | boolean | null>;
  tasks: BackuplyTask[];
  tasks_total: number;
  logs: BackuplyLogFile[];
  disk: DiskUsage[];
  accounts: InventoryAccount[];
  destinations: InventoryDestination[];
  restore_points: RestorePoint[];
  jobs: ActualJob[];
  backup_status_raw: string;
  task_db_raw: string;
  restic: ResticSummary | null;
  errors: LogError[];
  warnings: string[];
  heartbeat_healthy: boolean;
  heartbeat_age_sec: number;
  metrics?: ServerMetricsSummary;
}

export interface ServerInput {
  name: string;
  client_id?: string;
  group_id?: string;
  hostname?: string;
  panel?: string;
  tags?: string[];
  notes?: string;
}

export interface BackuplyLogFile {
  name: string;
  size: number;
  modified?: string;
  tail: string;
  truncated?: boolean;
}

export interface BackuplyTask {
  actid: string;
  uuid?: string;
  user?: string;
  display_user?: string;
  action?: string;
  action_txt?: string;
  status?: string;
  status_txt?: string;
  progress?: string;
  created?: string;
  started?: string;
  updated?: string;
  ended?: string;
  logs?: string;
}

export interface InstallCommand {
  server_id: string;
  token: string;
  command: string;
  uninstall_command: string;
  local_uninstall_command: string;
  expires_at: string;
}

export interface Template {
  id: string;
  client_id: string;
  client_name: string;
  name: string;
  description: string;
  spec: JobSpec;
  created_at: string;
  updated_at: string;
}

export interface JobSpec {
  job_name?: string;
  backup_method?: string;
  backup_type?: string;
  backup_server?: string;
  backup_path?: string;
  schedule?: string;
  cron?: string;
  minute?: string;
  hour?: string;
  day?: string;
  month?: string;
  weekday?: string;
  users?: string;
  exclude_paths?: string[] | string;
  max_retries?: number;
  enabled?: boolean;
  [key: string]: unknown;
}

export interface TemplateInput {
  name: string;
  description?: string;
  client_id?: string;
  spec: JobSpec;
}

export interface Assignment {
  id: string;
  template_id: string;
  template_name: string;
  group_id: string;
  group_name: string;
  server_id: string;
  server_name: string;
  canary_server_id: string;
  canary_name: string;
  promoted: boolean;
  rollout_canary: boolean;
  enabled: boolean;
  spec: JobSpec;
}

export interface AssignmentInput {
  template_id: string;
  group_id?: string;
  server_id?: string;
  canary_server_id?: string;
}

export type CommandStatus =
  | 'awaiting_confirm'
  | 'pending'
  | 'dispatched'
  | 'succeeded'
  | 'failed'
  | 'rejected'
  | 'cancelled';

export interface Command {
  id: string;
  server_id: string;
  server_name: string;
  type: string;
  args: Record<string, unknown>;
  args_raw: string;
  status: CommandStatus;
  confirmed: boolean;
  destructive: boolean;
  issued_at: string | null;
  dispatched_at: string | null;
  finished_at: string | null;
  exit_code: number | null;
  output: string;
  error: string;
  requested_by: string;
  created_at: string;
}

export interface CommandInput {
  type: string;
  user?: string;
  job_name?: string;
  template_id?: string;
  soft_email?: string;
  backup_data_path?: string;
  filename?: string;
  spec?: Record<string, unknown>;
  service?: string;
  server_id?: string;
  destination_id?: string;
  destination?: Record<string, unknown>;
  provider?: string;
  auth_code?: string;
  name?: string;
  backup_location?: string;
  disk_limit_percent?: string;
}

export interface Run {
  id: string;
  server_id: string;
  server_name: string;
  kind: string;
  external_key: string;
  user_name: string;
  job_name: string;
  backup_type: string;
  status: string;
  started_at: string | null;
  started_raw: string;
  finished_at: string | null;
  size: string;
  message: string;
  details: Record<string, unknown>;
}

export interface Drift {
  server_id: string;
  server_name: string;
  template_id: string;
  job_name: string;
  kind: string;
  detail: Record<string, unknown>;
  updated_at: string;
}

export interface DesiredTemplate {
  AssignmentID: string;
  TemplateID: string;
  TemplateName: string;
  Spec: JobSpec;
}

export interface Alert {
  level: string;
  kind: string;
  server_id: string;
  server: string;
  message: string;
  since?: string;
}

export interface AuditEntry {
  id: number;
  at: string;
  actor: string;
  action: string;
  entity_type: string;
  entity_id: string;
  detail: Record<string, unknown>;
}

export interface OverviewStats {
  servers_total: number;
  servers_healthy: number;
  servers_offline: number;
  failed_runs_24h: number;
  drift_count: number;
  disk_low_count: number;
}

export interface RunDay {
  day: string;
  success: number;
  failed: number;
  running: number;
  other: number;
  total: number;
}

export interface OverviewResponse {
  checked_at: string;
  stats: OverviewStats;
  alerts: Alert[];
  servers: Server[];
  recent_runs: Run[];
  drift_count: number;
}

export interface ServerDetailResponse {
  server: Server;
  desired: DesiredTemplate[];
  drift: Drift[];
  runs: Run[];
  commands: Command[];
}

export interface AgentBundle {
  server_id: string;
  server_name: string;
  hub_url: string;
  token: string;
  ca_cert_pem: string;
  agent_cert_pem: string;
  agent_key_pem: string;
  hub_public_key: string;
  protocol_version: string;
  issued_at: string;
}

export interface ServerMetricsSummary {
  at: string;
  cpu_pct?: number;
  mem_avail_pct?: number;
  disk_max_pct?: number;
  io_busy_pct?: number;
  net_rx_bps?: number;
  net_tx_bps?: number;
}

export interface MetricPoint {
  at: string;
  cpu_pct?: number;
  cpu_max?: number;
  mem_avail_pct?: number;
  mem_avail_min?: number;
  disk_max_pct?: number;
  disk_max_pct_max?: number;
  io_busy_pct?: number;
  io_busy_pct_max?: number;
  net_rx_bps?: number;
  net_rx_bps_max?: number;
  net_tx_bps?: number;
  net_tx_bps_max?: number;
}

export interface ServerSpecs {
  collected_at?: string;
  hostname?: string;
  ips?: string[];
  os?: string;
  kernel?: string;
  virt?: string;
  panel?: string;
  cpu_model?: string;
  sockets?: number;
  cores?: number;
  threads?: number;
  mem_total_bytes?: number;
  swap_total_bytes?: number;
  disks?: { name: string; model?: string; size_bytes?: number; media: string }[];
  filesystems?: { device: string; mountpoint: string; fstype?: string; size_bytes?: number }[];
  nics?: { name: string; speed_mbps?: number }[];
}

export interface CPUSample {
  usage_pct: number;
  iowait_pct: number;
  steal_pct: number;
  per_core?: number[];
  load1: number;
  load5: number;
  load15: number;
  procs: number;
}

export interface MemSample {
  total_bytes: number;
  used_bytes: number;
  available_bytes: number;
  cache_bytes: number;
  swap_total_bytes: number;
  swap_used_bytes: number;
  swap_in_bytes: number;
  swap_out_bytes: number;
}

export interface FilesystemUse {
  device: string;
  mountpoint: string;
  fstype?: string;
  total_bytes: number;
  used_bytes: number;
  free_bytes: number;
  used_pct: number;
  inodes_total?: number;
  inodes_used?: number;
  inodes_pct?: number;
  inodes_valid?: boolean;
}

export interface DiskIOSample {
  device: string;
  read_bps: number;
  write_bps: number;
  read_iops: number;
  write_iops: number;
  latency_ms: number;
  busy_pct: number;
}

export interface NetSample {
  device: string;
  rx_bps: number;
  tx_bps: number;
  rx_errors: number;
  tx_errors: number;
  rx_drops: number;
  tx_drops: number;
}

export interface ProcSample {
  pid: number;
  name: string;
  cpu_pct: number;
  mem_pct?: number;
  rss_bytes?: number;
  io_bps?: number;
}

export interface ServiceState {
  name: string;
  group?: string;
  active: boolean;
  status: string;
  sub_state?: string;
  restarts?: number;
  active_since?: string;
}

export interface MetricSample {
  at: string;
  cpu: CPUSample;
  mem: MemSample;
  disks?: FilesystemUse[];
  io?: DiskIOSample[];
  net?: NetSample[];
  uptime_sec: number;
  top_cpu?: ProcSample[];
  top_mem?: ProcSample[];
  top_io?: ProcSample[];
  services?: ServiceState[];
  health?: {
    smart?: { device: string; passed?: boolean; detail?: string }[];
    raid?: { present: boolean; degraded: boolean; detail?: string };
  };
}

export interface MetricsResponse {
  server_id: string;
  range: string;
  source: string;
  bucket_sec: number;
  since: string;
  points: MetricPoint[];
  current?: MetricSample;
  current_at?: string;
  specs?: ServerSpecs;
  specs_at?: string;
}

export interface MonitorRules {
  cpu_warn_pct: number;
  cpu_crit_pct: number;
  cpu_for_sec: number;
  mem_warn_pct: number;
  mem_crit_pct: number;
  mem_for_sec: number;
  disk_warn_pct: number;
  disk_crit_pct: number;
  disk_for_sec: number;
  io_warn_pct: number;
  io_crit_pct: number;
  io_for_sec: number;
  load_warn: number;
  load_crit: number;
  load_for_sec: number;
}

export interface AlertSettingsResponse {
  server_id: string;
  defaults: MonitorRules;
  settings: Record<string, unknown>;
  effective: MonitorRules;
  muted_until?: string | null;
  muted: boolean;
}

export interface Incident {
  id: string;
  server_id: string;
  server?: string;
  kind: string;
  service?: string;
  severity: string;
  state: string;
  reason: string;
  started_at: string;
  ended_at?: string;
  acknowledged_at?: string;
  acknowledged_by?: string;
  notes?: string;
  actions?: Record<string, unknown>[];
  log_tail?: string;
  duration_sec?: number;
}

export interface WatchedService {
  service: string;
  auto_restart: boolean;
  state: string;
  restarts: number;
  last_status?: string;
  last_checked_at?: string;
  active_since?: string;
  active_for_sec?: number;
}

export interface ServerServicesResponse {
  detected: ServiceState[];
  watched: WatchedService[];
  watch_initialized: boolean;
}
