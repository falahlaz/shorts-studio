import type { Activity, Agent, Job, Platform, Stage } from './api'

export const stageLabel: Record<Stage, string> = {
  handoff: 'Handoff',
  production: 'Produksi',
  review: 'Review',
  final_render: 'Render final',
  final: 'Final',
  distribution: 'Distribusi',
  published: 'Tayang',
}

/** Text color per stage; matches the Modern design tokens. */
export const stageTone: Record<Stage, string> = {
  handoff: 'text-chatgpt',
  production: 'text-running',
  review: 'text-attention',
  final_render: 'text-running',
  final: 'text-fg',
  distribution: 'text-done',
  published: 'text-done',
}

/** Card backdrop when an episode has no thumbnail yet. */
export const stageBackdrop: Record<Stage, string> = {
  handoff: '#141519',
  production: '#1C3330',
  review: '#2B3A5C',
  final_render: '#1C3330',
  final: '#3A4434',
  distribution: '#4A2A24',
  published: '#2E2A3A',
}

export const platformLabel: Record<Platform, string> = { youtube: 'YouTube', tiktok: 'TikTok', facebook: 'Facebook' }
export const platformShort: Record<Platform, string> = { youtube: 'YT', tiktok: 'TT', facebook: 'FB' }

export const jobKindLabel: Record<Job['kind'], string> = {
  produce: 'Produksi preview',
  revise: 'Revisi',
  final: 'Render final',
}

export const agentLabel: Record<Agent, string> = { codex: 'Codex', claude: 'Claude' }

export const jobStatusLabel: Record<Job['status'], string> = {
  queued: 'Antre',
  running: 'Jalan',
  needs_attention: 'Butuh lo',
  succeeded: 'Selesai',
  failed: 'Gagal',
  cancelled: 'Dibatalkan',
}

export function timecode(ms: number | null | undefined) {
  if (ms == null || !Number.isFinite(ms)) return '–'
  const s = Math.max(0, Math.floor(ms / 1000))
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

export function bytes(n: number) {
  if (n < 1024) return `${n} B`
  if (n < 1024 ** 2) return `${(n / 1024).toFixed(0)} KB`
  if (n < 1024 ** 3) return `${(n / 1024 ** 2).toFixed(1)} MB`
  return `${(n / 1024 ** 3).toFixed(2)} GB`
}

const rtf = new Intl.RelativeTimeFormat('id', { numeric: 'auto' })
export function ago(iso: string | undefined) {
  if (!iso) return ''
  const diff = (new Date(iso).getTime() - Date.now()) / 1000
  const abs = Math.abs(diff)
  if (abs < 45) return 'barusan'
  if (abs < 3600) return rtf.format(Math.round(diff / 60), 'minute')
  if (abs < 86400) return rtf.format(Math.round(diff / 3600), 'hour')
  if (abs < 86400 * 30) return rtf.format(Math.round(diff / 86400), 'day')
  return new Date(iso).toLocaleDateString('id-ID', { day: 'numeric', month: 'short', year: 'numeric' })
}

export function clock(iso: string | undefined) {
  if (!iso) return ''
  return new Date(iso).toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit' })
}

export function duration(from?: string, to?: string) {
  if (!from) return ''
  const s = Math.max(0, Math.round(((to ? new Date(to) : new Date()).getTime() - new Date(from).getTime()) / 1000))
  if (s < 60) return `${s} dtk`
  if (s < 3600) return `${Math.floor(s / 60)} mnt ${s % 60} dtk`
  return `${Math.floor(s / 3600)} j ${Math.floor((s % 3600) / 60)} mnt`
}

export function actorName(a: string) {
  if (a.startsWith('user:')) return a.slice(5)
  return { chatgpt: 'ChatGPT', codex: 'Codex', claude: 'Claude', system: 'Sistem', 'upload-link': 'Link upload', owner: 'Owner' }[a] ?? a
}

/** Plain-language description of an activity row. */
export function activityText(a: Activity) {
  const d = a.detail as Record<string, string | number | string[] | undefined>
  switch (a.verb) {
    case 'episode.created':
      return `membuat ${d.code} “${d.title}”`
    case 'episode.imported':
      return 'mengimpor episode lama'
    case 'file.saved':
      return `menyimpan ${d.path}`
    case 'publish.saved':
      return `menyimpan caption ${platformLabel[d.platform as Platform] ?? d.platform}`
    case 'handoff.ready':
      return Array.isArray(d.missing) && d.missing.length ? `menandai handoff siap (kurang ${d.missing.join(', ')})` : 'menandai handoff lengkap'
    case 'job.queued':
      return `mengantrekan ${jobKindLabel[d.kind as Job['kind']] ?? d.kind}${d.revision ? ` → ${d.revision}` : ''}${d.agent ? ` (${agentLabel[d.agent as Agent] ?? d.agent})` : ''}`
    case 'job.started':
      return `mulai ${jobKindLabel[d.kind as Job['kind']] ?? d.kind}`
    case 'job.succeeded':
      return `selesai ${jobKindLabel[d.kind as Job['kind']] ?? d.kind}`
    case 'job.failed':
      return `gagal: ${d.reason ?? ''}`
    case 'job.needs_attention':
      return `butuh keputusan: ${d.reason ?? ''}`
    case 'episode.cleaned':
      return `membersihkan ${bytes(Number(d.bytes))} file sisa render`
    case 'job.cancelled':
      return 'job dibatalkan'
    case 'job.cancel_requested':
      return 'meminta job dihentikan'
    case 'stage.changed':
      return `tahap ${stageLabel[d.from as Stage] ?? d.from} → ${stageLabel[d.to as Stage] ?? d.to}`
    case 'note.added':
      return `menambah catatan review ${d.revision ?? ''}`
    case 'prompt.submitted':
      return 'mengirim prompt revisi'
    case 'final.approved':
      return 'menyetujui final, siap distribusi'
    case 'publication.published':
      return `tayang di ${platformLabel[d.platform as Platform] ?? d.platform}`
    case 'publication.skipped':
      return `melewati ${platformLabel[d.platform as Platform] ?? d.platform}`
    case 'publication.pending':
      return `membuka lagi ${platformLabel[d.platform as Platform] ?? d.platform}`
  }
  return a.verb
}

export function slugify(s: string) {
  return s
    .toLowerCase()
    .normalize('NFKD')
    .replace(/[̀-ͯ]/g, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 60)
}
