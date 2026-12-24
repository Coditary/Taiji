import type {
  ApiError,
  ApplyWebSettingsRequest,
  AuthMeResponse,
  ContextPanelSnapshot,
  GlobalSearchResponse,
  GroupRecord,
  GroupsListResponse,
  HealthResponse,
  LoginResponse,
  ProjectsSidebar,
  ProviderModelsResponse,
  QuestionRequest,
  RegisterResponse,
  SessionSnapshot,
  UpsertGroupRequest,
  UserRole,
  UsersListResponse,
  UserSummary,
  WebSettings,
  WorkspaceProject,
  CreateWorkspaceProjectRequest,
} from '../types/protocol';
import { notifyNativeAuthExpired, type MobileStatus } from './mobile';

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    cache: 'no-store',
    ...init,
    credentials: 'include',
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  });
  if (res.status === 204) {
    return undefined as T;
  }
  const text = await res.text();
  if (!res.ok) {
    if (res.status === 401) {
      notifyNativeAuthExpired();
    }
    let msg = `HTTP ${res.status}`;
    try {
      const parsed = JSON.parse(text) as ApiError;
      if (parsed.error) msg = parsed.error;
    } catch {
      if (text) msg = text;
    }
    throw new Error(msg);
  }
  return (text ? JSON.parse(text) : undefined) as T;
}

/** Exchange a LAN QR pairing code for an HttpOnly session cookie. */
export async function consumePairingCode(): Promise<void> {
  const params = new URLSearchParams(window.location.search);
  const code = params.get('code')?.trim();
  if (!code) return;
  const res = await fetch('/api/v1/pair', {
    method: 'POST',
    credentials: 'include',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ code }),
  });
  if (!res.ok) {
    throw new Error('Pairing failed. Scan the QR code on the computer again.');
  }
  params.delete('code');
  const qs = params.toString();
  const next = window.location.pathname + (qs ? `?${qs}` : '') + window.location.hash;
  window.history.replaceState({}, '', next);
}

export const api = {
  authMe: () => request<AuthMeResponse>('/api/v1/auth/me'),

  updateMe: (payload: { username?: string; current_password?: string; new_password?: string }) =>
    request<UserSummary>('/api/v1/auth/me', {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  login: (username: string, password: string) =>
    request<LoginResponse>('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),

  register: (username: string, password: string) =>
    request<RegisterResponse>('/api/v1/auth/register', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),

  logout: () =>
    request<{ ok: boolean }>('/api/v1/auth/logout', {
      method: 'POST',
    }),

  pairWithCode: (code: string) =>
    request<{ ok: boolean }>('/api/v1/pair', {
      method: 'POST',
      body: JSON.stringify({ code }),
    }),

  listUsers: () => request<UsersListResponse>('/api/v1/admin/users'),

  createUser: (username: string, password: string, role: UserRole, groupIds?: string[]) =>
    request<UserSummary>('/api/v1/admin/users', {
      method: 'POST',
      body: JSON.stringify({ username, password, role, ...(groupIds ? { group_ids: groupIds } : {}) }),
    }),

  approveUser: (userId: string, role: UserRole = 'user') =>
    request<UserSummary>(`/api/v1/admin/users/${encodeURIComponent(userId)}/approve`, {
      method: 'POST',
      body: JSON.stringify({ role }),
    }),

  updateUser: (
    userId: string,
    payload: { username?: string; password?: string; role?: UserRole; group_ids?: string[] },
  ) =>
    request<UserSummary>(`/api/v1/admin/users/${encodeURIComponent(userId)}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteUser: (userId: string) =>
    request<void>(`/api/v1/admin/users/${encodeURIComponent(userId)}`, {
      method: 'DELETE',
    }),

  listGroups: () => request<GroupsListResponse>('/api/v1/admin/groups'),

  createGroup: (payload: UpsertGroupRequest) =>
    request<GroupRecord>('/api/v1/admin/groups', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateGroup: (groupId: string, payload: UpsertGroupRequest) =>
    request<GroupRecord>(`/api/v1/admin/groups/${encodeURIComponent(groupId)}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteGroup: (groupId: string) =>
    request<void>(`/api/v1/admin/groups/${encodeURIComponent(groupId)}`, {
      method: 'DELETE',
    }),

  updateAdminSettings: (payload: { allow_signup?: boolean }) =>
    request<{ ok: boolean; allow_signup: boolean }>('/api/v1/admin/settings', {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  revokePairedDevices: () =>
    request<{ ok: boolean; revoked: number }>('/api/v1/admin/paired-devices/revoke', {
      method: 'POST',
    }),

  health: () => request<HealthResponse>('/api/v1/health'),

  mobileStatus: () => request<MobileStatus>('/api/v1/mobile/status'),

  sidebar: (projectRoot?: string, sessionId?: string) => {
    const params = new URLSearchParams();
    if (projectRoot) params.set('project_root', projectRoot);
    if (sessionId) params.set('session_id', sessionId);
    const qs = params.toString();
    return request<ProjectsSidebar>(`/api/v1/sidebar${qs ? `?${qs}` : ''}`);
  },

  reorderSidebar: (
    payload: { sections?: string[]; folders?: string[]; projects?: string[] },
    projectRoot?: string,
    sessionId?: string,
  ) => {
    const params = new URLSearchParams();
    if (projectRoot) params.set('project_root', projectRoot);
    if (sessionId) params.set('session_id', sessionId);
    const qs = params.toString();
    return request<ProjectsSidebar>(`/api/v1/sidebar/order${qs ? `?${qs}` : ''}`, {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  },

  moveSession: (payload: {
    from_root: string;
    to_root: string;
    session_id: string;
    to_index: number;
    current_project?: string;
    current_session?: string;
  }) =>
    request<ProjectsSidebar>('/api/v1/sidebar/sessions/move', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  openWorkspace: (path: string, local = false) =>
    request<ProjectsSidebar>('/api/v1/workspaces/open', {
      method: 'POST',
      body: JSON.stringify({ path, local }),
    }),

  removeWorkspace: (path: string) =>
    request<ProjectsSidebar>('/api/v1/workspaces/remove', {
      method: 'POST',
      body: JSON.stringify({ path }),
    }),

  listProjects: () => request<{ projects: WorkspaceProject[] }>('/api/v1/projects'),

  createProject: (payload: CreateWorkspaceProjectRequest) =>
    request<WorkspaceProject>('/api/v1/projects', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateProject: (
    projectId: string,
    payload: { name?: string; description?: string; settings?: WorkspaceProject['settings'] },
  ) =>
    request<WorkspaceProject>(`/api/v1/projects/${encodeURIComponent(projectId)}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  deleteProject: (projectId: string) =>
    request<void>(`/api/v1/projects/${encodeURIComponent(projectId)}`, {
      method: 'DELETE',
    }),

  addProjectFolder: (projectId: string, path: string) =>
    request<WorkspaceProject>(`/api/v1/projects/${encodeURIComponent(projectId)}/folders`, {
      method: 'POST',
      body: JSON.stringify({ path }),
    }),

  removeProjectFolder: (projectId: string, path: string) =>
    request<WorkspaceProject>(`/api/v1/projects/${encodeURIComponent(projectId)}/folders`, {
      method: 'DELETE',
      body: JSON.stringify({ path }),
    }),

  createSession: (projectRoot: string, provider = '') =>
    request<{ session_id: string; project_root: string; name: string }>('/api/v1/sessions', {
      method: 'POST',
      body: JSON.stringify({ project_root: projectRoot, provider }),
    }),

  getSession: (projectRoot: string, sessionId: string) => {
    const params = new URLSearchParams({ project_root: projectRoot });
    return request<SessionSnapshot>(
      `/api/v1/sessions/${encodeURIComponent(sessionId)}?${params.toString()}`,
    );
  },

  deleteSession: (projectRoot: string, sessionId: string) => {
    const params = new URLSearchParams({ project_root: projectRoot });
    return request<void>(
      `/api/v1/sessions/${encodeURIComponent(sessionId)}?${params.toString()}`,
      { method: 'DELETE' },
    );
  },

  sendChat: (
    projectRoot: string,
    sessionId: string,
    goal: string,
    provider = '',
    think = '',
  ) =>
    request<{ run_id: string; session_id: string }>(
      `/api/v1/sessions/${encodeURIComponent(sessionId)}/chat`,
      {
        method: 'POST',
        body: JSON.stringify({ project_root: projectRoot, goal, provider, think }),
      },
    ),

  cancelChat: (sessionId: string) =>
    request<{ ok: boolean }>(`/api/v1/sessions/${encodeURIComponent(sessionId)}/cancel`, {
      method: 'POST',
    }),

  pendingQuestions: (sessionId?: string) => {
    const qs = sessionId ? `?session_id=${encodeURIComponent(sessionId)}` : '';
    return request<{ requests: QuestionRequest[] }>(`/api/v1/questions/pending${qs}`);
  },

  replyQuestion: (requestId: string, answers: string[][]) =>
    request<{ ok: boolean }>(`/api/v1/questions/${encodeURIComponent(requestId)}/reply`, {
      method: 'POST',
      body: JSON.stringify({ answers }),
    }),

  rejectQuestion: (requestId: string) =>
    request<{ ok: boolean }>(`/api/v1/questions/${encodeURIComponent(requestId)}/reject`, {
      method: 'POST',
    }),

  getContext: (projectRoot: string, sessionId: string) => {
    const params = new URLSearchParams({ project_root: projectRoot });
    return request<ContextPanelSnapshot>(
      `/api/v1/sessions/${encodeURIComponent(sessionId)}/context?${params.toString()}`,
    );
  },

  setToolPermission: (
    projectRoot: string,
    sessionId: string,
    toolName: string,
    effect: 'allow' | 'ask' | 'deny',
  ) =>
    request<ContextPanelSnapshot>(
      `/api/v1/sessions/${encodeURIComponent(sessionId)}/tools/permission`,
      {
        method: 'POST',
        body: JSON.stringify({
          project_root: projectRoot,
          tool_name: toolName,
          effect,
        }),
      },
    ),

  getAgentTranscript: (projectRoot: string, sessionId: string, agentId: string) => {
    const params = new URLSearchParams({ project_root: projectRoot });
    return request<{ agent_id: string; transcript: string }>(
      `/api/v1/sessions/${encodeURIComponent(sessionId)}/agents/${encodeURIComponent(agentId)}/transcript?${params.toString()}`,
    );
  },

  getSettings: (projectRoot: string, sessionId: string, scope = 'chat') => {
    const params = new URLSearchParams({
      project_root: projectRoot,
      session_id: sessionId,
      scope,
    });
    return request<WebSettings>(`/api/v1/settings?${params.toString()}`);
  },

  getPersonalSettings: () => request<WebSettings>('/api/v1/settings/personal'),

  patchPersonalSettings: (payload: Partial<ApplyWebSettingsRequest>) =>
    request<{ ok: boolean }>('/api/v1/settings/personal', {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  applySettings: (payload: ApplyWebSettingsRequest) =>
    request<{ ok: boolean }>('/api/v1/settings', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  sttStatus: () =>
    request<{
      active_backend: string;
      driver?: string;
      drivers?: { id: string; name: string }[];
      drivers_error?: string;
      error?: string;
      wuji_reachable?: boolean;
    }>('/api/v1/stt/status'),

  ttsStatus: () =>
    request<{
      active_backend: string;
      driver?: string;
      drivers?: { id: string; name: string }[];
      models?: string[];
      drivers_error?: string;
      error?: string;
      wuji_reachable?: boolean;
    }>('/api/v1/tts/status'),

  getTTSScript: (text: string, language?: string, signal?: AbortSignal) =>
    fetch('/api/v1/tts/script', {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      signal,
      body: JSON.stringify({
        text,
        language: language && language !== 'auto' ? language : undefined,
      }),
    }).then(async (res) => {
      if (!res.ok) {
        if (res.status === 401) notifyNativeAuthExpired();
        throw new Error(`HTTP ${res.status}`);
      }
      return (await res.json()) as { backend: string; script: string; sentences: string[] };
    }),

  speakTTS: async (
    text: string,
    opts?: { language?: string; voice?: string; speed?: number; signal?: AbortSignal },
  ): Promise<{ mode: 'audio'; blob: Blob } | { mode: 'browser'; script: string }> => {
    const res = await fetch('/api/v1/tts/speak', {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      signal: opts?.signal,
      body: JSON.stringify({
        text,
        language: opts?.language && opts.language !== 'auto' ? opts.language : undefined,
        voice: opts?.voice || undefined,
        speed: opts?.speed && opts.speed > 0 ? opts.speed : undefined,
      }),
    });
    if (!res.ok) {
      if (res.status === 401) notifyNativeAuthExpired();
      const raw = await res.text();
      let msg = `HTTP ${res.status}`;
      try {
        const parsed = JSON.parse(raw) as ApiError;
        if (parsed.error) msg = parsed.error;
      } catch {
        if (raw) msg = raw;
      }
      throw new Error(msg);
    }
    const ct = res.headers.get('content-type') || '';
    if (ct.includes('application/json')) {
      const json = (await res.json()) as { backend?: string; script?: string };
      return { mode: 'browser', script: json.script || '' };
    }
    return { mode: 'audio', blob: await res.blob() };
  },

  transcribeSTT: async (audio: Blob, language?: string) => {
    const body = new FormData();
    const filename = audio.type.includes('ogg') ? 'speech.ogg' : audio.type.includes('mp4') ? 'speech.mp4' : 'speech.webm';
    body.append('file', audio, filename);
    if (language && language !== 'auto') body.append('language', language);
    const res = await fetch('/api/v1/stt/transcribe', {
      method: 'POST',
      credentials: 'include',
      body,
    });
    const text = await res.text();
    if (!res.ok) {
      if (res.status === 401) {
        notifyNativeAuthExpired();
      }
      let msg = `HTTP ${res.status}`;
      try {
        const parsed = JSON.parse(text) as ApiError;
        if (parsed.error) msg = parsed.error;
      } catch {
        if (text) msg = text;
      }
      throw new Error(msg);
    }
    return (text ? JSON.parse(text) : { text: '' }) as { text: string; backend: string; driver: string };
  },

  listProviderModels: (providerId: string) =>
    request<ProviderModelsResponse>(
      `/api/v1/providers/${encodeURIComponent(providerId)}/models`,
    ),

  search: (query: string, currentSession = '', limit = 40) => {
    const params = new URLSearchParams();
    params.set('q', query);
    if (currentSession) params.set('current_session', currentSession);
    if (limit > 0) params.set('limit', String(limit));
    return request<GlobalSearchResponse>(`/api/v1/search?${params.toString()}`);
  },
};
