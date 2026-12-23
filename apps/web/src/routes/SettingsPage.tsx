import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button, Card, ErrorText, Field, Input, Mono, StatusDot } from '@/components/ui'
import { api } from '@/lib/api'
import { agentLabel, ago, bytes } from '@/lib/format'

export function SettingsPage() {
  const s = useQuery({ queryKey: ['settings'], queryFn: api.settings, refetchInterval: 15_000 })
  const qc = useQueryClient()
  const imp = useMutation({ mutationFn: api.importLegacy, onSuccess: () => qc.invalidateQueries({ queryKey: ['episodes'] }) })
  const workerOnline = s.data?.worker_last_seen && Date.now() - new Date(s.data.worker_last_seen).getTime() < 60_000
  return (
    <div className="mx-auto flex max-w-[760px] flex-col gap-5 px-5 py-6 md:px-8">
      <h1 className="text-[26px] font-semibold tracking-[-0.02em]">Pengaturan</h1>

      <Card className="flex flex-col gap-3 p-5">
        <h2 className="font-semibold">Koneksi</h2>
        <Row label="MCP untuk ChatGPT">
          <StatusDot tone={s.data?.mcp_enabled ? 'done' : 'attention'} /> {s.data?.mcp_enabled ? 'Aktif' : 'Mati (token belum diset)'}
        </Row>
        {s.data?.mcp_enabled && (
          <p className="text-sm text-muted">
            URL connector: <Mono>{s.data.mcp_url_hint}</Mono>. Token ada di file <Mono>.env</Mono> server (STUDIO_MCP_TOKEN).
          </p>
        )}
        <Row label="Worker produksi">
          <StatusDot tone={workerOnline ? 'done' : 'attention'} />
          {!s.data?.worker_enabled ? 'Mati (token belum diset)' : workerOnline ? `Online · ${s.data.worker_agents.map((a) => agentLabel[a]).join(', ')} · ${ago(s.data.worker_last_seen)}` : s.data?.worker_last_seen ? `Terakhir terlihat ${ago(s.data.worker_last_seen)}` : 'Belum pernah terhubung'}
        </Row>
        <Row label="Versi">
          <Mono>{s.data?.version}</Mono>
        </Row>
      </Card>

      <CleanupCard />

      <Card className="flex flex-col gap-3 p-5">
        <h2 className="font-semibold">Episode lama</h2>
        <p className="text-sm text-muted">
          Daftarkan folder <Mono>deliverables/EPxxx-*</Mono> sebagai episode lama (hanya dilihat). File tidak dipindah.
        </p>
        <Button variant="secondary" className="self-start" disabled={imp.isPending} onClick={() => imp.mutate()}>
          {imp.isPending ? 'Mengimpor…' : 'Impor episode lama'}
        </Button>
        {imp.data && (
          <p className="text-sm text-muted">
            Ditambahkan: {imp.data.added.join(', ') || 'tidak ada'}. Sudah ada: {imp.data.skipped.join(', ') || '–'}.
          </p>
        )}
        <ErrorText error={imp.error} />
      </Card>

      <PasswordCard />
    </div>
  )
}

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-4 border-b border-line py-2 text-sm last:border-0">
      <span className="text-muted">{label}</span>
      <span className="flex items-center gap-2">{children}</span>
    </div>
  )
}

export function PasswordCard() {
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const change = useMutation({
    mutationFn: () => api.changePassword(current, next),
    onSuccess: () => {
      setCurrent('')
      setNext('')
    },
  })
  return (
    <Card className="flex flex-col gap-4 p-5">
      <h2 className="font-semibold">Ganti password</h2>
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          change.mutate()
        }}
      >
        <Field label="Password sekarang" htmlFor="pw-cur">
          <Input id="pw-cur" type="password" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} required />
        </Field>
        <Field label="Password baru (min. 10 karakter)" htmlFor="pw-new">
          <Input id="pw-new" type="password" autoComplete="new-password" minLength={10} value={next} onChange={(e) => setNext(e.target.value)} required />
        </Field>
        <ErrorText error={change.error} />
        {change.isSuccess && <p className="text-sm text-done">Password diganti. Sesi di perangkat lain sudah keluar.</p>}
        <Button type="submit" variant="secondary" className="self-start" disabled={change.isPending}>
          Simpan
        </Button>
      </form>
    </Card>
  )
}

/** Leftovers go automatically after a final render; this clears older episodes. */
function CleanupCard() {
  const check = useMutation({ mutationFn: api.cleanupCheck })
  const run = useMutation({ mutationFn: api.cleanupRun, onSuccess: () => check.reset() })
  const found = check.data
  return (
    <Card className="flex flex-col gap-3 p-5">
      <h2 className="font-semibold">File sisa render</h2>
      <p className="text-sm text-muted">
        Dibersihkan otomatis setelah render final. Yang dihapus: cache Remotion, frame mentah, profil browser, audio antara, dan salinan ganda. Handoff, review,
        final, publish, narasi, dan source tetap ada.
      </p>
      {found && (
        <p className="text-sm">
          {found.bytes === 0
            ? 'Sudah bersih.'
            : `Bisa dihapus ${bytes(found.bytes)}: ${[
                ...(found.shared_bytes ? [`cache bersama ${bytes(found.shared_bytes)}`] : []),
                ...found.episodes.map((e) => `${e.code} ${bytes(e.bytes)}`),
              ].join(', ')}.`}
        </p>
      )}
      {run.data && <p className="text-sm text-done">{bytes(run.data.bytes)} dibersihkan.</p>}
      <div className="flex flex-wrap gap-2">
        <Button
          disabled={check.isPending || run.isPending}
          onClick={() => {
            run.reset()
            check.mutate()
          }}
        >
          {check.isPending ? 'Menghitung…' : 'Cek ukuran'}
        </Button>
        {!!found?.bytes && (
          <Button disabled={run.isPending} onClick={() => run.mutate()}>
            {run.isPending ? 'Membersihkan…' : `Hapus ${bytes(found.bytes)}`}
          </Button>
        )}
      </div>
      <ErrorText error={check.error ?? run.error} />
    </Card>
  )
}
