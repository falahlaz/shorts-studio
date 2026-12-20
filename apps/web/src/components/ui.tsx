import { forwardRef, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode } from 'react'
import { cn } from '@/lib/cn'

type Variant = 'primary' | 'secondary' | 'ghost'

const variants: Record<Variant, string> = {
  // One primary (solid white) action per screen; everything else is outlined or ghost.
  primary: 'bg-fg text-bg font-semibold hover:bg-white disabled:bg-raised disabled:text-subtle',
  secondary: 'border border-line-strong text-fg hover:bg-surface-2 disabled:text-subtle',
  ghost: 'text-muted hover:text-fg hover:bg-surface-2',
}

export const Button = forwardRef<HTMLButtonElement, ButtonHTMLAttributes<HTMLButtonElement> & { variant?: Variant }>(
  function Button({ variant = 'secondary', className, ...props }, ref) {
    return (
      <button
        ref={ref}
        className={cn(
          'inline-flex h-10 items-center justify-center gap-2 rounded-[10px] px-4 text-sm transition-colors disabled:cursor-not-allowed',
          variants[variant],
          className,
        )}
        {...props}
      />
    )
  },
)

export const Input = forwardRef<HTMLInputElement, InputHTMLAttributes<HTMLInputElement>>(function Input(
  { className, ...props },
  ref,
) {
  return (
    <input
      ref={ref}
      className={cn(
        'h-11 w-full rounded-[10px] border border-line-strong bg-surface px-3 text-[15px] text-fg placeholder:text-subtle',
        'focus:border-subtle focus:outline-none',
        className,
      )}
      {...props}
    />
  )
})

export function Field({ label, htmlFor, children }: { label: string; htmlFor: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-2">
      <label htmlFor={htmlFor} className="text-sm text-muted">
        {label}
      </label>
      {children}
    </div>
  )
}

export function Card({ className, children }: { className?: string; children: ReactNode }) {
  return <section className={cn('rounded-[var(--radius-card)] border border-line bg-surface', className)}>{children}</section>
}

export function StatusDot({ tone, pulse }: { tone: 'attention' | 'running' | 'done' | 'muted'; pulse?: boolean }) {
  const color = { attention: 'bg-attention', running: 'bg-running', done: 'bg-done', muted: 'bg-subtle' }[tone]
  return (
    <span
      aria-hidden="true"
      className={cn('inline-block size-[7px] rounded-full', color)}
      style={pulse ? { animation: 'pulse-dot 1.2s ease-in-out infinite alternate' } : undefined}
    />
  )
}
