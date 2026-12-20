import { useQuery } from '@tanstack/react-query'
import { ChevronDown, CloudUpload, Download, ImageIcon } from 'lucide-react'
import { useState } from 'react'
import { PlatformChips } from '@/components/EpisodeBits'
import { Card, CopyButton, Mono, Skeleton } from '@/components/ui'
import { PublicationRow } from '@/routes/EpisodePage'
import { api, fileURL, posterURL, type Episode, type Platform } from '@/lib/api'
import { useMe } from '@/lib/auth'
import { cn } from '@/lib/cn'
import { platformLabel } from '@/lib/format'
import { useLiveSync } from '@/lib/live'

/** Episodes ready to post. Mobile-first: the publisher uses this from a phone. */
export function UploadQueue() {
  const { data: me } = useMe()
  useLiveSync()
  const q = useQuery({ queryKey: ['publish-queue'], queryFn: api.publishQueue })
  const mine: Platform[] = me?.role === 'publisher' ? ['tiktok', 'facebook'] : ['youtube']
  const todo = (q.data ?? []).filter((e) => e.stage === 'distribution')
  const done = (q.data ?? []).filter((e) => e.stage === 'published').slice(0, 10)

  return (
    <div className="mx-auto flex max-w-[720px] flex-col gap-5 px-4 py-6 md:px-8">
      <div>
        <h1 className="text-[26px] font-semibold tracking-[-0.02em]">Siap upload</h1>
        <p className="mt-1 text-sm text-muted">Tugas {me?.name}: {mine.map((p) => platformLabel[p]).join(' & ')}</p>
      </div>
      {q.isLoading && <Skeleton className="h-64" />}
      {!q.isLoading && todo.length === 0 && (
        <Card className="flex flex-col items-center gap-3 px-6 py-12 text-center">
          <div className="flex size-12 items-center justify-center rounded-2xl bg-surface-2 text-muted">
            <CloudUpload size={22} strokeWidth={1.7} aria-hidden="true" />
          </div>
          <h2 className="text-base font-semibold">{done.length ? 'Semua beres' : 'Belum ada video final'}</h2>
          <p className="max-w-[340px] text-sm leading-relaxed text-muted">
            {done.length
              ? 'Tidak ada video yang menunggu upload. Video baru muncul di sini begitu di-approve.'
              : 'Video yang sudah di-approve muncul di sini, lengkap dengan tombol download dan caption.'}
          </p>
        </Card>
      )}
      {todo.map((e) => (
        <UploadCard key={e.id} e={e} mine={mine} defaultOpen />
      ))}
      {done.length > 0 && (
        <section className="mt-4 flex flex-col gap-3">
          <h2 className="text-sm font-medium text-subtle">Sudah tayang</h2>
          {done.map((e) => (
            <UploadCard key={e.id} e={e} mine={mine} />
          ))}
        </section>
      )}
    </div>
  )
}

function UploadCard({ e, mine, defaultOpen }: { e: Episode; mine: Platform[]; defaultOpen?: boolean }) {
  const [open, setOpen] = useState(!!defaultOpen)
  const d = useQuery({ queryKey: ['episode', e.id], queryFn: () => api.episode(e.id), enabled: open })
  const final = d.data?.media.find((m) => m.revision === 'final')
  const pending = e.publications.filter((p) => mine.includes(p.platform) && p.status === 'pending')
  return (
    <Card className="overflow-hidden">
      <button type="button" onClick={() => setOpen(!open)} aria-expanded={open} className="flex w-full items-center gap-3 p-4 text-left">
        <div className="min-w-0 flex-1">
          <Mono>{e.code}</Mono>
          <div className="truncate font-semibold">{e.title}</div>
        </div>
        {pending.length > 0 ? (
          <span className="rounded-full bg-done/12 px-2.5 py-1 text-xs font-medium text-done">{pending.length} perlu upload</span>
        ) : (
          <PlatformChips pubs={e.publications} />
        )}
        <ChevronDown size={18} className={cn('text-subtle transition-transform', open && 'rotate-180')} aria-hidden="true" />
      </button>
      {open && (
        <div className="flex flex-col gap-5 border-t border-line p-4">
          {!d.data ? (
            <Skeleton className="h-48" />
          ) : (
            <>
              <div className="flex gap-4">
                {final?.video ? (
                  <video
                    controls
                    playsInline
                    preload="metadata"
                    poster={posterURL(e.id, final.video)}
                    src={fileURL(e.id, final.video)}
                    className="aspect-[9/16] w-[130px] shrink-0 rounded-xl bg-black sm:w-[170px]"
                  />
                ) : (
                  <div className="flex aspect-[9/16] w-[130px] items-center justify-center rounded-xl bg-surface-2 text-xs text-subtle">Tidak ada video</div>
                )}
                <div className="flex min-w-0 flex-1 flex-col gap-2">
                  {final?.video && (
                    <a
                      href={fileURL(e.id, final.video, true)}
                      className="inline-flex h-11 items-center justify-center gap-2 rounded-[10px] bg-fg px-4 text-sm font-semibold text-bg"
                    >
                      <Download size={16} aria-hidden="true" /> Download video
                    </a>
                  )}
                  {d.data.thumbnail && (
                    <a
                      href={fileURL(e.id, d.data.thumbnail, true)}
                      className="inline-flex h-11 items-center justify-center gap-2 rounded-[10px] border border-line-strong px-4 text-sm"
                    >
                      <ImageIcon size={16} aria-hidden="true" /> Thumbnail
                    </a>
                  )}
                </div>
              </div>
              {mine.map((p) => {
                const pkg = d.data.publish.find((x) => x.platform === p)
                const caption = pkg ? [pkg.title, pkg.description, pkg.hashtags].filter(Boolean).join('\n\n') : ''
                return (
                  <div key={p} className="flex flex-col gap-2 rounded-[14px] border border-line p-3.5">
                    <div className="flex items-center justify-between">
                      <h3 className="text-sm font-semibold">{platformLabel[p]}</h3>
                      {caption && <CopyButton text={caption} label="Salin caption" />}
                    </div>
                    {pkg ? (
                      <div className="text-sm leading-relaxed whitespace-pre-wrap text-fg-soft">
                        {pkg.title && <div className="font-medium text-fg">{pkg.title}</div>}
                        {pkg.description}
                        {pkg.hashtags && <div className="mt-1 font-mono text-xs text-muted">{pkg.hashtags}</div>}
                      </div>
                    ) : (
                      <p className="text-sm text-subtle">Caption belum ada.</p>
                    )}
                    <PublicationRow e={d.data} platform={p} hideLabel />
                  </div>
                )
              })}
            </>
          )}
        </div>
      )}
    </Card>
  )
}
