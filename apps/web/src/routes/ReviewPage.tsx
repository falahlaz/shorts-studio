import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, Check, Download, Grid2x2, Maximize, Pause, Play, Sparkles, Trash2 } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { CheckRow, episodePath } from '@/components/EpisodeBits'
import { TextPreview } from '@/routes/EpisodePage'
import { Button, CopyButton, Dialog, ErrorText, Mono, Segmented, Skeleton, Tabs, Textarea } from '@/components/ui'
import { api, fileURL, posterURL, type Agent, type EpisodeDetail, type Note, type Prompt } from '@/lib/api'
import { AgentPicker, useAgent } from '@/components/AgentPicker'
import { cn } from '@/lib/cn'
import { agentLabel, ago, timecode } from '@/lib/format'
import { useEpisodeFromRoute } from '@/lib/episode'
import { useLiveSync } from '@/lib/live'

export function ReviewPage() {
  useLiveSync()
  const { detail, error, loading } = useEpisodeFromRoute()
  if (loading) return <Skeleton className="m-8 h-[70vh]" />
  if (error || !detail.data) return <ErrorText error={error ?? 'Episode tidak ditemukan'} />
  return <Review e={detail.data} />
}

function Review({ e }: { e: EpisodeDetail }) {
  const reviewMedia = e.media.filter((m) => m.revision.startsWith('r'))
  const [rev, setRev] = useState(reviewMedia.at(-1)?.revision ?? '')
  useEffect(() => {
    // Jump to a newly arrived revision.
    const last = reviewMedia.at(-1)?.revision
    if (last && last > rev) setRev(last)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [reviewMedia.length])
  const media = reviewMedia.find((m) => m.revision === rev)
  const revision = e.revisions?.find((r) => r.label === rev)
  const queued = e.jobs?.find((j) => (j.status === 'queued' || j.status === 'running') && j.kind !== 'final')
  const video = useRef<HTMLVideoElement>(null)
  const noteInput = useRef<HTMLInputElement>(null)
  const [t, setT] = useState(0)
  const [dur, setDur] = useState(0)
  const [playing, setPlaying] = useState(false)
  const [sheet, setSheet] = useState(false)
  const [tab, setTab] = useState<'notes' | 'reports' | 'files'>('notes')
  const navigate = useNavigate()
  const qc = useQueryClient()

  const notes = useQuery({ queryKey: ['notes', e.id, rev], queryFn: () => api.notes(e.id, rev), enabled: !!rev })
  const [agent, setAgent] = useAgent(e)
  const final = useMutation({
    mutationFn: () => api.startJob(e.id, 'final', agent),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['episode', e.id] })
      navigate(episodePath(e))
    },
  })

  const seek = (ms: number) => {
    if (video.current) video.current.currentTime = ms / 1000
  }
  const toggle = () => {
    const v = video.current
    if (!v) return
    if (v.paused) v.play()
    else v.pause()
  }

  // Keyboard: space play/pause, N new note at current time, ←/→ 1s.
  useEffect(() => {
    const onKey = (ev: KeyboardEvent) => {
      const tag = (ev.target as HTMLElement).tagName
      if (tag === 'INPUT' || tag === 'TEXTAREA') return
      if (ev.key === ' ') {
        ev.preventDefault()
        toggle()
      } else if (ev.key === 'n' || ev.key === 'N') {
        ev.preventDefault()
        video.current?.pause()
        noteInput.current?.focus()
      } else if (ev.key === 'ArrowLeft' && video.current) video.current.currentTime -= 1
      else if (ev.key === 'ArrowRight' && video.current) video.current.currentTime += 1
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  return (
    <div className="flex min-h-dvh flex-col lg:h-dvh">
      <header className="flex flex-wrap items-center gap-3 border-b border-line px-4 py-3 md:px-5">
        <Link to={episodePath(e)} aria-label="Kembali ke episode" className="flex size-9 items-center justify-center rounded-[10px] border border-line hover:bg-surface">
          <ArrowLeft size={17} aria-hidden="true" />
        </Link>
        <div className="min-w-0">
          <Mono className="text-[11px]">
            {e.code} · {e.channel_name}
          </Mono>
          <div className="truncate text-base font-semibold tracking-[-0.01em]">{e.title}</div>
        </div>
        {reviewMedia.length > 0 && (
          <Segmented
            className="md:ml-6"
            value={rev}
            onChange={setRev}
            options={[
              ...reviewMedia.map((m) => ({ value: m.revision, label: m.revision })),
              ...(queued?.revision && !reviewMedia.some((m) => m.revision === queued.revision)
                ? [{ value: '__queued', label: <span className="text-subtle">{queued.revision} · antre</span> }]
                : []),
            ]}
          />
        )}
        <div className="ml-auto flex flex-wrap items-center gap-2">
          {media?.archive && (
            <a href={fileURL(e.id, media.archive, true)} className="inline-flex h-[38px] items-center gap-2 rounded-[10px] border border-line-strong px-3.5 text-sm hover:bg-surface-2">
              <Download size={15} aria-hidden="true" /> ZIP review
            </a>
          )}
          <AgentPicker value={agent} onChange={setAgent} />
          <Button
            variant="primary"
            className="h-[38px]"
            disabled={e.stage !== 'review' || !!queued || final.isPending || e.legacy}
            onClick={() => final.mutate()}
            title={e.stage !== 'review' ? 'Hanya dari tahap review' : undefined}
          >
            Approve & render final
          </Button>
        </div>
        <ErrorText error={final.error} />
      </header>

      <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
        <section className="flex min-w-0 flex-1 flex-col gap-4 p-4 md:p-6">
          {media?.video ? (
            <>
              <div className="flex min-h-0 flex-1 items-center justify-center gap-6">
                <div className="relative aspect-[9/16] h-full max-h-[min(70vh,640px)] overflow-hidden rounded-2xl bg-black">
                  <video
                    ref={video}
                    key={media.video}
                    src={fileURL(e.id, media.video)}
                    poster={posterURL(e.id, media.video)}
                    playsInline
                    preload="metadata"
                    onClick={toggle}
                    onTimeUpdate={(ev) => setT(ev.currentTarget.currentTime * 1000)}
                    onLoadedMetadata={(ev) => setDur(ev.currentTarget.duration * 1000)}
                    onPlay={() => setPlaying(true)}
                    onPause={() => setPlaying(false)}
                    className="size-full object-contain"
                  />
                  <span className="absolute top-3 left-3 rounded-md bg-bg/60 px-2 py-0.5 font-mono text-[11px]">{rev}</span>
                </div>
                <div className="hidden flex-col gap-2.5 self-center sm:flex">
                  <SideButton label="Layar penuh" onClick={() => video.current?.requestFullscreen()}>
                    <Maximize size={18} aria-hidden="true" />
                  </SideButton>
                  {media.contact_sheet && (
                    <SideButton label="Contact sheet" onClick={() => setSheet(true)}>
                      <Grid2x2 size={18} aria-hidden="true" />
                    </SideButton>
                  )}
                </div>
              </div>
              <Timeline t={t} dur={dur} playing={playing} notes={notes.data ?? []} onToggle={toggle} onSeek={seek} />
            </>
          ) : (
            <div className="flex flex-1 items-center justify-center text-sm text-subtle">
              {queued ? `${agentLabel[queued.agent]} sedang menyiapkan preview…` : 'Belum ada preview untuk di-review.'}
            </div>
          )}
          {revision && (
            <div className="flex flex-wrap gap-x-5 gap-y-1">
              <CheckRow label="Validasi teknis" value={revision.technical} />
              <CheckRow label="Lisensi" value={revision.licensing} />
              <CheckRow label="Fact-check" value={revision.fact_check} />
            </div>
          )}
        </section>

        <aside className="flex min-h-0 flex-col border-t border-line lg:w-[400px] lg:flex-none lg:border-t-0 lg:border-l">
          <Tabs
            value={tab}
            onChange={setTab}
            options={[
              { value: 'notes', label: `Catatan · ${notes.data?.filter((n) => !n.resolved).length ?? 0}` },
              { value: 'reports', label: 'Laporan' },
              { value: 'files', label: 'File' },
            ]}
          />
          <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-4">
            {tab === 'notes' && (
              <>
                <NoteList e={e} notes={notes.data ?? []} onSeek={seek} />
                {rev && <NoteComposer e={e} rev={rev} t={t} inputRef={noteInput} />}
                <PromptPanel e={e} rev={rev} agent={agent} />
              </>
            )}
            {tab === 'reports' && <Reports e={e} paths={media?.reports ?? []} />}
            {tab === 'files' && (
              <div className="flex flex-col">
                {e.files
                  .filter((f) => f.revision === rev)
                  .map((f) => (
                    <a key={f.path} href={fileURL(e.id, f.path, true)} className="flex items-center gap-2 border-b border-line py-2 text-sm hover:text-fg">
                      <span className="min-w-0 flex-1 truncate font-mono text-[12.5px] text-fg-soft">{f.path.split('/').slice(2).join('/')}</span>
                      <Download size={14} className="text-subtle" aria-hidden="true" />
                    </a>
                  ))}
              </div>
            )}
          </div>
        </aside>
      </div>

      {media?.contact_sheet && (
        <Dialog open={sheet} onClose={() => setSheet(false)} title={`Contact sheet ${rev}`} wide>
          <img src={fileURL(e.id, media.contact_sheet)} alt="Contact sheet" className="max-h-[75vh] w-full rounded-xl object-contain" />
          <Button variant="ghost" className="self-end" onClick={() => setSheet(false)}>
            Tutup
          </Button>
        </Dialog>
      )}
    </div>
  )
}

function SideButton({ label, onClick, children }: { label: string; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label={label}
      title={label}
      className="flex size-11 items-center justify-center rounded-xl border border-line bg-surface text-muted hover:text-fg"
    >
      {children}
    </button>
  )
}

function Timeline({
  t,
  dur,
  playing,
  notes,
  onToggle,
  onSeek,
}: {
  t: number
  dur: number
  playing: boolean
  notes: Note[]
  onToggle: () => void
  onSeek: (ms: number) => void
}) {
  const bar = useRef<HTMLDivElement>(null)
  const pct = dur ? Math.min(100, (t / dur) * 100) : 0
  const marks = notes.filter((n) => n.timecode_ms != null)
  const seekAt = (clientX: number) => {
    const r = bar.current?.getBoundingClientRect()
    if (!r || !dur) return
    onSeek(Math.max(0, Math.min(1, (clientX - r.left) / r.width)) * dur)
  }
  return (
    <div className="flex items-center gap-3.5 rounded-[14px] border border-line bg-surface px-4 py-3">
      <button
        type="button"
        onClick={onToggle}
        aria-label={playing ? 'Jeda' : 'Putar'}
        className="flex size-9 shrink-0 items-center justify-center rounded-full bg-fg text-bg"
      >
        {playing ? <Pause size={15} fill="currentColor" aria-hidden="true" /> : <Play size={15} fill="currentColor" aria-hidden="true" />}
      </button>
      <span className="font-mono text-xs">{timecode(t)}</span>
      <div
        ref={bar}
        role="slider"
        tabIndex={0}
        aria-label="Posisi video"
        aria-valuemin={0}
        aria-valuemax={Math.round(dur / 1000)}
        aria-valuenow={Math.round(t / 1000)}
        onPointerDown={(ev) => {
          ev.currentTarget.setPointerCapture(ev.pointerId)
          seekAt(ev.clientX)
        }}
        onPointerMove={(ev) => ev.buttons && seekAt(ev.clientX)}
        className="relative flex h-7 flex-1 cursor-pointer items-center"
      >
        <div className="absolute inset-x-0 h-1 rounded-full bg-raised" />
        <div className="absolute left-0 h-1 rounded-full bg-fg" style={{ width: `${pct}%` }} />
        <div className="absolute size-3.5 -translate-x-1/2 rounded-full bg-fg shadow-[0_0_0_4px_rgba(242,243,245,0.15)]" style={{ left: `${pct}%` }} />
        {dur > 0 &&
          marks.map((n, i) => (
            <button
              key={n.id}
              type="button"
              onPointerDown={(ev) => ev.stopPropagation()}
              onClick={() => onSeek(n.timecode_ms!)}
              title={n.body}
              aria-label={`Catatan ${i + 1} di ${timecode(n.timecode_ms)}`}
              className={cn(
                'absolute -top-1.5 flex size-[18px] -translate-x-1/2 items-center justify-center rounded-[6px_6px_6px_0] text-[10px] font-bold text-bg',
                n.resolved ? 'bg-subtle' : 'bg-attention',
              )}
              style={{ left: `${Math.min(100, (n.timecode_ms! / dur) * 100)}%` }}
            >
              {i + 1}
            </button>
          ))}
      </div>
      <span className="font-mono text-xs text-subtle">{timecode(dur)}</span>
    </div>
  )
}

function NoteList({ e, notes, onSeek }: { e: EpisodeDetail; notes: Note[]; onSeek: (ms: number) => void }) {
  const qc = useQueryClient()
  const refresh = () => qc.invalidateQueries({ queryKey: ['notes', e.id] })
  const resolve = useMutation({ mutationFn: (n: Note) => api.updateNote(e.id, n.id, { resolved: !n.resolved }), onSuccess: refresh })
  const del = useMutation({ mutationFn: (n: Note) => api.deleteNote(e.id, n.id), onSuccess: refresh })
  const timed = useMemo(() => notes.filter((n) => n.timecode_ms != null), [notes])
  if (!notes.length) return <p className="text-sm text-subtle">Belum ada catatan. Jeda video lalu tekan N untuk mencatat di detik itu.</p>
  return (
    <ul className="flex flex-col gap-2.5">
      {notes.map((n) => {
        const idx = timed.indexOf(n)
        return (
          <li key={n.id} className={cn('group flex gap-3 rounded-xl border border-line bg-surface px-3.5 py-3', n.resolved && 'opacity-55')}>
            <button
              type="button"
              disabled={n.timecode_ms == null}
              onClick={() => n.timecode_ms != null && onSeek(n.timecode_ms)}
              className={cn(
                'flex size-[22px] shrink-0 items-center justify-center rounded-[7px_7px_7px_0] text-[11px] font-bold text-bg',
                n.resolved ? 'bg-subtle' : 'bg-attention',
              )}
              aria-label={n.timecode_ms != null ? `Lompat ke ${timecode(n.timecode_ms)}` : 'Catatan umum'}
            >
              {idx >= 0 ? idx + 1 : '•'}
            </button>
            <div className="flex min-w-0 flex-1 flex-col gap-1">
              <Mono className="text-[11px]">
                {n.timecode_ms != null ? timecode(n.timecode_ms) : 'umum'} · {n.author || 'Owner'}
              </Mono>
              <p className={cn('text-sm leading-relaxed text-fg-soft', n.resolved && 'line-through')}>{n.body}</p>
            </div>
            <div className="flex shrink-0 flex-col gap-1 opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100">
              <button type="button" onClick={() => resolve.mutate(n)} aria-label={n.resolved ? 'Buka lagi' : 'Tandai beres'} className="text-subtle hover:text-done">
                <Check size={15} aria-hidden="true" />
              </button>
              <button type="button" onClick={() => del.mutate(n)} aria-label="Hapus catatan" className="text-subtle hover:text-danger">
                <Trash2 size={14} aria-hidden="true" />
              </button>
            </div>
          </li>
        )
      })}
    </ul>
  )
}

function NoteComposer({ e, rev, t, inputRef }: { e: EpisodeDetail; rev: string; t: number; inputRef: React.RefObject<HTMLInputElement | null> }) {
  const [body, setBody] = useState('')
  const [pinned, setPinned] = useState(true)
  const qc = useQueryClient()
  const add = useMutation({
    mutationFn: () => api.addNote(e.id, { revision: rev, timecode_ms: pinned ? Math.round(t) : null, body }),
    onSuccess: () => {
      setBody('')
      qc.invalidateQueries({ queryKey: ['notes', e.id] })
    },
  })
  return (
    <form
      onSubmit={(ev) => {
        ev.preventDefault()
        if (body.trim()) add.mutate()
      }}
      className="flex items-center gap-2.5 rounded-xl border border-line-strong px-3 py-2.5 focus-within:border-subtle"
    >
      <button
        type="button"
        onClick={() => setPinned(!pinned)}
        title={pinned ? 'Catatan di detik ini (klik untuk catatan umum)' : 'Catatan umum (klik untuk pakai detik)'}
        className={cn('shrink-0 rounded-md px-1.5 py-0.5 font-mono text-[11px]', pinned ? 'bg-surface-2 text-attention' : 'bg-surface-2 text-subtle')}
      >
        {pinned ? `@${timecode(t)}` : 'umum'}
      </button>
      <label htmlFor="note-body" className="sr-only">
        Tulis catatan
      </label>
      <input
        id="note-body"
        ref={inputRef}
        value={body}
        onChange={(ev) => setBody(ev.target.value)}
        placeholder="Tulis catatan"
        className="min-w-0 flex-1 bg-transparent text-sm text-fg outline-none placeholder:text-subtle"
      />
      <Mono className="text-[11px]">↵</Mono>
      <ErrorText error={add.error} />
    </form>
  )
}

/** ChatGPT's (or the owner's) revision prompt, ready to run with the picked agent. */
function PromptPanel({ e, rev, agent }: { e: EpisodeDetail; rev: string; agent: Agent }) {
  const draft = e.prompts?.find((p) => p.status === 'draft')
  const [editing, setEditing] = useState(false)
  const [writing, setWriting] = useState(false)
  const qc = useQueryClient()
  const navigate = useNavigate()
  const brief = useQuery({ queryKey: ['brief', e.id, rev], queryFn: () => api.reviewBrief(e.id, rev), enabled: !!rev })
  const run = useMutation({
    mutationFn: (p: Prompt) => api.startJob(e.id, 'revise', agent, p.id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['episode', e.id] })
      navigate(episodePath(e))
    },
  })
  const discard = useMutation({
    mutationFn: (p: Prompt) => api.updatePrompt(e.id, p.id, { discard: true }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['episode', e.id] }),
  })
  return (
    <div className="mt-1 rounded-[14px] bg-[#2a2650] p-px">
      <div className="flex flex-col gap-2.5 rounded-[13px] bg-[#100f17] p-3.5">
        <div className="flex items-center justify-between">
          <span className="flex items-center gap-2 text-[13px] font-semibold text-chatgpt">
            <Sparkles size={14} aria-hidden="true" /> Prompt revisi
          </span>
          {draft && <span className="text-[11px] text-subtle">{ago(draft.created_at)} · {draft.source === 'chatgpt' ? 'ChatGPT' : 'manual'}</span>}
        </div>
        {draft ? (
          <>
            <pre className="max-h-[220px] overflow-y-auto font-mono text-xs leading-relaxed whitespace-pre-wrap text-[#b7b9c0]">{draft.body}</pre>
            <div className="flex gap-2">
              <button
                type="button"
                disabled={run.isPending || e.stage !== 'review' || e.legacy}
                onClick={() => run.mutate(draft)}
                className="h-[38px] flex-1 rounded-[10px] bg-chatgpt text-sm font-semibold text-[#14102a] disabled:opacity-50"
              >
                Jalankan di {agentLabel[agent]}
              </button>
              <Button variant="secondary" className="h-[38px]" onClick={() => setEditing(true)}>
                Edit
              </Button>
              <Button variant="ghost" className="h-[38px]" onClick={() => discard.mutate(draft)} aria-label="Buang prompt">
                <Trash2 size={15} aria-hidden="true" />
              </Button>
            </div>
            <ErrorText error={run.error ?? discard.error} />
            <PromptEditor e={e} prompt={draft} open={editing} onClose={() => setEditing(false)} />
          </>
        ) : (
          <>
            <p className="text-[13px] leading-relaxed text-muted">
              Bilang ke ChatGPT: <span className="text-fg-soft">“cek review {e.code}”</span>. Dia baca catatan lo lewat MCP lalu kirim prompt revisi ke
              sini. MCP lagi bermasalah? Salin brief lalu tempel ke chat.
            </p>
            <div className="flex flex-wrap gap-2">
              {brief.data && <CopyButton text={brief.data.markdown} label="Salin brief" />}
              <button
                type="button"
                onClick={() => setWriting(true)}
                className="inline-flex h-8 items-center rounded-lg px-2.5 text-[13px] text-muted hover:bg-surface-2 hover:text-fg"
              >
                Tulis manual
              </button>
            </div>
            <PromptEditor e={e} open={writing} onClose={() => setWriting(false)} />
          </>
        )}
      </div>
    </div>
  )
}

function PromptEditor({ e, prompt, open, onClose }: { e: EpisodeDetail; prompt?: Prompt; open: boolean; onClose: () => void }) {
  const [body, setBody] = useState(prompt?.body ?? '')
  useEffect(() => {
    if (open) setBody(prompt?.body ?? '')
  }, [open, prompt?.body])
  const qc = useQueryClient()
  const save = useMutation({
    mutationFn: () => (prompt ? api.updatePrompt(e.id, prompt.id, { body }) : api.addPrompt(e.id, body).then(() => undefined)),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['episode', e.id] })
      onClose()
    },
  })
  return (
    <Dialog open={open} onClose={onClose} title={prompt ? 'Edit prompt revisi' : 'Prompt revisi manual'} wide>
      <Textarea value={body} onChange={(ev) => setBody(ev.target.value)} rows={14} className="font-mono text-[13px]" />
      <ErrorText error={save.error} />
      <div className="flex justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          Batal
        </Button>
        <Button variant="primary" disabled={save.isPending || body.trim().length < 20} onClick={() => save.mutate()}>
          Simpan
        </Button>
      </div>
    </Dialog>
  )
}

function Reports({ e, paths }: { e: EpisodeDetail; paths: string[] }) {
  const [open, setOpen] = useState<string | null>(null)
  if (!paths.length) return <p className="text-sm text-subtle">Tidak ada laporan .md di revisi ini.</p>
  return (
    <div className="flex flex-col gap-2">
      {paths.map((p) => (
        <button
          key={p}
          type="button"
          onClick={() => setOpen(p)}
          className="rounded-xl border border-line px-3 py-2.5 text-left font-mono text-[13px] hover:border-line-strong hover:bg-surface-2"
        >
          {p.split('/').pop()}
        </button>
      ))}
      {open && <TextPreview id={e.id} path={open} open={!!open} onClose={() => setOpen(null)} />}
    </div>
  )
}
