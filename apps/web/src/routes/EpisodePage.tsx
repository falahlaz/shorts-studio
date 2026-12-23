import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, Download, FileText, ImageIcon, RefreshCw, Upload, X } from 'lucide-react'
import { useRef, useState, type ReactNode } from 'react'
import { Link, useNavigate } from 'react-router'
import { CheckRow, episodePath, PlatformChips } from '@/components/EpisodeBits'
import { JobHeader, JobLog } from '@/components/JobLog'
import {
  Button,
  Card,
  CopyButton,
  Dialog,
  ErrorText,
  Field,
  Input,
  Mono,
  Skeleton,
  Tabs,
  Textarea,
  TonePill,
} from '@/components/ui'
import { api, fileURL, posterURL, type EpFile, type EpisodeDetail, type Platform } from '@/lib/api'
import { AgentPicker, useAgent } from '@/components/AgentPicker'
import { cn } from '@/lib/cn'
import { activityText, actorName, agentLabel, ago, bytes, platformLabel, stageLabel } from '@/lib/format'
import { useEpisodeFromRoute } from '@/lib/episode'

const steps = ['handoff', 'production', 'review', 'final_render', 'final', 'distribution', 'published'] as const

export function EpisodePage() {
  const { detail, error, loading } = useEpisodeFromRoute()
  if (loading) return <PageSkeleton />
  if (error || !detail.data)
    return (
      <div className="p-8">
        <ErrorText error={error ?? 'Episode tidak ditemukan'} />
        <Link to="/" className="mt-3 inline-block text-sm text-muted underline">
          Ke beranda
        </Link>
      </div>
    )
  return <EpisodeView e={detail.data} />
}

function PageSkeleton() {
  return (
    <div className="mx-auto flex max-w-[1180px] flex-col gap-5 px-5 py-6 md:px-8">
      <Skeleton className="h-8 w-64" />
      <Skeleton className="h-40" />
      <Skeleton className="h-80" />
    </div>
  )
}

type Tab = 'overview' | 'publish' | 'files' | 'jobs' | 'activity'

function EpisodeView({ e }: { e: EpisodeDetail }) {
  const [tab, setTab] = useState<Tab>('overview')
  const qc = useQueryClient()
  const dismiss = useMutation({ mutationFn: () => api.dismiss(e.id), onSuccess: () => qc.invalidateQueries({ queryKey: ['episode', e.id] }) })
  const rescan = useMutation({ mutationFn: () => api.rescan(e.id), onSuccess: () => qc.invalidateQueries({ queryKey: ['episode', e.id] }) })

  return (
    <div className="mx-auto flex max-w-[1180px] flex-col gap-5 px-5 py-6 md:px-8">
      <header className="flex flex-wrap items-start gap-3">
        <Link to="/" aria-label="Kembali" className="flex size-9 items-center justify-center rounded-[10px] border border-line hover:bg-surface">
          <ArrowLeft size={17} aria-hidden="true" />
        </Link>
        <div className="min-w-0 flex-1">
          <Mono>
            {e.code} · {e.channel_name}
            {e.legacy ? ' · episode lama' : ''}
          </Mono>
          <h1 className="text-[22px] leading-tight font-semibold tracking-[-0.02em] md:text-[26px]">{e.title}</h1>
        </div>
        <button
          type="button"
          onClick={() => rescan.mutate()}
          title="Pindai ulang folder"
          aria-label="Pindai ulang folder"
          className="flex size-9 items-center justify-center rounded-[10px] text-subtle hover:bg-surface hover:text-fg"
        >
          <RefreshCw size={16} className={cn(rescan.isPending && 'animate-spin')} aria-hidden="true" />
        </button>
      </header>

      <Stepper stage={e.stage} />

      {e.needs_attention && (
        <div className="flex items-start gap-3 rounded-[14px] border border-attention/30 bg-attention/8 px-4 py-3">
          <span className="mt-1.5 size-2 shrink-0 rounded-full bg-attention" aria-hidden="true" />
          <p className="flex-1 text-sm text-fg-soft">{e.attention_reason}</p>
          <button type="button" onClick={() => dismiss.mutate()} aria-label="Tutup pemberitahuan" className="text-subtle hover:text-fg">
            <X size={16} aria-hidden="true" />
          </button>
        </div>
      )}

      <NextAction e={e} />
      {e.legacy && e.publications.length > 0 && <PublicationsCard e={e} />}

      <Card className="overflow-hidden">
        <Tabs
          value={tab}
          onChange={setTab}
          options={[
            { value: 'overview', label: 'Handoff' },
            { value: 'publish', label: 'Paket publish' },
            { value: 'files', label: `File · ${e.files.length}` },
            { value: 'jobs', label: `Produksi · ${e.jobs?.length ?? 0}` },
            { value: 'activity', label: 'Aktivitas' },
          ]}
        />
        <div className="p-4 md:p-5">
          {tab === 'overview' && <HandoffTab e={e} />}
          {tab === 'publish' && <PublishTab e={e} />}
          {tab === 'files' && <FilesTab e={e} />}
          {tab === 'jobs' && <JobsTab e={e} />}
          {tab === 'activity' && <ActivityTab e={e} />}
        </div>
      </Card>
    </div>
  )
}

function Stepper({ stage }: { stage: EpisodeDetail['stage'] }) {
  const idx = steps.indexOf(stage)
  return (
    <ol className="flex items-center gap-1 overflow-x-auto pb-1" aria-label="Tahap episode">
      {steps.map((s, i) => (
        <li key={s} className="flex items-center gap-1" aria-current={i === idx ? 'step' : undefined}>
          <span
            className={cn(
              'whitespace-nowrap rounded-full px-2.5 py-1 text-xs',
              i < idx && 'text-subtle',
              i === idx && 'bg-raised font-medium text-fg',
              i > idx && 'text-subtle/60',
            )}
          >
            {i < idx ? '✓ ' : ''}
            {stageLabel[s]}
          </span>
          {i < steps.length - 1 && <span className="h-px w-3 bg-line-strong" aria-hidden="true" />}
        </li>
      ))}
    </ol>
  )
}

/** The single primary action for the episode's current stage. */
function NextAction({ e }: { e: EpisodeDetail }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const refresh = () => {
    qc.invalidateQueries({ queryKey: ['episode', e.id] })
    qc.invalidateQueries({ queryKey: ['jobs'] })
  }
  const [agent, setAgent] = useAgent(e)
  const produce = useMutation({ mutationFn: () => api.startJob(e.id, 'produce', agent), onSuccess: refresh })
  const approve = useMutation({ mutationFn: () => api.approveFinal(e.id), onSuccess: refresh })
  const legacyStage = useMutation({
    mutationFn: (stage: 'review' | 'published') => api.setLegacyStage(e.id, stage),
    onSuccess: () => {
      refresh()
      qc.invalidateQueries({ queryKey: ['episodes'] })
    },
  })
  const active = e.jobs?.find((j) => j.status === 'running' || j.status === 'queued')
  const lastJob = e.jobs?.[0]
  const finalMedia = e.media.find((m) => m.revision === 'final')
  const latest = e.media.filter((m) => m.revision.startsWith('r')).at(-1)
  const rev = e.revisions?.find((r) => r.label === latest?.revision)

  if (e.legacy) {
    return (
      <Card className="flex flex-wrap items-center gap-4 p-4">
        {finalMedia?.video || latest?.video ? (
          <video
            controls
            preload="metadata"
            src={fileURL(e.id, (finalMedia?.video ?? latest?.video)!)}
            className="aspect-[9/16] w-[180px] rounded-xl bg-black"
          />
        ) : null}
        <p className="flex-1 text-sm text-muted">
          Aset episode lama disimpan di{' '}
          <span className="font-mono text-xs">{e.dir}</span>.
        </p>
        <div className="flex flex-wrap gap-2">
          {e.media.some((m) => m.revision.startsWith('r')) && (
            <Button variant="secondary" onClick={() => navigate(episodePath(e, '/review'))}>
              Putar revisi
            </Button>
          )}
          {e.publications.length === 0 && (
            <Button
              variant="ghost"
              disabled={legacyStage.isPending}
              onClick={() => legacyStage.mutate(e.stage === 'published' ? 'review' : 'published')}
            >
              {e.stage === 'published' ? 'Tandai belum tayang' : 'Tandai sudah tayang'}
            </Button>
          )}
        </div>
        <ErrorText error={legacyStage.error} />
      </Card>
    )
  }

  if (active || ((e.stage === 'production' || e.stage === 'final_render') && lastJob)) {
    const j = active ?? lastJob!
    return (
      <Card className="flex flex-col gap-4 p-4">
        <JobHeader job={j} />
        <JobLog job={j} className="h-[280px]" />
      </Card>
    )
  }

  switch (e.stage) {
    case 'handoff': {
      const missing = e.missing_handoff
      return (
        <Card className="flex flex-col gap-3 p-5 md:flex-row md:items-center">
          <div className="flex-1">
            <h2 className="font-semibold">{missing.length ? 'Handoff belum lengkap' : 'Handoff lengkap'}</h2>
            <p className="mt-1 text-sm text-muted">
              {missing.length
                ? `ChatGPT belum menyimpan: ${missing.join(', ')}.`
                : `${agentLabel[agent]} akan membuat preview pertama (r0001) dari CODEX_PROMPT.md.`}
            </p>
            {agent === 'claude' && (
              <p className="mt-1 text-sm text-attention">Claude belum tersambung ke ElevenLabs. Pilih ini kalau file narasinya sudah ada.</p>
            )}
            <ErrorText error={produce.error} />
          </div>
          <AgentPicker value={agent} onChange={setAgent} className="self-start md:self-auto" />
          <Button variant="primary" disabled={missing.length > 0 || produce.isPending} onClick={() => produce.mutate()}>
            Mulai produksi
          </Button>
        </Card>
      )
    }
    case 'review':
      return (
        <Card className="flex flex-col gap-4 p-4 sm:flex-row">
          {latest?.video && (
            <img
              src={posterURL(e.id, latest.video)}
              alt=""
              className="aspect-[9/16] w-[110px] shrink-0 rounded-xl bg-surface-2 object-cover"
            />
          )}
          <div className="flex flex-1 flex-col gap-2">
            <div className="flex items-center gap-2">
              <TonePill tone="attention">Perlu review</TonePill>
              <Mono>{latest?.revision}</Mono>
            </div>
            {rev && (
              <div className="flex flex-wrap gap-x-4 gap-y-1">
                <CheckRow label="Validasi teknis" value={rev.technical} />
                <CheckRow label="Lisensi" value={rev.licensing} />
                <CheckRow label="Fact-check" value={rev.fact_check} />
              </div>
            )}
            <p className="text-sm text-muted">Tonton, kasih catatan per detik, lalu minta ChatGPT menulis prompt revisi — atau langsung render final.</p>
            <div className="mt-auto flex flex-wrap gap-2 pt-1">
              <Button variant="primary" onClick={() => navigate(episodePath(e, '/review'))}>
                Buka review
              </Button>
            </div>
          </div>
        </Card>
      )
    case 'final':
      return (
        <Card className="flex flex-col gap-4 p-4 sm:flex-row">
          {finalMedia?.video && (
            <video controls preload="metadata" src={fileURL(e.id, finalMedia.video)} className="aspect-[9/16] w-[200px] shrink-0 rounded-xl bg-black" />
          )}
          <div className="flex flex-1 flex-col gap-2">
            <h2 className="font-semibold">Master final siap</h2>
            <p className="text-sm text-muted">Cek sekali lagi. Setelah disetujui, Evira bisa ambil file dan caption dari “Siap upload”.</p>
            <ErrorText error={approve.error} />
            <div className="mt-auto flex flex-wrap gap-2 pt-1">
              <Button variant="primary" disabled={approve.isPending} onClick={() => approve.mutate()}>
                Setujui & kirim ke distribusi
              </Button>
              {finalMedia?.video && (
                <a href={fileURL(e.id, finalMedia.video, true)} className="inline-flex h-10 items-center gap-2 rounded-[10px] border border-line-strong px-4 text-sm hover:bg-surface-2">
                  <Download size={15} aria-hidden="true" /> Unduh
                </a>
              )}
            </div>
          </div>
        </Card>
      )
    case 'distribution':
    case 'published':
      return <PublicationsCard e={e} />
  }
  return null
}

export function PublicationsCard({ e }: { e: EpisodeDetail }) {
  return (
    <Card className="flex flex-col gap-3 p-4">
      <div className="flex items-center justify-between">
        <h2 className="font-semibold">{e.stage === 'published' ? 'Sudah tayang' : 'Distribusi'}</h2>
        <PlatformChips pubs={e.publications} />
      </div>
      <div className="flex flex-col divide-y divide-line">
        {e.publications.map((p) => (
          <PublicationRow key={p.platform} e={e} platform={p.platform} />
        ))}
      </div>
    </Card>
  )
}

export function PublicationRow({ e, platform, hideLabel }: { e: EpisodeDetail; platform: Platform; hideLabel?: boolean }) {
  const p = e.publications.find((x) => x.platform === platform)!
  const [url, setUrl] = useState(p.url ?? '')
  const qc = useQueryClient()
  const set = useMutation({
    mutationFn: (status: 'published' | 'skipped' | 'pending') => api.setPublication(e.id, platform, { status, url: status === 'published' ? url : '' }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['episode', e.id] })
      qc.invalidateQueries({ queryKey: ['publish-queue'] })
    },
  })
  return (
    <div className="flex flex-col gap-2 py-3 sm:flex-row sm:items-center">
      {!hideLabel && <div className="w-28 text-sm font-medium">{platformLabel[platform]}</div>}
      {p.status === 'pending' ? (
        <>
          <Input
            value={url}
            onChange={(ev) => setUrl(ev.target.value)}
            placeholder="Link postingan (opsional)"
            className="h-9 flex-1 text-sm"
            inputMode="url"
          />
          <div className="flex gap-2">
            <Button variant="primary" className="h-9" disabled={set.isPending} onClick={() => set.mutate('published')}>
              Sudah upload
            </Button>
            <Button variant="ghost" className="h-9" disabled={set.isPending} onClick={() => set.mutate('skipped')}>
              Lewati
            </Button>
          </div>
        </>
      ) : (
        <>
          <span className="flex-1 truncate text-sm text-muted">
            {p.status === 'published' ? (
              p.url ? (
                <a href={p.url} target="_blank" rel="noreferrer" className="text-done underline-offset-2 hover:underline">
                  Tayang · {p.url}
                </a>
              ) : (
                <span className="text-done">Tayang {ago(p.published_at)}</span>
              )
            ) : (
              'Dilewati'
            )}
          </span>
          <Button variant="ghost" className="h-9" disabled={set.isPending} onClick={() => set.mutate('pending')}>
            Batalkan
          </Button>
        </>
      )}
      <ErrorText error={set.error} />
    </div>
  )
}

// ---------- tabs ----------

const handoffOrder = [
  'CODEX_PROMPT.md',
  'script_locked.txt',
  'script_tts.txt',
  'shot_directions.md',
  'narration_direction.md',
  'acceptance_criteria.md',
  'audio_subtitles.md',
  'voice_config.json',
]

function HandoffTab({ e }: { e: EpisodeDetail }) {
  const files = e.files.filter((f) => f.area === 'handoff')
  const sorted = [...files].sort((a, b) => {
    const ia = handoffOrder.indexOf(a.path.slice(8)),
      ib = handoffOrder.indexOf(b.path.slice(8))
    return (ia < 0 ? 99 : ia) - (ib < 0 ? 99 : ib) || a.path.localeCompare(b.path)
  })
  const images = sorted.filter((f) => f.kind === 'image')
  const docs = sorted.filter((f) => f.kind !== 'image')
  return (
    <div className="flex flex-col gap-5">
      {e.missing_handoff.length > 0 && (
        <p className="text-sm text-muted">
          Wajib, belum ada:{' '}
          {e.missing_handoff.map((m) => (
            <span key={m} className="mr-1.5 rounded-md bg-attention/10 px-1.5 py-0.5 font-mono text-xs text-attention">
              {m}
            </span>
          ))}
        </p>
      )}
      {docs.length === 0 && images.length === 0 && <p className="text-sm text-subtle">ChatGPT belum menyimpan file handoff.</p>}
      <div className="grid gap-2 sm:grid-cols-2">
        {docs.map((f) => (
          <FileTile key={f.path} id={e.id} f={f} />
        ))}
      </div>
      {images.length > 0 && (
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
          {images.map((f) => (
            <a key={f.path} href={fileURL(e.id, f.path)} target="_blank" rel="noreferrer" className="group flex flex-col gap-1.5">
              <img src={fileURL(e.id, f.path)} alt={f.path} loading="lazy" className="aspect-video w-full rounded-xl bg-surface-2 object-cover" />
              <Mono className="group-hover:text-fg">{f.path.slice(8)}</Mono>
            </a>
          ))}
        </div>
      )}
      <UploadButton id={e.id} area="handoff" label="Tambah file handoff" />
    </div>
  )
}

function FileTile({ id, f }: { id: number; f: EpFile }) {
  const [open, setOpen] = useState(false)
  const name = f.path.split('/').pop()!
  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        className="flex items-center gap-3 rounded-xl border border-line px-3 py-2.5 text-left hover:border-line-strong hover:bg-surface-2"
      >
        <FileText size={16} className="shrink-0 text-subtle" aria-hidden="true" />
        <span className="min-w-0 flex-1 truncate font-mono text-[13px]">{name}</span>
        <Mono>{bytes(f.size)}</Mono>
      </button>
      <TextPreview id={id} path={f.path} open={open} onClose={() => setOpen(false)} />
    </>
  )
}

export function TextPreview({ id, path, open, onClose }: { id: number; path: string; open: boolean; onClose: () => void }) {
  const q = useQuery({
    queryKey: ['file-text', id, path],
    queryFn: async () => {
      const r = await fetch(fileURL(id, path), { credentials: 'same-origin' })
      if (!r.ok) throw new Error(`HTTP ${r.status}`)
      return r.text()
    },
    enabled: open,
  })
  return (
    <Dialog open={open} onClose={onClose} title={path.split('/').pop()!} wide>
      <div className="flex gap-2">
        {q.data && <CopyButton text={q.data} />}
        <a href={fileURL(id, path, true)} className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-line-strong px-2.5 text-[13px] hover:bg-surface-2">
          <Download size={14} aria-hidden="true" /> Unduh
        </a>
        <Button variant="ghost" className="ml-auto h-8" onClick={onClose}>
          Tutup
        </Button>
      </div>
      <pre className="max-h-[60vh] overflow-auto rounded-xl bg-bg p-4 font-mono text-[12.5px] leading-relaxed whitespace-pre-wrap text-fg-soft">
        {q.isLoading ? 'Memuat…' : q.error ? String(q.error) : q.data}
      </pre>
    </Dialog>
  )
}

function UploadButton({ id, area, label, accept }: { id: number; area: 'handoff' | 'publish'; label: string; accept?: string }) {
  const input = useRef<HTMLInputElement>(null)
  const qc = useQueryClient()
  const up = useMutation({
    mutationFn: (f: File) => api.uploadFile(id, area, f),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['episode', id] }),
  })
  return (
    <div className="flex flex-col gap-1">
      <input
        ref={input}
        type="file"
        hidden
        accept={accept}
        onChange={(ev) => {
          const f = ev.target.files?.[0]
          if (f) up.mutate(f)
          ev.target.value = ''
        }}
      />
      <Button variant="ghost" className="self-start" disabled={up.isPending} onClick={() => input.current?.click()}>
        <Upload size={15} aria-hidden="true" /> {up.isPending ? 'Mengunggah…' : label}
      </Button>
      <ErrorText error={up.error} />
    </div>
  )
}

function PublishTab({ e }: { e: EpisodeDetail }) {
  const thumb = e.thumbnail
  return (
    <div className="flex flex-col gap-6 lg:flex-row">
      <div className="flex w-full flex-col gap-2 lg:w-[220px]">
        <div className="text-sm font-medium">Thumbnail</div>
        {thumb ? (
          <a href={fileURL(e.id, thumb)} target="_blank" rel="noreferrer">
            <img src={fileURL(e.id, thumb)} alt="Thumbnail" className="aspect-[9/16] w-full rounded-xl object-cover" />
          </a>
        ) : (
          <div className="flex aspect-[9/16] w-full items-center justify-center rounded-xl border border-dashed border-line-strong text-subtle">
            <ImageIcon size={22} aria-hidden="true" />
          </div>
        )}
        <UploadButton id={e.id} area="publish" label="Ganti thumbnail" accept="image/png,image/jpeg,image/webp" />
      </div>
      <div className="flex flex-1 flex-col gap-5">
        {(['youtube', 'tiktok', 'facebook'] as Platform[]).map((p) => (
          <PublishForm key={p} e={e} platform={p} />
        ))}
      </div>
    </div>
  )
}

function PublishForm({ e, platform }: { e: EpisodeDetail; platform: Platform }) {
  const pkg = e.publish.find((p) => p.platform === platform)
  const [title, setTitle] = useState(pkg?.title ?? '')
  const [description, setDescription] = useState(pkg?.description ?? '')
  const [hashtags, setHashtags] = useState(pkg?.hashtags ?? '')
  const dirty = title !== (pkg?.title ?? '') || description !== (pkg?.description ?? '') || hashtags !== (pkg?.hashtags ?? '')
  const qc = useQueryClient()
  const save = useMutation({
    mutationFn: () => api.savePublish(e.id, platform, { title, description, hashtags }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['episode', e.id] }),
  })
  const id = `pub-${platform}`
  return (
    <form
      className="flex flex-col gap-3 rounded-[14px] border border-line p-4"
      onSubmit={(ev) => {
        ev.preventDefault()
        save.mutate()
      }}
    >
      <div className="flex items-center justify-between">
        <h3 className="text-sm font-semibold">{platformLabel[platform]}</h3>
        {pkg ? <Mono>diubah {ago(pkg.updated_at)}</Mono> : <Mono>belum ada</Mono>}
      </div>
      <Field label="Judul" htmlFor={`${id}-t`}>
        <Input id={`${id}-t`} value={title} onChange={(ev) => setTitle(ev.target.value)} className="h-10 text-sm" />
      </Field>
      <Field label="Deskripsi / caption" htmlFor={`${id}-d`}>
        <Textarea id={`${id}-d`} value={description} rows={4} onChange={(ev) => setDescription(ev.target.value)} />
      </Field>
      <Field label="Hashtag" htmlFor={`${id}-h`}>
        <Input id={`${id}-h`} value={hashtags} onChange={(ev) => setHashtags(ev.target.value)} className="h-10 font-mono text-sm" />
      </Field>
      <ErrorText error={save.error} />
      {dirty && (
        <Button type="submit" variant="secondary" className="self-end" disabled={save.isPending}>
          Simpan
        </Button>
      )}
    </form>
  )
}

function FilesTab({ e }: { e: EpisodeDetail }) {
  const groups: [string, EpFile[]][] = (['handoff', 'review', 'final', 'publish', 'other'] as const)
    .map((a) => [a, e.files.filter((f) => f.area === a)] as [string, EpFile[]])
    .filter(([, fs]) => fs.length > 0)
  if (!groups.length) return <p className="text-sm text-subtle">Folder episode masih kosong.</p>
  return (
    <div className="flex flex-col gap-5">
      <Mono>{e.dir}</Mono>
      {groups.map(([area, fs]) => (
        <div key={area} className="flex flex-col">
          <div className="mb-1 text-xs font-medium tracking-wide text-subtle uppercase">{area}</div>
          {fs.map((f) => (
            <div key={f.path} className="flex items-center gap-3 border-b border-line py-2 text-sm last:border-0">
              <span className="min-w-0 flex-1 truncate font-mono text-[13px]">{f.path}</span>
              <Mono className="hidden sm:inline">{ago(f.mtime)}</Mono>
              <Mono className="w-16 text-right">{bytes(f.size)}</Mono>
              <a href={fileURL(e.id, f.path, true)} aria-label={`Unduh ${f.path}`} className="text-subtle hover:text-fg">
                <Download size={15} aria-hidden="true" />
              </a>
            </div>
          ))}
        </div>
      ))}
    </div>
  )
}

function JobsTab({ e }: { e: EpisodeDetail }) {
  const [open, setOpen] = useState<number | null>(e.jobs?.[0]?.id ?? null)
  if (!e.jobs?.length) return <p className="text-sm text-subtle">Belum ada job produksi untuk episode ini.</p>
  return (
    <div className="flex flex-col gap-3">
      {e.jobs.map((j) => (
        <div key={j.id} className="rounded-[14px] border border-line">
          <button type="button" onClick={() => setOpen(open === j.id ? null : j.id)} className="w-full p-3 text-left" aria-expanded={open === j.id}>
            <JobSummaryLine job={j} />
          </button>
          {open === j.id && (
            <div className="flex flex-col gap-3 border-t border-line p-3">
              <JobHeader job={j} />
              <JobLog job={j} className="h-[320px]" />
            </div>
          )}
        </div>
      ))}
    </div>
  )
}

function JobSummaryLine({ job }: { job: NonNullable<EpisodeDetail['jobs']>[number] }): ReactNode {
  return (
    <div className="flex items-center gap-3 text-sm">
      <Mono>#{job.id}</Mono>
      <span className="font-medium">{job.kind === 'produce' ? 'Produksi' : job.kind === 'revise' ? 'Revisi' : 'Render final'}</span>
      {job.revision && <Mono>{job.revision}</Mono>}
      <span className="text-xs text-muted">{agentLabel[job.agent]}</span>
      <span className="ml-auto text-xs text-muted">{ago(job.created_at)}</span>
      <span
        className={cn(
          'text-xs',
          job.status === 'succeeded' ? 'text-done' : job.status === 'failed' ? 'text-danger' : job.status === 'needs_attention' ? 'text-attention' : 'text-muted',
        )}
      >
        {job.status}
      </span>
    </div>
  )
}

function ActivityTab({ e }: { e: EpisodeDetail }) {
  if (!e.activity?.length) return <p className="text-sm text-subtle">Belum ada aktivitas.</p>
  return (
    <ol className="flex flex-col">
      {e.activity.map((a) => (
        <li key={a.id} className="flex gap-3 border-b border-line py-2 text-sm last:border-0">
          <Mono className="w-24 shrink-0">{ago(a.ts)}</Mono>
          <span className={cn('w-20 shrink-0 font-medium', a.actor === 'chatgpt' ? 'text-chatgpt' : a.actor === 'codex' || a.actor === 'claude' ? 'text-running' : 'text-fg-soft')}>
            {actorName(a.actor)}
          </span>
          <span className="min-w-0 flex-1 text-muted">{activityText(a)}</span>
        </li>
      ))}
    </ol>
  )
}
