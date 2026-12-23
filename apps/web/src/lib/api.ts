export type Role = 'owner' | 'publisher'

export interface User {
  id: number
  username: string
  name: string
  role: Role
}

export type Stage = 'handoff' | 'production' | 'review' | 'final_render' | 'final' | 'distribution' | 'published'
export type Platform = 'youtube' | 'tiktok' | 'facebook'

export interface Publication {
  platform: Platform
  status: 'pending' | 'published' | 'skipped'
  url?: string
  assignee?: string
  published_at?: string
}

export interface Episode {
  id: number
  channel: string
  channel_name: string
  code: string
  slug: string
  title: string
  language: string
  topic_keys: string[]
  stage: Stage
  needs_attention: boolean
  attention_reason?: string
  dir: string
  legacy: boolean
  created_at: string
  updated_at: string
  thumbnail?: string
  poster_video?: string
  missing_handoff: string[]
  publications: Publication[]
}

export interface EpFile {
  path: string
  area: 'handoff' | 'review' | 'final' | 'publish' | 'other'
  kind: 'video' | 'image' | 'text' | 'json' | 'archive' | 'audio' | 'other'
  size: number
  mtime: string
  revision?: string
}

export interface Revision {
  label: string
  kind: 'review' | 'final'
  dir: string
  fact_check: Check
  technical: Check
  licensing: Check
  created_at: string
}
export type Check = 'pass' | 'fail' | 'unknown'

export interface PublishPackage {
  platform: Platform
  title: string
  description: string
  hashtags: string
  updated_at: string
}

export interface Activity {
  id: number
  ts: string
  actor: string
  episode_id?: number
  code?: string
  verb: string
  detail: Record<string, unknown>
}

export interface Media {
  revision: string
  video?: string
  contact_sheet?: string
  images: string[]
  reports: string[]
  archive?: string
}

export type JobStatus = 'queued' | 'running' | 'needs_attention' | 'succeeded' | 'failed' | 'cancelled'
export type Agent = 'codex' | 'claude'
export interface Job {
  id: number
  episode_id: number
  code: string
  title: string
  kind: 'produce' | 'revise' | 'final'
  agent: Agent
  prompt_id?: number
  status: JobStatus
  attention_reason?: string
  revision?: string
  cancel_requested: boolean
  created_at: string
  started_at?: string
  finished_at?: string
  heartbeat_at?: string
  exit_code?: number
  summary?: string
  requested_by?: string
  last_line?: string
}

export interface JobEvent {
  seq: number
  ts: string
  type: 'log' | 'progress' | 'status'
  payload: { kind?: string; text?: string }
}

export interface Prompt {
  id: number
  base_revision?: string
  body: string
  source: 'chatgpt' | 'manual'
  status: 'draft' | 'queued' | 'run' | 'discarded'
  created_at: string
}

export interface Note {
  id: number
  revision: string
  timecode_ms: number | null
  body: string
  author: string
  resolved: boolean
  created_at: string
}

export interface EpisodeDetail extends Episode {
  files: EpFile[]
  revisions: Revision[] | null
  publish: PublishPackage[]
  activity: Activity[] | null
  media: Media[]
  jobs?: Job[]
  prompts?: Prompt[]
}

export interface CleanupReport {
  bytes: number
  shared_bytes: number
  episodes: { id: number; code: string; bytes: number }[]
}

export interface Settings {
  public_url: string
  mcp_enabled: boolean
  mcp_url_hint: string
  worker_enabled: boolean
  worker_last_seen: string
  worker_agents: Agent[]
  version: string
}

export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message)
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new ApiError(res.status, (data as { error?: string }).error ?? `HTTP ${res.status}`)
  return data as T
}

const q = (o: Record<string, string | number | undefined>) => {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(o)) if (v !== undefined && v !== '') p.set(k, String(v))
  const s = p.toString()
  return s ? `?${s}` : ''
}

export const fileURL = (id: number, path: string, download = false) =>
  `/api/episodes/${id}/file${q({ path, download: download ? 1 : undefined })}`
export const posterURL = (id: number, path: string) => `/api/episodes/${id}/poster${q({ path })}`

export const api = {
  me: () => request<User>('GET', '/api/me'),
  login: (username: string, password: string) => request<User>('POST', '/api/auth/login', { username, password }),
  logout: () => request<void>('POST', '/api/auth/logout'),
  changePassword: (current: string, next: string) => request<void>('POST', '/api/me/password', { current, next }),
  health: () => request<{ status: string; version: string }>('GET', '/healthz'),

  episodes: (stage?: string) => request<Episode[]>('GET', `/api/episodes${q({ stage })}`),
  episode: (id: number) => request<EpisodeDetail>('GET', `/api/episodes/${id}`),
  lookup: (channel: string, code: string) => request<{ id: number }>('GET', `/api/lookup/${channel}/${code}`),
  createEpisode: (b: { title: string; slug: string; code?: string; channel?: string; language?: string }) =>
    request<Episode>('POST', '/api/episodes', b),
  rescan: (id: number) => request<void>('POST', `/api/episodes/${id}/rescan`),
  dismiss: (id: number) => request<void>('POST', `/api/episodes/${id}/attention/dismiss`),
  savePublish: (id: number, p: Platform, b: { title: string; description: string; hashtags: string }) =>
    request<void>('PUT', `/api/episodes/${id}/publish/${p}`, b),
  uploadFile: async (id: number, area: 'handoff' | 'publish', file: File) => {
    const res = await fetch(`/api/episodes/${id}/files/${area}/${encodeURIComponent(file.name)}`, {
      method: 'PUT',
      credentials: 'same-origin',
      body: file,
    })
    const data = await res.json().catch(() => ({}))
    if (!res.ok) throw new ApiError(res.status, (data as { error?: string }).error ?? `HTTP ${res.status}`)
    return data as { path: string }
  },
  startJob: (id: number, kind: Job['kind'], agent: Agent, prompt_id?: number) =>
    request<Job>('POST', `/api/episodes/${id}/jobs`, { kind, agent, prompt_id }),
  jobs: (episode?: number) => request<Job[]>('GET', `/api/jobs${q({ episode })}`),
  jobEvents: (id: number, after = 0) => request<JobEvent[]>('GET', `/api/jobs/${id}/events${q({ after })}`),
  cancelJob: (id: number) => request<void>('POST', `/api/jobs/${id}/cancel`),
  retryJob: (id: number, agent?: Agent) => request<Job>('POST', `/api/jobs/${id}/retry${q({ agent })}`),
  continueJob: (id: number, answer: string) => request<Job>('POST', `/api/jobs/${id}/continue`, { answer }),

  notes: (id: number, revision?: string) => request<Note[]>('GET', `/api/episodes/${id}/notes${q({ revision })}`),
  addNote: (id: number, b: { revision: string; timecode_ms: number | null; body: string }) =>
    request<Note>('POST', `/api/episodes/${id}/notes`, b),
  updateNote: (id: number, nid: number, b: { body?: string; resolved?: boolean }) =>
    request<void>('PATCH', `/api/episodes/${id}/notes/${nid}`, b),
  deleteNote: (id: number, nid: number) => request<void>('DELETE', `/api/episodes/${id}/notes/${nid}`),
  addPrompt: (id: number, body: string) => request<{ id: number }>('POST', `/api/episodes/${id}/prompts`, { body }),
  updatePrompt: (id: number, pid: number, b: { body?: string; discard?: boolean }) =>
    request<void>('PATCH', `/api/episodes/${id}/prompts/${pid}`, b),
  reviewBrief: (id: number, revision?: string) =>
    request<{ markdown: string }>('GET', `/api/episodes/${id}/review-brief${q({ revision })}`),
  setLegacyStage: (id: number, stage: 'review' | 'published') =>
    request<void>('POST', `/api/episodes/${id}/legacy-stage`, { stage }),
  approveFinal: (id: number) => request<void>('POST', `/api/episodes/${id}/approve-final`),
  setPublication: (id: number, p: Platform, b: { status: Publication['status']; url?: string }) =>
    request<void>('POST', `/api/episodes/${id}/publications/${p}`, b),

  publishQueue: () => request<Episode[]>('GET', '/api/publish/queue'),
  activity: () => request<Activity[]>('GET', '/api/activity'),
  importLegacy: () => request<{ added: string[]; skipped: string[] }>('POST', '/api/import-legacy'),
  cleanupCheck: () => request<CleanupReport>('GET', '/api/cleanup'),
  cleanupRun: () => request<CleanupReport>('POST', '/api/cleanup'),
  settings: () => request<Settings>('GET', '/api/settings'),
}
