import { Check, Copy } from 'lucide-react'
import { forwardRef, useEffect, useRef, useState, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode } from 'react'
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

export function Pill({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <span className={cn('inline-flex h-6 items-center gap-1.5 rounded-full px-2.5 text-xs font-medium', className)}>{children}</span>
  )
}

/** Tone-colored pill: translucent fill of the meaning color. */
export function TonePill({ tone, children }: { tone: 'attention' | 'running' | 'chatgpt' | 'done' | 'danger' | 'muted'; children: ReactNode }) {
  const map = {
    attention: 'bg-attention/12 text-attention',
    running: 'bg-running/12 text-running',
    chatgpt: 'bg-chatgpt/12 text-chatgpt',
    done: 'bg-done/12 text-done',
    danger: 'bg-danger/12 text-danger',
    muted: 'bg-surface-2 text-muted',
  }
  return <Pill className={map[tone]}>{children}</Pill>
}

export function Mono({ className, children }: { className?: string; children: ReactNode }) {
  return <span className={cn('font-mono text-xs text-subtle', className)}>{children}</span>
}

export function Segmented<T extends string>({
  value,
  onChange,
  options,
  className,
}: {
  value: T
  onChange: (v: T) => void
  options: { value: T; label: ReactNode }[]
  className?: string
}) {
  return (
    <div role="tablist" className={cn('flex gap-0.5 rounded-[10px] border border-line bg-surface p-[3px]', className)}>
      {options.map((o) => (
        <button
          key={o.value}
          role="tab"
          type="button"
          aria-selected={o.value === value}
          onClick={() => onChange(o.value)}
          className={cn(
            'h-[30px] whitespace-nowrap rounded-[7px] px-3 text-[13px] transition-colors',
            o.value === value ? 'bg-raised text-fg' : 'text-subtle hover:text-fg',
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  )
}

export function Tabs<T extends string>({
  value,
  onChange,
  options,
}: {
  value: T
  onChange: (v: T) => void
  options: { value: T; label: ReactNode }[]
}) {
  return (
    <div role="tablist" className="flex gap-1 overflow-x-auto border-b border-line px-4">
      {options.map((o) => (
        <button
          key={o.value}
          role="tab"
          type="button"
          aria-selected={o.value === value}
          onClick={() => onChange(o.value)}
          className={cn(
            '-mb-px h-[38px] whitespace-nowrap border-b-2 px-2.5 text-[13px] font-medium transition-colors',
            o.value === value ? 'border-fg text-fg' : 'border-transparent text-subtle hover:text-fg',
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  )
}

export function Textarea({ className, ...props }: React.TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return (
    <textarea
      className={cn(
        'w-full rounded-[10px] border border-line-strong bg-surface px-3 py-2.5 text-[14px] leading-relaxed text-fg placeholder:text-subtle focus:border-subtle focus:outline-none',
        className,
      )}
      {...props}
    />
  )
}

export function ErrorText({ error }: { error: unknown }) {
  if (!error) return null
  return (
    <p role="alert" className="text-sm text-danger">
      {error instanceof Error ? error.message : String(error)}
    </p>
  )
}

export function Skeleton({ className }: { className?: string }) {
  return <div aria-hidden="true" className={cn('animate-pulse rounded-xl bg-surface-2', className)} />
}

/** Minimal accessible dialog built on <dialog>. */
export function Dialog({
  open,
  onClose,
  title,
  children,
  wide,
}: {
  open: boolean
  onClose: () => void
  title: string
  children: ReactNode
  wide?: boolean
}) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const d = ref.current
    if (!d) return
    if (open && !d.open) d.showModal()
    if (!open && d.open) d.close()
  }, [open])
  return (
    <dialog
      ref={ref}
      onClose={onClose}
      onClick={(e) => e.target === ref.current && onClose()}
      className={cn(
        'm-auto w-[calc(100%-32px)] rounded-[var(--radius-card)] border border-line-strong bg-surface p-0 text-fg backdrop:bg-black/60',
        wide ? 'max-w-[720px]' : 'max-w-[460px]',
      )}
    >
      {open && (
        <div className="flex flex-col gap-5 p-6">
          <h2 className="text-lg font-semibold tracking-[-0.01em]">{title}</h2>
          {children}
        </div>
      )}
    </dialog>
  )
}

export function CopyButton({ text, label = 'Salin', className }: { text: string; label?: string; className?: string }) {
  const [done, setDone] = useState(false)
  return (
    <button
      type="button"
      onClick={async () => {
        await navigator.clipboard.writeText(text)
        setDone(true)
        setTimeout(() => setDone(false), 1500)
      }}
      className={cn(
        'inline-flex h-8 items-center gap-1.5 rounded-lg border border-line-strong px-2.5 text-[13px] text-fg hover:bg-surface-2',
        className,
      )}
    >
      {done ? <Check size={14} aria-hidden="true" /> : <Copy size={14} aria-hidden="true" />}
      {done ? 'Tersalin' : label}
    </button>
  )
}
