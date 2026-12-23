import { useQuery } from '@tanstack/react-query'
import { useSearchParams } from 'react-router'
import { JobHeader, JobLog } from '@/components/JobLog'
import { Card, Mono, Skeleton, StatusDot } from '@/components/ui'
import { api, type Job } from '@/lib/api'
import { cn } from '@/lib/cn'
import { ago, agentLabel, jobKindLabel, jobStatusLabel } from '@/lib/format'

export function Jobs() {
  const q = useQuery({ queryKey: ['jobs'], queryFn: () => api.jobs(), refetchInterval: 30_000 })
  const [params, setParams] = useSearchParams()
  const jobs = q.data ?? []
  const sel = jobs.find((j) => String(j.id) === params.get('job')) ?? jobs.find((j) => j.status === 'running') ?? jobs[0]
  return (
    <div className="mx-auto flex max-w-[1280px] flex-col gap-5 px-5 py-6 md:px-8">
      <div>
        <h1 className="text-[26px] font-semibold tracking-[-0.02em]">Antrean produksi</h1>
        <p className="mt-1 text-sm text-muted">Satu job jalan pada satu waktu. Worker di server mengambil job berikutnya otomatis.</p>
      </div>
      {q.isLoading ? (
        <Skeleton className="h-96" />
      ) : jobs.length === 0 ? (
        <p className="text-sm text-subtle">Belum ada job. Mulai produksi dari halaman episode.</p>
      ) : (
        <div className="flex flex-col gap-4 lg:flex-row">
          <ul className="flex flex-col gap-1.5 lg:w-[360px] lg:shrink-0">
            {jobs.map((j) => (
              <li key={j.id}>
                <button
                  type="button"
                  onClick={() => setParams({ job: String(j.id) })}
                  aria-current={sel?.id === j.id}
                  className={cn(
                    'flex w-full flex-col gap-1 rounded-xl border px-3.5 py-2.5 text-left',
                    sel?.id === j.id ? 'border-line-strong bg-surface' : 'border-transparent hover:bg-surface',
                  )}
                >
                  <div className="flex items-center gap-2 text-sm">
                    <StatusDot tone={dotTone(j.status)} pulse={j.status === 'running'} />
                    <span className="font-medium">{j.code}</span>
                    <span className="text-muted">{jobKindLabel[j.kind]}</span>
                    <Mono className="ml-auto">{ago(j.created_at)}</Mono>
                  </div>
                  <div className="truncate pl-4 text-xs text-subtle">
                    {jobStatusLabel[j.status]} · {agentLabel[j.agent]}
                    {j.revision ? ` · ${j.revision}` : ''} · {j.title}
                  </div>
                </button>
              </li>
            ))}
          </ul>
          {sel && (
            <Card className="flex min-w-0 flex-1 flex-col gap-4 p-4">
              <JobHeader job={sel} />
              <JobLog key={sel.id} job={sel} className="h-[60vh]" />
            </Card>
          )}
        </div>
      )}
    </div>
  )
}

function dotTone(s: Job['status']) {
  return s === 'running' ? 'running' : s === 'succeeded' ? 'done' : s === 'failed' || s === 'needs_attention' ? 'attention' : 'muted'
}
