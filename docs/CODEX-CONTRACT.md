# Kontrak agent produksi (worker)

Worker (`apps/server/cmd/worker`) jalan di host sebagai unit systemd `--user`, bukan di container, karena CLI Codex dan Claude beserta login-nya ada di host. Dia polling `POST /internal/worker/next` (loopback, `Authorization: Bearer $STUDIO_WORKER_TOKEN`; request yang lewat tunnel ditolak), menjalankan satu job pada satu waktu, mengirim event tiap 2 detik ke `/internal/jobs/{id}/events` (balasan berisi `cancel`), lalu lapor hasil ke `/internal/jobs/{id}/finish`.

## Pilih agent

Owner memilih Codex atau Claude per job (produksi, revisi, final, dan saat mengulang job gagal). Pilihannya disimpan di `jobs.agent`; `jobs.codex_session` berisi ID sesi agent yang menjalankan job itu, apa pun agent-nya.

- Tiap polling, worker mengirim daftar CLI yang terpasang (`agents`). Server hanya memberi job yang bisa dijalankan worker itu; worker lama tanpa `agents` dianggap hanya bisa Codex.
- Sesi dilanjutkan hanya kalau job sukses terakhir dibuat agent yang sama. Kalau ganti agent, sesi baru dibuka dan prompt diberi catatan handover supaya dia baca handoff, laporan, dan source terakhir dulu.
- **Setujui & lanjutkan** selalu memakai agent yang bertanya.

## Perintah Codex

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

## Perintah Claude

```
claude -p --output-format stream-json --verbose --setting-sources project,local --settings <settings.json> \
  --permission-mode acceptEdits --permission-prompts none --add-dir <folder episode> --json-schema <skema> \
  [--resume <session>] --allowedTools Bash,WebSearch,WebFetch,<tool ElevenLabs>
```

- Sandbox (`claudeSettings` di `cmd/worker/claude.go`): Bash cuma bisa menulis ke workdir, folder episode, dan `/tmp`; jaringan terbuka; tidak bisa dimatikan dari dalam. Unix socket dibuka karena Chrome butuh untuk render, tapi socket Docker dan `/run/user` disembunyikan. Butuh `bubblewrap` dan `socat` di host.
- Setting user (`~/.claude`: hook, token, CLAUDE.md) tidak ikut dimuat.
- Konektor claude.ai: hanya **Elevenlabs MCP** (`https://api.elevenlabs.io/v1/mcp`) yang dimuat, dan hanya tool narasi di `claudeTools` yang diizinkan. Kalau konektornya dilepas atau diganti nama di claude.ai, job berhenti dengan `blocked`; sesuaikan nama tool di `cmd/worker/claude.go`.
- Env worker `CLAUDE_EXTRA_ARGS` mengganti flag di baris terakhir, misalnya untuk menambah `--model` atau `--mcp-config`.

## Umum

Env `STUDIO_*` tidak diteruskan ke agent. Prompt dikirim lewat stdin. Env worker `CODEX_EXTRA_ARGS` dan `CODEX_RESUME_ARGS` mengganti flag tambahan masing-masing.

- `workdir` per channel: kolom `channels.workdir`, default root channel. Randomly Logical = `Randomly Logical/shorts-studio` (repo dengan AGENTS.md).
- Timeout 90 menit; dibatalkan dari web → SIGTERM ke process group agent.
- Worker diam > 10 menit saat job jalan → job ditandai gagal oleh server.

## Prompt

- `produce`: isi `handoff/CODEX_PROMPT.md`.
- `revise`: prompt revisi (dari ChatGPT via `submit_revision_prompt` atau ditulis manual), juga disalin ke `revisions/rNNNN.prompt.md`.
- `final`: instruksi render master dari preview terakhir yang disetujui.

Server menambahkan footer kontrak: folder episode (path relatif dari workdir), folder output (`review/rNNNN/` atau `final/`), izin tetap untuk narasi ElevenLabs di `produce` dan `revise` (satu take, tanpa bertanya lagi), larangan memakai kredit berbayar untuk hal lain di luar yang diizinkan handoff (berhenti dengan `needs_approval`), larangan publish/upload, dan kewajiban mengakhiri dengan JSON sesuai skema.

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

## Pembersihan setelah final

Setelah job `final` sukses dan video ada di `final/`, server menghapus file sisa episode itu (`internal/episode/cleanup.go`) dan mencatatnya di Aktivitas. Selama pembersihan, job baru tidak dimulai.

- **Dihapus:** `.cache/webpack`, bundle Remotion, `svg-frames`/`native-frames`, profil browser, `__pycache__`, audio antara (`foley`, `natural-mix`, `mix-premaster`, `voice-delivery`) kalau file narasi ada di folder yang sama, dan file ≥ 1 MB yang isinya sama persis dengan file di folder hasil.
- **Tidak disentuh:** `handoff/`, `review/`, `final/`, `publish/`, `revisions/`, source, narasi, `master.wav`, `node_modules`, dan semua yang tidak ada di daftar.
- **Cache bersama:** build di `<workdir>/experiments/*/{.cache,node_modules/.cache}/webpack` dihapus kalau umurnya lebih dari 48 jam.
- **Manual:** Pengaturan → File sisa render (`GET /api/cleanup` menghitung, `POST` menghapus). Untuk episode lama yang sudah tayang, hanya cache webpack yang dihapus.
