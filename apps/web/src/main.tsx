import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { LogOut } from 'lucide-react'
import { StrictMode, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { createBrowserRouter, Link, Navigate, Outlet, RouterProvider, useNavigate } from 'react-router'
import { Shell } from '@/components/Shell'
import { homeFor, useLogout, useMe } from '@/lib/auth'
import type { Role } from '@/lib/api'
import { Home } from '@/routes/Home'
import { Login } from '@/routes/Login'
import { UploadQueue } from '@/routes/UploadQueue'
import { ActivityPage } from '@/routes/ActivityPage'
import { EpisodePage } from '@/routes/EpisodePage'
import { Jobs } from '@/routes/Jobs'
import { ReviewPage } from '@/routes/ReviewPage'
import { PasswordCard, SettingsPage } from '@/routes/SettingsPage'
import './index.css'

const queryClient = new QueryClient({
  defaultOptions: { queries: { retry: 1, refetchOnWindowFocus: true } },
})

function Splash() {
  return <div className="min-h-dvh" aria-busy="true" />
}

/** Signs-in gate; renders the layout that fits the user's role. */
function Authed({ roles, bare }: { roles?: Role[]; bare?: boolean }) {
  const { data: me, isLoading, isError } = useMe()
  if (isLoading) return <Splash />
  if (isError) return <p className="p-8 text-danger">Server tidak bisa dihubungi. Coba muat ulang.</p>
  if (!me) return <Navigate to="/login" replace />
  if (roles && !roles.includes(me.role)) return <Navigate to={homeFor(me)} replace />
  if (bare) return <Outlet />
  return me.role === 'owner' ? <Shell /> : <PublisherLayout />
}

function PublisherLayout() {
  const { data: me } = useMe()
  const logout = useLogout()
  const navigate = useNavigate()
  return (
    <div className="min-h-dvh">
      <header className="flex items-center justify-between border-b border-line px-4 py-3">
        <Link to="/upload" className="flex items-center gap-2.5 text-[15px] font-semibold">
          <span className="flex size-8 items-center justify-center rounded-lg bg-fg text-sm font-bold text-bg">S</span>
          Shorts Studio
        </Link>
        <div className="flex items-center gap-1">
        <Link to="/account" className="flex h-10 items-center rounded-[10px] px-3 text-sm text-muted hover:bg-surface-2 hover:text-fg">
          Akun
        </Link>
        <button
          type="button"
          onClick={() => logout.mutate(undefined, { onSuccess: () => navigate('/login', { replace: true }) })}
          className="flex h-10 items-center gap-2 rounded-[10px] px-3 text-sm text-muted hover:bg-surface-2 hover:text-fg"
        >
          {me?.name}
          <LogOut size={17} strokeWidth={1.7} aria-hidden="true" />
        </button>
        </div>
      </header>
      <Outlet />
    </div>
  )
}

function NotFound(): ReactNode {
  return (
    <div className="p-8">
      <h1 className="text-xl font-semibold">Halaman tidak ada</h1>
      <Link to="/" className="mt-2 inline-block text-muted underline">
        Ke beranda
      </Link>
    </div>
  )
}

const router = createBrowserRouter([
  { path: '/login', element: <Login /> },
  {
    element: <Authed roles={['owner']} />,
    children: [
      { path: '/', element: <Home /> },
      { path: '/e/:channel/:code', element: <EpisodePage /> },
      { path: '/jobs', element: <Jobs /> },
      { path: '/activity', element: <ActivityPage /> },
      { path: '/settings', element: <SettingsPage /> },
    ],
  },
  { element: <Authed roles={['owner']} bare />, children: [{ path: '/e/:channel/:code/review', element: <ReviewPage /> }] },
  {
    element: <Authed />,
    children: [
      { path: '/upload', element: <UploadQueue /> },
      { path: '/account', element: <div className="mx-auto max-w-[560px] px-4 py-6"><PasswordCard /></div> },
    ],
  },
  { path: '*', element: <NotFound /> },
])

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
)
