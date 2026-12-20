import { useQuery } from '@tanstack/react-query'
import { Inbox } from 'lucide-react'
import { Card, StatusDot } from '@/components/ui'
import { api } from '@/lib/api'
import { useMe } from '@/lib/auth'

const today = new Intl.DateTimeFormat('id-ID', { weekday: 'long', day: 'numeric', month: 'long' })

export function Home() {
  const { data: me } = useMe()
  const health = useQuery({ queryKey: ['health'], queryFn: api.health, refetchInterval: 30_000 })

  return (
    <div className="mx-auto flex max-w-[1280px] flex-col gap-6 px-5 py-6 md:px-8">
      <header className="flex flex-wrap items-center justify-between gap-4">
        <div className="text-sm font-semibold">Randomly Logical</div>
        <div className="flex items-center gap-2 text-[13px] text-muted">
          <StatusDot tone={health.isSuccess ? 'done' : health.isError ? 'attention' : 'muted'} />
          {health.isSuccess ? `Server ${health.data.version}` : health.isError ? 'Server tidak merespons' : 'Cek server…'}
        </div>
      </header>

      <div>
        <div className="text-sm text-subtle first-letter:uppercase">{today.format(new Date())}</div>
        <h1 className="mt-1 text-[30px] font-semibold tracking-[-0.025em]">Halo, {me?.name}</h1>
      </div>

      <Card className="flex flex-col items-start gap-4 p-8 md:flex-row md:items-center md:gap-6">
        <div className="flex size-12 shrink-0 items-center justify-center rounded-2xl bg-surface-2 text-muted">
          <Inbox size={22} strokeWidth={1.7} aria-hidden="true" />
        </div>
        <div className="flex-1">
          <h2 className="text-lg font-semibold tracking-[-0.01em]">Belum ada episode</h2>
          <p className="mt-1 max-w-[560px] text-[15px] leading-relaxed text-muted">
            Episode muncul di sini setelah ChatGPT menyimpan handoff lewat MCP. Episode lama (EP004–EP018) diimpor di fase
            berikutnya.
          </p>
        </div>
      </Card>
    </div>
  )
}
