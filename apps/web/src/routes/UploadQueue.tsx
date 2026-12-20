import { CloudUpload } from 'lucide-react'
import { Card } from '@/components/ui'
import { useMe } from '@/lib/auth'

/** Episodes ready to post. Mobile-first: the publisher uses this from a phone. */
export function UploadQueue() {
  const { data: me } = useMe()
  const platforms = me?.role === 'publisher' ? 'TikTok & Facebook' : 'YouTube Shorts'

  return (
    <div className="mx-auto flex max-w-[720px] flex-col gap-5 px-4 py-6 md:px-8">
      <div>
        <h1 className="text-[26px] font-semibold tracking-[-0.02em]">Siap upload</h1>
        <p className="mt-1 text-sm text-muted">Tugas kamu: {platforms}</p>
      </div>
      <Card className="flex flex-col items-center gap-3 px-6 py-12 text-center">
        <div className="flex size-12 items-center justify-center rounded-2xl bg-surface-2 text-muted">
          <CloudUpload size={22} strokeWidth={1.7} aria-hidden="true" />
        </div>
        <h2 className="text-base font-semibold">Belum ada video final</h2>
        <p className="max-w-[340px] text-sm leading-relaxed text-muted">
          Video yang sudah di-approve muncul di sini, lengkap dengan tombol download dan caption.
        </p>
      </Card>
    </div>
  )
}
