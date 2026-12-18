import type { Incident, AlertSettingsResponse, MetricsResponse,
  AgentBundle,
  Alert,
  Assignment,
  AssignmentInput,
  AuditEntry,
  Client,
  Command,
  CommandInput,
  Drift,
  Group,
  InstallCommand,
  MeResponse,
  OverviewResponse,
  Run,
  RunDay,
  Server,
  ServerDetailResponse,
  ServerServicesResponse,
  ServerInput,
  Template,
  TemplateInput,
  User,
} from './types';

export class ApiError extends Error {
  code: string;
  fields?: Record<string, string>;
  status: number;
  constructor(status: number, code: string, message: string, fields?: Record<string, string>) {
    super(message);
    this.status = status;
    this.code = code;
    this.fields = fields;
  }
}

// onUnauthorized is called when an authenticated request returns 401 (session
// expired or revoked). The auth provider registers a handler that clears the
// session state and sends the user to /login. Login failures are excluded.
let onUnauthorized: (() => void) | null = null;

export function setUnauthorizedHandler(fn: (() => void) | null) {
  onUnauthorized = fn;
}

async function parseError(res: Response): Promise<ApiError> {
  let code = 'error';
  let message = `Request failed (${res.status})`;
  let fields: Record<string, string> | undefined;
  try {
    const data = await res.json();
    if (data?.error) {
      code = data.error.code ?? code;
      message = data.error.message ?? message;
      fields = data.error.fields;
    }
  } catch {
    // non-JSON response
  }
  return new ApiError(res.status, code, message, fields);
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = { 'Content-Type': 'application/json', ...(init?.headers ?? {}) };
  const res = await fetch(`/api/v1${path}`, {
    ...init,
    credentials: 'same-origin',
    headers,
  });
  if (!res.ok) {
    const err = await parseError(res);
    if (res.status === 401 && path !== '/auth/login') onUnauthorized?.();
    throw err;
  }
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  return text ? (JSON.parse(text) as T) : (undefined as T);
}

function qs(params: Record<string, string | number | undefined | null>): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== '') p.set(k, String(v));
  }
  const s = p.toString();
  return s ? `?${s}` : '';
}

export const api = {
  login: (username: string, password: string, extra?: { totp_code?: string; recovery_code?: string }) =>
    request<{ user: User }>('/auth/login', { method: 'POST', body: JSON.stringify({ username, password, ...(extra ?? {}) }) }),
  logout: () => request<{ ok: boolean }>('/auth/logout', { method: 'POST', body: '{}' }),
  me: () => request<MeResponse>('/auth/me'),
  changeOwnPassword: (current_password: string, new_password: string) =>
    request<{ ok: boolean }>('/auth/password', {
      method: 'POST',
      body: JSON.stringify({ current_password, new_password }),
    }),

  totpStatus: () => request<{ totp_enabled: boolean; role: string }>('/auth/totp/status'),
  totpSetup: () =>
    request<{ secret: string; otpauth_url: string; totp_enabled: boolean }>('/auth/totp/setup', {
      method: 'POST',
      body: '{}',
    }),
  totpEnable: (code: string) =>
    request<{ totp_enabled: boolean; recovery_codes: string[] }>('/auth/totp/enable', {
      method: 'POST',
      body: JSON.stringify({ code }),
    }),
  totpDisable: (body: { password: string; code?: string; recovery_code?: string }) =>
    request<{ totp_enabled: boolean }>('/auth/totp/disable', { method: 'POST', body: JSON.stringify(body) }),

  overview: () => request<OverviewResponse>('/overview'),
  alerts: () => request<{ alerts: Alert[] }>('/alerts'),
  statsRuns: (days = 14) => request<{ days: number; series: RunDay[] }>(`/stats/runs${qs({ days })}`),

  clients: () => request<{ clients: Client[] }>('/clients'),
  createClient: (name: string, notes: string) =>
    request<{ client: Client }>('/clients', { method: 'POST', body: JSON.stringify({ name, notes }) }),
  updateClient: (id: string, name: string, notes: string) =>
    request<{ client: Client }>(`/clients/${id}`, { method: 'PATCH', body: JSON.stringify({ name, notes }) }),
  deleteClient: (id: string) => request<{ ok: boolean }>(`/clients/${id}`, { method: 'DELETE' }),

  groups: (clientId?: string) => request<{ groups: Group[] }>(`/groups${qs({ client_id: clientId })}`),
  createGroup: (client_id: string, name: string) =>
    request<{ group: Group }>('/groups', { method: 'POST', body: JSON.stringify({ client_id, name }) }),
  deleteGroup: (id: string) => request<{ ok: boolean }>(`/groups/${id}`, { method: 'DELETE' }),

  servers: (filters: { client_id?: string; group_id?: string; status?: string } = {}) =>
    request<{ servers: Server[] }>(`/servers${qs(filters)}`),
  serverMetrics: (id: string, range: string) => request<MetricsResponse>(`/servers/${id}/metrics?range=${range}`),
  alertSettings: (id: string) => request<AlertSettingsResponse>(`/servers/${id}/alert-settings`),
  globalAlertSettings: () =>
    request<AlertSettingsResponse & { global: boolean }>('/alert-settings'),
  putGlobalAlertSettings: (settings: Record<string, number>) =>
    request<AlertSettingsResponse & { global: boolean }>('/alert-settings', {
      method: 'PUT',
      body: JSON.stringify({ settings }),
    }),
  serverServices: (id: string) => request<ServerServicesResponse>(`/servers/${id}/services`),
  setServiceWatch: (id: string, services: string[], autoRestart: string[] = []) =>
    request<{ ok: boolean; services: string[] }>(`/servers/${id}/services/watch`, { method: 'PUT', body: JSON.stringify({ services, auto_restart: autoRestart }) }),
  incidents: (f: { state?: string; server_id?: string } = {}) => request<{ incidents: Incident[] }>(`/incidents${qs(f)}`),
  ackIncident: (id: string) => request<{ ok: boolean }>(`/incidents/${id}/ack`, { method: 'POST', body: '{}' }),
  incidentNote: (id: string, notes: string) =>
    request<{ ok: boolean }>(`/incidents/${id}/notes`, { method: 'POST', body: JSON.stringify({ notes }) }),
  updateAlertSettings: (id: string, body: { settings: Record<string, unknown>; muted_until?: string | null }) =>
    request<AlertSettingsResponse>(`/servers/${id}/alert-settings`, { method: 'PUT', body: JSON.stringify(body) }),
  server: (id: string) => request<ServerDetailResponse>(`/servers/${id}`),
  createServer: (input: ServerInput) =>
    request<{ server: Server; install: InstallCommand }>('/servers', { method: 'POST', body: JSON.stringify(input) }),
  issueInstallToken: (id: string) =>
    request<{ install: InstallCommand }>(`/servers/${id}/install-token`, { method: 'POST' }),
  updateServer: (id: string, patch: { name?: string; group_id?: string; disabled?: boolean }) =>
    request<{ server: Server }>(`/servers/${id}`, { method: 'PATCH', body: JSON.stringify(patch) }),
  deleteServer: (id: string) => request<{ ok: boolean }>(`/servers/${id}`, { method: 'DELETE' }),
  issueBundle: async (id: string, hub_url?: string): Promise<AgentBundle> => {
    const res = await fetch(`/api/v1/servers/${id}/bundle`, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ hub_url: hub_url ?? '' }),
    });
    if (!res.ok) {
      const err = await parseError(res);
      if (res.status === 401) onUnauthorized?.();
      throw err;
    }
    return (await res.json()) as AgentBundle;
  },

  templates: (clientId?: string) =>
    request<{ templates: Template[] }>(`/templates${qs({ client_id: clientId })}`),
  createTemplate: (input: TemplateInput) =>
    request<{ template: Template }>('/templates', { method: 'POST', body: JSON.stringify(input) }),
  updateTemplate: (id: string, input: TemplateInput) =>
    request<{ template: Template }>(`/templates/${id}`, { method: 'PATCH', body: JSON.stringify(input) }),
  deleteTemplate: (id: string) => request<{ ok: boolean }>(`/templates/${id}`, { method: 'DELETE' }),

  assignments: () => request<{ assignments: Assignment[] }>('/assignments'),
  createAssignment: (input: AssignmentInput) =>
    request<{ assignment: Assignment }>('/assignments', { method: 'POST', body: JSON.stringify(input) }),
  updateAssignment: (id: string, patch: { enabled?: boolean; canary_server_id?: string }) =>
    request<{ ok: boolean }>(`/assignments/${id}`, { method: 'PATCH', body: JSON.stringify(patch) }),
  deleteAssignment: (id: string) => request<{ ok: boolean }>(`/assignments/${id}`, { method: 'DELETE' }),
  promoteAssignment: (id: string) =>
    request<{ ok: boolean }>(`/assignments/${id}/promote`, { method: 'POST', body: '{}' }),

  commands: (serverId?: string) =>
    request<{ commands: Command[] }>(`/commands${qs({ server_id: serverId })}`),
  createCommand: (serverId: string, input: CommandInput) =>
    request<{ command: Command }>(`/servers/${serverId}/commands`, {
      method: 'POST',
      body: JSON.stringify(input),
    }),
  confirmCommand: (id: string) => request<{ ok: boolean }>(`/commands/${id}/confirm`, { method: 'POST', body: '{}' }),
  cancelCommand: (id: string) => request<{ ok: boolean }>(`/commands/${id}/cancel`, { method: 'POST', body: '{}' }),

  runs: (
    params: { server_id?: string; status?: string; kind?: string; q?: string; limit?: number; cursor?: string } = {},
  ) => request<{ runs: Run[]; next_cursor?: string }>(`/runs${qs(params)}`),
  drift: () => request<{ drift: Drift[] }>('/drift'),
  refreshDrift: () => request<{ ok: boolean }>('/drift/refresh', { method: 'POST', body: '{}' }),
  audit: (limit = 200) => request<{ entries: AuditEntry[] }>(`/audit${qs({ limit })}`),

  users: () => request<{ users: User[] }>('/users'),
  createUser: (username: string, password: string, role: string) =>
    request<{ user: User }>('/users', { method: 'POST', body: JSON.stringify({ username, password, role }) }),
  updateUser: (id: string, patch: { role?: string; username?: string }) =>
    request<{ ok: boolean }>(`/users/${id}`, { method: 'PATCH', body: JSON.stringify(patch) }),
  deleteUser: (id: string) => request<{ ok: boolean }>(`/users/${id}`, { method: 'DELETE' }),
  resetUserPassword: (id: string, new_password: string) =>
    request<{ ok: boolean }>(`/users/${id}/password`, {
      method: 'POST',
      body: JSON.stringify({ new_password }),
    }),
};
