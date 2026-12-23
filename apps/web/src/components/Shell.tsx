import { useQuery } from '@tanstack/react-query'
import { Activity, Home, ListOrdered, LogOut, Settings, Upload } from 'lucide-react'
import { NavLink, Outlet, useNavigate } from 'react-router'
import { api } from '@/lib/api'
import { useLogout, useMe } from '@/lib/auth'
import { cn } from '@/lib/cn'
import { useLiveSync } from '@/lib/live'

/** Owner layout: icon rail on desktop, bottom bar on phones. */
export function Shell() {
  const { data: me } = useMe()
  const logout = useLogout()
  const navigate = useNavigate()
  useLiveSync()
  const jobs = useQuery({ queryKey: ['jobs'], queryFn: () => api.jobs() })
  const running = jobs.data?.some((j) => j.status === 'running' || j.status === 'queued')
  const queue = useQuery({ queryKey: ['publish-queue'], queryFn: api.publishQueue })
  const toUpload = queue.data?.some((e) => e.stage === 'distribution')

  const nav = [
    { to: '/', label: 'Beranda', icon: Home, end: true },
    { to: '/jobs', label: 'Antrean produksi', icon: ListOrdered, dot: running ? 'bg-running' : undefined },
    { to: '/upload', label: 'Siap upload', icon: Upload, dot: toUpload ? 'bg-done' : undefined },
    { to: '/activity', label: 'Aktivitas', icon: Activity },
    { to: '/settings', label: 'Pengaturan', icon: Settings },
  ]
  const signOut = () => logout.mutate(undefined, { onSuccess: () => navigate('/login', { replace: true }) })

  return (
    <div className="flex min-h-dvh flex-col md:flex-row">
      <nav
        aria-label="Menu utama"
        className="sticky bottom-0 z-20 order-last flex shrink-0 items-center justify-around border-t border-line bg-bg px-2 py-2 md:top-0 md:order-first md:h-dvh md:w-[72px] md:flex-col md:justify-start md:gap-1.5 md:border-t-0 md:border-r md:py-5"
      >
        <div className="mb-5 hidden size-9 items-center justify-center rounded-[10px] bg-fg text-[15px] font-bold text-bg md:flex">S</div>
        {nav.map(({ to, label, icon: Icon, end, dot }) => (
          <NavLink
            key={to}
            to={to}
            end={end}
            aria-label={label}
            title={label}
            className={({ isActive }) =>
              cn(
                'relative flex size-11 items-center justify-center rounded-xl transition-colors',
                isActive ? 'bg-raised text-fg' : 'text-subtle hover:bg-surface-2 hover:text-fg',
              )
            }
          >
            <Icon size={20} strokeWidth={1.7} aria-hidden="true" />
            {dot && <span aria-hidden="true" className={cn('absolute top-[9px] right-[9px] size-[7px] rounded-full', dot)} />}
          </NavLink>
        ))}
        <button
          type="button"
          onClick={signOut}
          aria-label={`Keluar (${me?.name ?? ''})`}
          title="Keluar"
          className="flex size-11 items-center justify-center rounded-xl text-subtle hover:bg-surface-2 hover:text-fg md:mt-auto"
        >
          <LogOut size={19} strokeWidth={1.7} aria-hidden="true" />
        </button>
      </nav>
      <main className="min-w-0 flex-1">
        <Outlet />
      </main>
    </div>
  )
}
