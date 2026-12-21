# Kontrak Codex (worker)

Worker (`apps/server/cmd/worker`) jalan di host sebagai unit systemd `--user`, bukan di container, karena Codex CLI dan login-nya ada di host. Dia polling `POST /internal/worker/next` (loopback, `Authorization: Bearer $STUDIO_WORKER_TOKEN`; request yang lewat tunnel ditolak), menjalankan satu job pada satu waktu, mengirim event tiap 2 detik ke `/internal/jobs/{id}/events` (balasan berisi `cancel`), lalu lapor hasil ke `/internal/jobs/{id}/finish`.

## Perintah

Job baru (`produce`):

```
codex exec --json --skip-git-repo-check -C <workdir> --add-dir <folder episode> \
  -o <last.json> --output-schema <schema.json> --approve-for-me \
  -c sandbox_workspace_write.network_access=true -
```

`--approve-for-me` sudah memakai sandbox workspace-write, jadi tidak boleh digabung dengan `-s`.

Revisi dan final memakai `codex exec resume <session>` dari job sukses terakhir, supaya Codex ingat konteks produksinya. `resume` tidak menerima `--approve-for-me`, `-s`, `-C`, maupun `--add-dir`, jadi sandbox diatur lewat config:

```
codex exec resume --json --skip-git-repo-check -o <last.json> --output-schema <schema.json> \
  -c 'sandbox_workspace_write.writable_roots=["<folder episode>"]' -c 'sandbox_mode="workspace-write"' \
  -c sandbox_workspace_write.network_access=true -c 'approval_policy="never"' <session> -
```

Prompt dikirim lewat stdin. Env worker `CODEX_EXTRA_ARGS` dan `CODEX_RESUME_ARGS` mengganti flag tambahan masing-masing.

- `workdir` per channel: kolom `channels.workdir`, default root channel. Randomly Logical = `Randomly Logical/shorts-studio` (repo dengan AGENTS.md).
- Timeout 90 menit; dibatalkan dari web → SIGTERM ke process group Codex.
- Worker diam > 10 menit saat job jalan → job ditandai gagal oleh server.

## Prompt

- `produce`: isi `handoff/CODEX_PROMPT.md`.
- `revise`: prompt revisi (dari ChatGPT via `submit_revision_prompt` atau ditulis manual), juga disalin ke `revisions/rNNNN.prompt.md`.
- `final`: instruksi render master dari preview terakhir yang disetujui.

Server menambahkan footer kontrak: folder episode (path relatif dari workdir), folder output (`review/rNNNN/` atau `final/`), larangan memakai kredit berbayar di luar yang diizinkan handoff (berhenti dengan `needs_approval`), larangan publish/upload, dan kewajiban mengakhiri dengan JSON sesuai skema.

## Pesan akhir (skema)

```json
{"status":"ok|needs_approval|blocked","reason":"","checks":{"fact_check":"pass|fail|unknown","technical":"…","licensing":"…"},"duration_seconds":34.2,"notes":"…"}
```

- `ok` → job sukses; scan folder; preview baru → tahap `review` + “Preview rNNNN siap di-review”. Final → tahap `final`.
- `needs_approval` / `blocked` → job “butuh lo”, alasan tampil di Beranda. Tombol **Ulangi** mengantrekan ulang.
- Pesan tidak valid / exit error → gagal, potongan stderr disimpan sebagai alasan.

## Yang dibaca dari folder

Scanner (tiap 2 menit, setelah tiap job, dan tombol pindai ulang): video terbesar/bernama `master`/`final`/`preview` jadi video revisi; `*contact-sheet*` jadi contact sheet; `*.md` di level atas jadi laporan; `*.zip` jadi ZIP review. Tahap hanya maju, tidak pernah mundur karena scan.

## Persetujuan (needs_approval)

Kalau Codex selesai dengan `needs_approval`, owner menjawab di kartu job (**Setujui & lanjutkan**). Jawabannya ditambahkan ke `handoff/APPROVALS.md` dan dihitung sebagai otorisasi tertulis. Lalu job baru (`continue_of`) melanjutkan sesi Codex yang sama dengan pertanyaan dan jawaban itu, menulis ke revisi yang sama. **Ulangi dari awal** tetap tersedia kalau mau mulai dari nol.
