import { useState, type FormEvent } from 'react'
import { Navigate, useNavigate } from 'react-router'
import { Button, Field, Input } from '@/components/ui'
import { homeFor, useLogin, useMe } from '@/lib/auth'

export function Login() {
  const { data: me } = useMe()
  const login = useLogin()
  const navigate = useNavigate()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')

  if (me) return <Navigate to={homeFor(me)} replace />

  const submit = (e: FormEvent) => {
    e.preventDefault()
    login.mutate({ username, password }, { onSuccess: (u) => navigate(homeFor(u), { replace: true }) })
  }

  return (
    <div className="flex min-h-dvh items-center justify-center px-5 py-10">
      <div className="w-full max-w-[380px]">
        <div className="mb-10 flex items-center gap-3">
          <div className="flex size-10 items-center justify-center rounded-xl bg-fg text-base font-bold text-bg">S</div>
          <div>
            <div className="text-[15px] font-semibold">Shorts Studio</div>
            <div className="text-sm text-subtle">Randomly Logical</div>
          </div>
        </div>
        <h1 className="mb-2 text-[28px] font-semibold tracking-[-0.025em]">Masuk</h1>
        <p className="mb-8 text-[15px] text-muted">Pakai akun yang dibuatin Falah.</p>
        <form onSubmit={submit} className="flex flex-col gap-5" noValidate>
          <Field label="Username" htmlFor="username">
            <Input
              id="username"
              autoComplete="username"
              autoCapitalize="none"
              spellCheck={false}
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              required
              autoFocus
            />
          </Field>
          <Field label="Password" htmlFor="password">
            <Input
              id="password"
              type="password"
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
            />
          </Field>
          {login.error && (
            <p role="alert" className="rounded-[10px] border border-danger/30 bg-danger/10 px-3 py-2.5 text-sm text-danger">
              {login.error.message}
            </p>
          )}
          <Button type="submit" variant="primary" className="mt-2 h-11" disabled={login.isPending || !username || !password}>
            {login.isPending ? 'Masuk…' : 'Masuk'}
          </Button>
        </form>
      </div>
    </div>
  )
}
