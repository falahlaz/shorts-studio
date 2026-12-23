import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { Mono, Skeleton } from '@/components/ui'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { activityText, actorName, ago } from '@/lib/format'

export function ActivityPage() {
  const q = useQuery({ queryKey: ['activity'], queryFn: api.activity })
  const eps = useQuery({ queryKey: ['episodes'], queryFn: () => api.episodes() })
  const byId = new Map(eps.data?.map((e) => [e.id, e]))
  return (
    <div className="mx-auto flex max-w-[900px] flex-col gap-5 px-5 py-6 md:px-8">
      <h1 className="text-[26px] font-semibold tracking-[-0.02em]">Aktivitas</h1>
      {q.isLoading ? (
        <Skeleton className="h-96" />
      ) : (
        <ol className="flex flex-col">
          {q.data?.map((a) => {
            const e = a.episode_id ? byId.get(a.episode_id) : undefined
            return (
              <li key={a.id} className="flex flex-wrap gap-x-3 gap-y-0.5 border-b border-line py-2.5 text-sm">
                <Mono className="w-28 shrink-0">{ago(a.ts)}</Mono>
                <span className={cn('w-20 shrink-0 font-medium', a.actor === 'chatgpt' ? 'text-chatgpt' : a.actor === 'codex' || a.actor === 'claude' ? 'text-running' : 'text-fg-soft')}>
                  {actorName(a.actor)}
                </span>
                {e ? (
                  <Link to={`/e/${e.channel}/${e.code}`} className="font-mono text-xs leading-5 text-muted hover:text-fg">
                    {e.code}
                  </Link>
                ) : null}
                <span className="min-w-0 flex-1 text-muted">{activityText(a)}</span>
              </li>
            )
          })}
        </ol>
      )}
    </div>
  )
}
