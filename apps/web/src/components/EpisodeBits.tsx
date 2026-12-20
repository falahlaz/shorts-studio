import { Link } from 'react-router'
import { fileURL, posterURL, type Check, type Episode, type Platform, type Publication } from '@/lib/api'
import { cn } from '@/lib/cn'
import { platformShort, stageBackdrop, stageLabel, stageTone } from '@/lib/format'

export const episodePath = (e: Pick<Episode, 'channel' | 'code'>, sub = '') => `/e/${e.channel}/${e.code}${sub}`

export function PlatformChips({ pubs, className }: { pubs: Publication[]; className?: string }) {
  if (!pubs.length) return null
  return (
    <div className={cn('flex gap-1', className)}>
      {pubs.map((p) => (
        <span
          key={p.platform}
          title={`${p.platform}: ${p.status}`}
          className={cn(
            'rounded-md px-1.5 py-0.5 font-mono text-[10px]',
            p.status === 'published' ? 'bg-done/12 text-done' : p.status === 'skipped' ? 'bg-surface-2 text-subtle line-through' : 'bg-surface-2 text-subtle',
          )}
        >
          {platformShort[p.platform as Platform]}
        </span>
      ))}
    </div>
  )
}

/** 9:16 poster: thumbnail if present, otherwise a stage-tinted panel. */
export function Poster({ e, src, className, children }: { e: Episode; src?: string; className?: string; children?: React.ReactNode }) {
  const img = src ?? (e.thumbnail ? fileURL(e.id, e.thumbnail) : e.poster_video ? posterURL(e.id, e.poster_video) : undefined)
  return (
    <div
      className={cn('relative aspect-[9/16] overflow-hidden rounded-xl', e.stage === 'handoff' && !img && 'border border-dashed border-line-strong', className)}
      style={{ background: stageBackdrop[e.stage] }}
    >
      {img && <img src={img} alt="" loading="lazy" className="absolute inset-0 size-full object-cover" />}
      {children}
    </div>
  )
}

export function EpisodeCard({ e }: { e: Episode }) {
  return (
    <Link
      to={episodePath(e)}
      className="group flex flex-col gap-2.5 rounded-[14px] p-1.5 transition-colors hover:bg-surface"
      aria-label={`${e.code} ${e.title}, ${stageLabel[e.stage]}`}
    >
      <Poster e={e}>
        <span className={cn('absolute top-2 left-2 rounded-md bg-bg/75 px-1.5 py-0.5 text-[11px] font-medium', stageTone[e.stage])}>
          {stageLabel[e.stage]}
        </span>
        {e.needs_attention && (
          <span className="absolute top-2.5 right-2.5 size-2 rounded-full bg-attention ring-4 ring-bg/50" title={e.attention_reason} />
        )}
        {e.legacy && <span className="absolute right-2 bottom-2 rounded-md bg-bg/75 px-1.5 py-0.5 text-[10px] text-subtle">lama</span>}
      </Poster>
      <div className="flex flex-col gap-1 px-0.5">
        <div className="line-clamp-2 text-[14px] leading-snug font-medium text-fg-soft group-hover:text-fg">{e.title}</div>
        <div className="flex items-center justify-between gap-2">
          <span className="font-mono text-[11px] text-subtle">{e.code}</span>
          <PlatformChips pubs={e.publications} />
        </div>
      </div>
    </Link>
  )
}

export function CheckRow({ label, value }: { label: string; value: Check }) {
  const tone = value === 'pass' ? 'text-done' : value === 'fail' ? 'text-danger' : 'text-subtle'
  const mark = value === 'pass' ? '✓' : value === 'fail' ? '✕' : '?'
  return (
    <span className="flex items-center gap-1.5 text-[13px] text-muted">
      <span className={tone} aria-hidden="true">
        {mark}
      </span>
      {label}
      <span className="sr-only">: {value}</span>
    </span>
  )
}
