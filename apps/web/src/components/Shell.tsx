import { Home, LogOut, Upload } from 'lucide-react'
import { NavLink, Outlet, useNavigate } from 'react-router'
import { useLogout, useMe } from '@/lib/auth'
import { cn } from '@/lib/cn'

const nav = [
  { to: '/', label: 'Beranda', icon: Home, end: true },
  { to: '/upload', label: 'Siap upload', icon: Upload, end: false },
]

/** Owner layout: icon rail on desktop, bottom bar on phones. */
export function Shell() {
  const { data: me } = useMe()
  const logout = useLogout()
  const navigate = useNavigate()

  const signOut = () => logout.mutate(undefined, { onSuccess: () => navigate('/login', { replace: true }) })

  return (
    <div className="flex min-h-dvh flex-col md:flex-row">
      <nav
        aria-label="Menu utama"
        className="order-last flex shrink-0 items-center justify-around border-t border-line bg-bg px-2 py-2 md:order-first md:w-[72px] md:flex-col md:justify-start md:gap-1.5 md:border-t-0 md:border-r md:py-5"
      >
        <div className="mb-5 hidden size-9 items-center justify-center rounded-[10px] bg-fg text-[15px] font-bold text-bg md:flex">S</div>
        {nav.map(({ to, label, icon: Icon, end }) => (
          <NavLink
            key={to}
            to={to}
            end={end}
            aria-label={label}
            title={label}
            className={({ isActive }) =>
              cn(
                'flex size-11 items-center justify-center rounded-xl transition-colors',
                isActive ? 'bg-raised text-fg' : 'text-subtle hover:bg-surface-2 hover:text-fg',
              )
            }
          >
            <Icon size={20} strokeWidth={1.7} aria-hidden="true" />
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
