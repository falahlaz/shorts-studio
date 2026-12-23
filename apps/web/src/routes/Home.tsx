import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRight, Play, Plus, Sparkles } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { CheckRow, EpisodeCard, episodePath, Poster } from '@/components/EpisodeBits'
import { Button, Card, Dialog, ErrorText, Field, Input, Mono, Segmented, Skeleton, StatusDot, TonePill } from '@/components/ui'
import { api, posterURL, type Episode, type Stage } from '@/lib/api'
import { useMe } from '@/lib/auth'
import { cn } from '@/lib/cn'
import { agentLabel, ago, jobKindLabel, slugify, stageLabel } from '@/lib/format'

const today = new Intl.DateTimeFormat('id-ID', { weekday: 'long', day: 'numeric', month: 'long' })

type Tab = 'all' | 'handoff' | 'production' | 'review' | 'final' | 'distribution'
const tabStages: Record<Tab, Stage[] | null> = {
  all: null,
  handoff: ['handoff'],
  production: ['production', 'final_render'],
  review: ['review'],
  final: ['final'],
  distribution: ['distribution', 'published'],
}
const tabLabel: Record<Tab, string> = {
  all: 'Semua',
  handoff: 'Handoff',
  production: 'Produksi',
  review: 'Review',
  final: 'Final',
  distribution: 'Distribusi',
}

export function Home() {
  const { data: me } = useMe()
  const eps = useQuery({ queryKey: ['episodes'], queryFn: () => api.episodes() })
  const jobs = useQuery({ queryKey: ['jobs'], queryFn: () => api.jobs() })
  const [tab, setTab] = useState<Tab>('all')
  const [creating, setCreating] = useState(false)

  const list = useMemo(() => eps.data ?? [], [eps.data])
  const attention = list.filter((e) => e.needs_attention)
  const active = jobs.data?.find((j) => j.status === 'running') ?? jobs.data?.find((j) => j.status === 'queued')
  const shown = list.filter((e) => !tabStages[tab] || tabStages[tab]!.includes(e.stage))
  const count = (t: Tab) => list.filter((e) => !tabStages[t] || tabStages[t]!.includes(e.stage)).length

  return (
    <div className="mx-auto flex max-w-[1280px] flex-col gap-6 px-5 py-6 md:px-8">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <div className="text-sm text-subtle first-letter:uppercase">{today.format(new Date())}</div>
          <h1 className="mt-1 text-[26px] font-semibold tracking-[-0.025em] md:text-[30px]">
            {attention.length
              ? `${attention.length} episode butuh keputusan lo`
              : `Halo, ${me?.name ?? ''}. Semua aman.`}
          </h1>
        </div>
        <Button variant="secondary" onClick={() => setCreating(true)}>
          <Plus size={16} aria-hidden="true" /> Episode baru
        </Button>
      </header>

      {(attention.length > 0 || active) && (
        <div className="flex flex-col gap-4 lg:flex-row">
          {attention[0] && <AttentionCard e={attention[0]} />}
          <div className={cn('min-w-0 flex-1 flex-col gap-4', active || attention.length > 1 ? 'flex' : 'hidden')}>
            {active && <RunningCard jobId={active.id} />}
            {attention.slice(1, 4).map((e) => (
              <Link
                key={e.id}
                to={episodePath(e)}
                className="flex items-center gap-3 rounded-[14px] border border-line bg-surface px-4 py-3 hover:border-line-strong"
              >
                <StatusDot tone="attention" />
                <Mono>{e.code}</Mono>
                <span className="min-w-0 flex-1 truncate text-sm">{e.attention_reason}</span>
                <ArrowRight size={16} className="text-subtle" aria-hidden="true" />
              </Link>
            ))}
          </div>
        </div>
      )}

      <section className="flex flex-col gap-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <Segmented
            value={tab}
            onChange={setTab}
            className="max-w-full overflow-x-auto"
            options={(Object.keys(tabLabel) as Tab[]).map((t) => ({
              value: t,
              label: (
                <>
                  {tabLabel[t]} <span className="ml-1 font-mono text-[11px] opacity-60">{count(t)}</span>
                </>
              ),
            }))}
          />
        </div>
        {eps.isLoading ? (
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
            {Array.from({ length: 6 }, (_, i) => (
              <Skeleton key={i} className="aspect-[9/16]" />
            ))}
          </div>
        ) : shown.length ? (
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-5 xl:grid-cols-6">
            {shown.map((e) => (
              <EpisodeCard key={e.id} e={e} />
            ))}
          </div>
        ) : (
          <EmptyState tab={tab} onCreate={() => setCreating(true)} />
        )}
      </section>
      <NewEpisodeDialog open={creating} onClose={() => setCreating(false)} />
    </div>
  )
}

function EmptyState({ tab, onCreate }: { tab: Tab; onCreate: () => void }) {
  if (tab !== 'all') return <p className="py-10 text-center text-sm text-subtle">Tidak ada episode di tahap {tabLabel[tab]}.</p>
  return (
    <Card className="flex flex-col items-start gap-4 p-8 md:flex-row md:items-center md:gap-6">
      <div className="flex size-12 shrink-0 items-center justify-center rounded-2xl bg-chatgpt/12 text-chatgpt">
        <Sparkles size={22} strokeWidth={1.7} aria-hidden="true" />
      </div>
      <div className="flex-1">
        <h2 className="text-lg font-semibold tracking-[-0.01em]">Belum ada episode</h2>
        <p className="mt-1 max-w-[560px] text-[15px] leading-relaxed text-muted">
          Minta ChatGPT bikin episode baru lewat MCP Shorts Studio, atau impor episode lama dari Pengaturan.
        </p>
      </div>
      <Button variant="secondary" onClick={onCreate}>
        Buat manual
      </Button>
    </Card>
  )
}

/** The one decision on top: big poster, checks and the next action. */
function AttentionCard({ e }: { e: Episode }) {
  const d = useQuery({ queryKey: ['episode', e.id], queryFn: () => api.episode(e.id) })
  const latest = d.data?.media.filter((m) => m.revision.startsWith('r')).at(-1)
  const rev = d.data?.revisions?.find((r) => r.label === latest?.revision)
  const navigate = useNavigate()
  const isReview = e.stage === 'review' && latest?.video
  return (
    <Card className="flex min-w-0 gap-5 p-4 lg:max-w-[900px] lg:flex-[1.6]">
      <Poster
        e={e}
        src={latest?.video ? posterURL(e.id, latest.video) : undefined}
        className="w-[120px] shrink-0 sm:w-[150px]"
      >
        {isReview && (
          <button
            type="button"
            onClick={() => navigate(episodePath(e, '/review'))}
            aria-label="Putar preview"
            className="absolute inset-0 flex items-center justify-center"
          >
            <span className="flex size-12 items-center justify-center rounded-full border border-white/25 bg-bg/55">
              <Play size={18} fill="currentColor" aria-hidden="true" />
            </span>
          </button>
        )}
      </Poster>
      <div className="flex min-w-0 flex-1 flex-col gap-3 py-1">
        <div className="flex flex-wrap items-center gap-2">
          <TonePill tone="attention">{stageLabel[e.stage]}</TonePill>
          <Mono>
            {e.code}
            {latest ? ` · ${latest.revision}` : ''}
          </Mono>
        </div>
        <h2 className="text-xl leading-tight font-semibold tracking-[-0.02em] sm:text-2xl">{e.title}</h2>
        <p className="text-sm text-muted">{e.attention_reason}</p>
        {rev && (
          <div className="flex flex-wrap gap-x-4 gap-y-1">
            <CheckRow label="Validasi teknis" value={rev.technical} />
            <CheckRow label="Lisensi" value={rev.licensing} />
            <CheckRow label="Fact-check" value={rev.fact_check} />
          </div>
        )}
        <div className="mt-auto flex flex-wrap gap-2 pt-2">
          {isReview ? (
            <Button variant="primary" onClick={() => navigate(episodePath(e, '/review'))}>
              Buka review
            </Button>
          ) : (
            <Button variant="primary" onClick={() => navigate(episodePath(e))}>
              Buka episode
            </Button>
          )}
        </div>
      </div>
    </Card>
  )
}

function RunningCard({ jobId }: { jobId: number }) {
  const jobs = useQuery({ queryKey: ['jobs'], queryFn: () => api.jobs() })
  const j = jobs.data?.find((x) => x.id === jobId)
  if (!j) return null
  return (
    <Card className="flex flex-col gap-3 p-4">
      <div className="flex items-center gap-2 text-[13px]">
        <StatusDot tone="running" pulse={j.status === 'running'} />
        <span className="font-medium text-running">{j.status === 'running' ? `${agentLabel[j.agent]} sedang kerja` : `Antre untuk ${agentLabel[j.agent]}`}</span>
        <Mono className="ml-auto">{j.started_at ? ago(j.started_at) : ago(j.created_at)}</Mono>
      </div>
      <div className="text-[15px] font-semibold">
        {j.code} · {jobKindLabel[j.kind]}
        {j.revision ? ` → ${j.revision}` : ''}
      </div>
      {j.last_line && (
        <pre className="line-clamp-3 font-mono text-xs leading-relaxed whitespace-pre-wrap text-muted">{j.last_line}</pre>
      )}
      <Link to={`/jobs?job=${j.id}`} className="text-[13px] text-muted hover:text-fg">
        Lihat log lengkap →
      </Link>
    </Card>
  )
}

function NewEpisodeDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const [title, setTitle] = useState('')
  const [slug, setSlug] = useState('')
  const [touched, setTouched] = useState(false)
  const qc = useQueryClient()
  const navigate = useNavigate()
  const create = useMutation({
    mutationFn: () => api.createEpisode({ title, slug: slug || slugify(title) }),
    onSuccess: (e) => {
      qc.invalidateQueries({ queryKey: ['episodes'] })
      onClose()
      navigate(episodePath(e))
    },
  })
  return (
    <Dialog open={open} onClose={onClose} title="Episode baru">
      <form
        className="flex flex-col gap-4"
        onSubmit={(ev) => {
          ev.preventDefault()
          create.mutate()
        }}
      >
        <p className="text-sm text-muted">
          Biasanya ChatGPT yang bikin episode lewat MCP. Pakai ini kalau mau mulai manual; kode EP berikutnya dipilih otomatis.
        </p>
        <Field label="Judul" htmlFor="ne-title">
          <Input
            id="ne-title"
            value={title}
            required
            onChange={(e) => {
              setTitle(e.target.value)
              if (!touched) setSlug(slugify(e.target.value))
            }}
          />
        </Field>
        <Field label="Slug folder" htmlFor="ne-slug">
          <Input
            id="ne-slug"
            value={slug}
            required
            pattern="[a-z0-9][a-z0-9-]*"
            onChange={(e) => {
              setTouched(true)
              setSlug(e.target.value)
            }}
            className="font-mono text-sm"
          />
        </Field>
        <ErrorText error={create.error} />
        <div className="flex justify-end gap-2">
          <Button type="button" variant="ghost" onClick={onClose}>
            Batal
          </Button>
          <Button type="submit" variant="primary" disabled={create.isPending || !title}>
            Buat
          </Button>
        </div>
      </form>
    </Dialog>
  )
}
