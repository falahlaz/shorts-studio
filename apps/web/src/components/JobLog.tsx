import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState } from 'react'
import { Button, ErrorText, Mono, StatusDot, Textarea, TonePill } from '@/components/ui'
import { api, type Agent, type Job, type JobEvent } from '@/lib/api'
import { cn } from '@/lib/cn'
import { agentLabel, clock, duration, jobKindLabel, jobStatusLabel } from '@/lib/format'
import { useLiveEvents } from '@/lib/live'

export function jobTone(s: Job['status']) {
  return (
    { queued: 'muted', running: 'running', needs_attention: 'attention', succeeded: 'done', failed: 'danger', cancelled: 'muted' } as const
  )[s]
}

/** Live log of one agent run: loads history, then appends SSE events. */
export function JobLog({ job, className }: { job: Job; className?: string }) {
  const [events, setEvents] = useState<JobEvent[]>([])
  const last = useRef(0)
  const box = useRef<HTMLDivElement>(null)
  const stick = useRef(true)

  const load = useQuery({
    queryKey: ['job-events', job.id],
    queryFn: () => api.jobEvents(job.id, 0),
    staleTime: Infinity,
  })
  useEffect(() => {
    if (load.data) {
      setEvents(load.data)
      last.current = load.data.at(-1)?.seq ?? 0
    }
  }, [load.data])

  const onLive = useCallback(
    (e: { type: string; data: Record<string, unknown> }) => {
      if (e.type !== 'job.event' || e.data.job_id !== job.id) return
      const ev = { seq: e.data.seq as number, ts: new Date().toISOString(), type: e.data.type, payload: e.data.payload } as JobEvent
      if (ev.seq <= last.current) return
      last.current = ev.seq
      setEvents((xs) => [...xs, ev].slice(-3000))
    },
    [job.id],
  )
  useLiveEvents(onLive)

  useEffect(() => {
    const el = box.current
    if (el && stick.current) el.scrollTop = el.scrollHeight
  }, [events])

  return (
    <div
      ref={box}
      onScroll={(e) => {
        const el = e.currentTarget
        stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40
      }}
      className={cn('overflow-auto rounded-xl border border-line bg-[#07080a] p-3 font-mono text-[12px] leading-relaxed', className)}
      aria-live="polite"
    >
      {events.length === 0 && <div className="text-subtle">{job.status === 'queued' ? 'Menunggu worker…' : 'Belum ada log.'}</div>}
      {events.map((ev) => (
        <LogLine key={ev.seq} ev={ev} />
      ))}
    </div>
  )
}

function LogLine({ ev }: { ev: JobEvent }) {
  const kind = ev.payload.kind ?? ''
  const text = ev.payload.text ?? ''
  if (!text && ev.type !== 'status') return null
  const tone =
    kind === 'error'
      ? 'text-danger'
      : kind === 'message'
        ? 'text-fg'
        : kind === 'command'
          ? 'text-muted'
          : kind === 'thinking'
            ? 'text-subtle italic'
            : ev.type === 'status'
              ? 'text-running'
              : 'text-muted'
  return (
    <div className={cn('flex gap-3 border-b border-white/[0.03] py-1', tone)}>
      <span className="w-12 shrink-0 text-subtle">{clock(ev.ts)}</span>
      <span className="min-w-0 flex-1 break-words whitespace-pre-wrap">{text || kind}</span>
    </div>
  )
}

export function JobHeader({ job }: { job: Job }) {
  const qc = useQueryClient()
  const cancel = useMutation({ mutationFn: () => api.cancelJob(job.id), onSuccess: () => qc.invalidateQueries({ queryKey: ['jobs'] }) })
  const retry = useMutation({ mutationFn: (agent: Agent) => api.retryJob(job.id, agent), onSuccess: () => qc.invalidateQueries({ queryKey: ['jobs'] }) })
  const name = agentLabel[job.agent]
  const other: Agent = job.agent === 'claude' ? 'codex' : 'claude'
  const [answer, setAnswer] = useState('')
  const cont = useMutation({
    mutationFn: () => api.continueJob(job.id, answer),
    onSuccess: () => {
      setAnswer('')
      qc.invalidateQueries({ queryKey: ['jobs'] })
      qc.invalidateQueries({ queryKey: ['episode'] })
    },
  })
  const live = job.status === 'running' || job.status === 'queued'
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <TonePill tone={jobTone(job.status)}>
          {job.status === 'running' && <StatusDot tone="running" pulse />}
          {jobStatusLabel[job.status]}
        </TonePill>
        <span className="text-[15px] font-semibold">
          {job.code} · {jobKindLabel[job.kind]}
          {job.revision ? ` → ${job.revision}` : ''}
        </span>
        <Mono className="ml-auto">
          {name} · #{job.id} · {job.started_at ? duration(job.started_at, job.finished_at) : 'belum mulai'}
        </Mono>
      </div>
      {job.attention_reason && (
        <p className={cn('rounded-xl px-3 py-2 text-sm', job.status === 'failed' ? 'bg-danger/10 text-danger' : 'bg-attention/10 text-attention')}>
          {job.attention_reason}
        </p>
      )}
      {job.status === 'needs_attention' && (
        <div className="flex flex-col gap-2 rounded-xl border border-line p-3">
          <label htmlFor={`answer-${job.id}`} className="text-sm font-medium">
            Jawab {name}
          </label>
          <p className="text-[13px] text-muted">
            Tulis persetujuan atau keputusan lo. Jawaban disimpan di handoff/APPROVALS.md, lalu {name} lanjut dari sesi yang sama tanpa mengulang dari awal.
          </p>
          <Textarea
            id={`answer-${job.id}`}
            rows={3}
            value={answer}
            onChange={(e) => setAnswer(e.target.value)}
            placeholder="Contoh: Disetujui 1 take narasi Pratama, maks 400 kredit ElevenLabs. Langganan Creator aktif, lisensi komersial OK."
          />
          <div>
            <Button disabled={!answer.trim() || cont.isPending} onClick={() => cont.mutate()}>
              {cont.isPending ? 'Mengirim…' : 'Setujui & lanjutkan'}
            </Button>
          </div>
        </div>
      )}
      <div className="flex flex-wrap gap-2">
        {live && (
          <Button variant="secondary" disabled={job.cancel_requested || cancel.isPending} onClick={() => cancel.mutate()}>
            {job.cancel_requested ? 'Menghentikan…' : 'Hentikan'}
          </Button>
        )}
        {(job.status === 'failed' || job.status === 'needs_attention') && (
          <>
            <Button variant="secondary" disabled={retry.isPending} onClick={() => retry.mutate(job.agent)}>
              {job.status === 'needs_attention' ? 'Ulangi dari awal' : 'Ulangi'}
            </Button>
            <Button variant="ghost" disabled={retry.isPending} onClick={() => retry.mutate(other)}>
              Ulangi pakai {agentLabel[other]}
            </Button>
          </>
        )}
      </div>
      <ErrorText error={cancel.error ?? retry.error ?? cont.error} />
    </div>
  )
}
