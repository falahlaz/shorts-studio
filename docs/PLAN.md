# Shorts Studio: rencana implementasi

Status: disetujui, menunggu hasil Fase 0 · 20 Desember 2026
Desain acuan: canvas "Shorts Studio CMS — Desain & Fitur", artboard **Modern · Beranda studio** dan **Modern · Review episode** (https://claude.ai/artifact/ETVGLYWND1EV1WP7utUhJK).

---

## 1. Tujuan

1. **Hapus kerja kurir.** Lo nggak perlu lagi download/upload ZIP atau copy-paste prompt antara ChatGPT dan Codex.
2. **Bagi distribusi.** Pacar lo bisa ambil video, thumbnail, dan caption final buat TikTok dan Facebook dari HP, tanpa akses ke server.
3. **Satu tempat buat lihat status** tiap episode: tahap, revisi, checklist rilis, dan status tayang per platform.

### Bukan tujuan MVP

- Upload otomatis ke YouTube/TikTok/FB (tetap manual).
- Pindahin sesi kreatif dari ChatGPT. ChatGPT tetap dipakai buat riset, naskah, storyboard, thumbnail, dan caption.
- Analitik views, kalender publikasi, dan pembersihan cache. Masuk fase 7.
- Mengubah atau memindahkan file episode lama.

---

## 2. Alur kerja setelah jadi

```
ChatGPT (sesi kreatif)
  │  MCP: create_episode, save_handoff_file, request_upload_link, save_publish_package
  ▼
Studio app ── episodes/EPxxx/handoff/ + DB
  │  lo klik "Kirim ke produksi"
  ▼
Worker (host) ── codex exec ── review/r0001/
  │  lo nonton preview di web, tulis catatan bertimestamp
  ├─ revisi: ChatGPT get_review → submit_revision_prompt → lo klik "Jalankan di Codex" → review/r0002/
  ▼
lo klik "Approve & render final" ── worker ── final/
  ▼
Distribusi: lo upload YouTube; pacar lo download + salin caption buat TikTok & FB, lalu tandai tayang + link
```

### Tahap episode (state machine)

| Tahap | Masuk ketika | Keluar ketika |
|---|---|---|
| `handoff` | `create_episode` via MCP | Lo klik **Kirim ke produksi** (syarat: file wajib lengkap) |
| `production` | Job `produce` atau `revise` antre/jalan | Job selesai → `review`; job gagal atau butuh approval → tetap di sini dengan flag `needs_attention` |
| `review` | Paket review `rNNNN` terdeteksi | **Jalankan revisi** → `production` · **Approve** → `final_render` |
| `final_render` | Job `final` antre/jalan | Master terdeteksi di `final/` → `final` |
| `final` | Master + paket publish ada | Minimal satu platform tayang → `distribution` |
| `distribution` | Ada platform yang tayang | Semua platform yang ditargetkan tayang → `published` |
| `published` | Semua tayang | Selesai |

Satu episode bisa ditandai `needs_attention` di tahap mana pun (job gagal, butuh approval berbayar, atau file handoff kurang). Flag ini muncul sebagai badge kuning "butuh lo".

---

## 3. Arsitektur

```
Internet ── Cloudflare Tunnel (studio.arunoir.space) ── 127.0.0.1:8094
                                                         │
┌──────────────── Docker: ~/apps/shorts-studio ─────────┴────────────┐
│ container "app" (Go, UID 1000)                                     │
│   /            React SPA (embed)                                   │
│   /api/*       REST JSON + SSE (cookie session)                    │
│   /mcp         MCP streamable HTTP (auth terpisah)                 │
│   /internal/*  API worker (token, hanya terima dari 127.0.0.1/LAN) │
│   volume ./data → /data (studio.db, cache, backups)                │
│   bind ~/Contents → /content                                       │
└────────────────────────────────────────────────────────────────────┘
          ▲ HTTP 127.0.0.1:8094/internal (token)
┌─────────┴────────── Host: systemd --user shorts-studio-worker ─────┐
│ binary yang sama: `shorts-studio worker`                           │
│ ambil job → jalankan `codex exec` di repo kerja → kirim event/log  │
│ pakai ~/.codex, Node/Remotion, ffmpeg, Python, kredensial host     │
└────────────────────────────────────────────────────────────────────┘
```

**Kenapa worker di host:** produksi butuh seluruh toolchain dan login yang ada di host. Container yang publik juga jadi nggak pegang kredensial Codex atau ElevenLabs.

---

## 4. Tech stack

| Bagian | Pilihan |
|---|---|
| Backend | Go 1.2x, `net/http` + router `chi`, satu binary dengan subcommand `serve`, `worker`, `import`, `backup`, `user` |
| DB | SQLite via `modernc.org/sqlite` (tanpa CGO), WAL, migrasi SQL bernomor di `internal/db/migrations` |
| MCP | `github.com/modelcontextprotocol/go-sdk`, transport streamable HTTP |
| Frontend | React 19 + Vite + TypeScript + Tailwind 4 + shadcn/ui + TanStack Query + React Router; font Geist / Geist Mono |
| Realtime | SSE (`/api/events`): log job, status, aktivitas |
| Media | `http.ServeContent` (dukung range request); ffmpeg di container buat poster, strip scene, proxy 720p |
| Auth web | Session cookie (HttpOnly, Secure, SameSite=Lax), bcrypt, role `owner` / `publisher` |
| Container | Dockerfile multi-stage: node build → go build → `alpine` + `ffmpeg` + `tzdata`, user 1000:1000 |
| CI/CD | GitHub Actions: test → build & push `falahlaz/shorts-studio:main` → deploy via `ssh.arunoir.space` (pola sama kayak budget-tracker) |

---

## 5. Direktori

```
~/repos/shorts-studio/                 source (GitHub falahlaz/shorts-studio)
  apps/server/
    cmd/shorts-studio/main.go
    internal/{config,db,auth,api,mcp,runner,worker,scanner,media,episode,importer,activity}
  apps/web/src/{routes,components,lib,styles}
  docs/PLAN.md · docs/MCP.md · docs/CODEX-CONTRACT.md
  Dockerfile · docker-compose.yml · Makefile · deploy/ (systemd unit worker, cloudflared snippet)

~/apps/shorts-studio/                  deploy
  docker-compose.yml · .env
  data/studio.db · data/backups/ · data/cache/

~/Contents/<Channel>/episodes/EPxxx-<slug>/      konten (bind mount /content)
  handoff/   ditulis MCP; file wajib: CODEX_PROMPT.md, script_locked.txt, shot_directions.md, acceptance_criteria.md
  review/rNNNN/   ditulis Codex: preview.mp4, contact-sheet.jpg, REVIEW.md, TECHNICAL-VALIDATION.md, LICENSING.md, STUDIO_STATUS.json
  final/     ditulis Codex: master.mp4, TECHNICAL-VALIDATION.md, LICENSING.md, STUDIO_STATUS.json
  publish/   ditulis MCP/web: thumbnail.png, captions.json
  revisions/rNNNN.prompt.md   prompt revisi yang dijalankan (arsip)
```

Episode lama di `deliverables/` dan `experiments/` hanya diindex dan nggak dipindah.

---

## 6. Model data (SQLite)

| Tabel | Kolom penting |
|---|---|
| `users` | id, username, name, email (opsional), password_hash, role, created_at |
| `sessions` | id (hash), user_id, expires_at |
| `channels` | id, slug, name, root_path, platforms (json: `["youtube","tiktok","facebook"]`) |
| `episodes` | id, channel_id, code (`EP019`), slug, title, language, stage, needs_attention, attention_reason, dir, legacy (bool), created_at, updated_at |
| `revisions` | id, episode_id, label (`r0001` / `final`), kind (review/final), dir, duration_ms, fact_check, technical, licensing (enum pass/fail/unknown), created_at |
| `files` | id, episode_id, revision_id?, area (handoff/review/final/publish), rel_path, kind, size, mtime |
| `review_notes` | id, episode_id, revision_id, timecode_ms, body, author_id, resolved, created_at |
| `revision_prompts` | id, episode_id, base_revision_id, body, source (chatgpt/manual), status (draft/queued/run/discarded), created_at |
| `jobs` | id, episode_id, kind (produce/revise/final), prompt_id?, status (queued/running/needs_attention/succeeded/failed/cancelled), attention_reason, worker_id, started_at, finished_at, exit_code |
| `job_events` | job_id, seq, ts, type (log/progress/status), payload |
| `publish_packages` | episode_id, platform, title, description, hashtags, updated_at |
| `publications` | episode_id, platform, assignee_id, status (pending/published/skipped), url, published_at, published_by |
| `activity` | id, ts, actor (user/chatgpt/codex/system), episode_id, verb, detail |
| `mcp_clients` / `upload_links` | token hash, scope, expires_at, used_at |

Aturan: **DB cuma nyimpen path file, nggak pernah isi file.** Index `files` dan `revisions` selalu bisa dibangun ulang lewat scanner.

---

## 7. Jembatan ChatGPT (MCP atau GPT Actions)

> **Catatan plan ChatGPT (20 Des 2026):** Lo pakai **ChatGPT Plus**. Halaman bantuan OpenAI ["Connecting custom MCP servers in ChatGPT"](https://help.openai.com/en/articles/12584461) cuma menyebut **Business dan Enterprise/Edu** buat custom MCP server, dan nggak nyebut Plus. Sumber pihak ketiga hasilnya saling bertentangan. Jadi lapisan "tool" dibikin **nggak terikat transport**: fungsi yang sama dibuka sebagai
> - **MCP** di `/mcp` (kalau akun Plus ternyata bisa nambah custom MCP server), atau
> - **REST + OpenAPI** di `/gpt/*` buat **Custom GPT dengan Actions** (tersedia di Plus, auth pakai API key). Jalur ini juga bisa nerima file dari percakapan lewat `openaiFileIdRefs`. Apakah gambar hasil generate ikut terkirim masih harus diuji di Fase 0.
>
> Fase 0 yang menentukan jalur mana yang dipakai. Sisa plan tetap sama.


| Tool | Input | Fungsi |
|---|---|---|
| `list_episodes` | channel?, stage?, query? | Lihat ID berikutnya, cek topik dobel, lihat status |
| `get_episode` | code | Detail, daftar file, revisi, catatan |
| `create_episode` | channel, title, slug, language, topic_keys | Buat `EPxxx` berikutnya + folder |
| `save_handoff_file` | code, filename, content (teks) | Tulis ke `handoff/`. Nama file divalidasi, maks 1 MB, ekstensi `.md .txt .json` |
| `request_upload_link` | code, target (`storyboard`/`thumbnail`/`asset`) | URL upload sekali pakai (berlaku 30 menit) buat PNG/ZIP |
| `save_publish_package` | code, platform, title, description, hashtags | Isi paket publish |
| `mark_handoff_ready` | code | Nandain handoff lengkap; web cek file wajib |
| `get_review` | code, revision? | Catatan lo + ringkasan laporan Codex + URL contact sheet dan keyframe |
| `submit_revision_prompt` | code, body | Simpan prompt revisi (status `draft`), muncul di web |

**Auth:** MCP pakai OAuth (satu client, PKCE) atau mode yang diterima ChatGPT. GPT Actions pakai API key header (`X-Studio-Key`).

**Keamanan:** tool cuma bisa nulis ke `handoff/`, `publish/`, dan `revision_prompts`. Semua path di-resolve lalu dicek tetap di dalam folder episode (anti `..` dan symlink). Tool MCP nggak bisa menjalankan Codex. Yang bisa cuma lo, lewat web.

---

## 8. Kontrak Codex (worker)

1. Worker long-poll `GET /internal/jobs/next`, lalu klaim job.
2. Prompt = isi `handoff/CODEX_PROMPT.md` (atau prompt revisi) + **footer standar** dari `docs/CODEX-CONTRACT.md`:
   - Taruh paket review di `<episode>/review/rNNNN/` (atau `final/`) dengan nama file baku.
   - Tulis `STUDIO_STATUS.json`: `{"status":"ok|needs_approval|blocked","reason":"...","duration_ms":...,"checks":{"fact_check":"pass","technical":"pass","licensing":"pass"}}`
   - Jangan generate media berbayar tanpa izin; kalau butuh, berhenti dengan `needs_approval`.
3. Jalankan `codex exec --json` di repo kerja channel (`Randomly Logical/shorts-studio`). Flag sandbox/approval dipastikan di fase 0.
4. Tiap baris JSON di-forward ke `POST /internal/jobs/{id}/events`, lalu disiarkan ke web lewat SSE.
5. Setelah proses selesai, worker trigger scan episode. Status job ditentukan dari `STUDIO_STATUS.json` + exit code.
6. Satu job jalan dalam satu waktu. Batal = SIGINT, lalu SIGKILL setelah 30 detik. Timeout default 90 menit.

Buat development dan test ada **fake codex**: script yang ngeluarin JSON dan nulis paket review palsu. Dengan ini runner bisa dites tanpa makan kuota.

---

## 9. Halaman web

| Route | Role | Isi |
|---|---|---|
| `/login` | semua | Username + password |
| `/` Beranda | owner | Kartu "butuh keputusan lo", kartu Codex live, tab tahap + grid episode (sesuai artboard Modern · Beranda) |
| `/e/:code` | owner | Detail: tahap, file handoff, revisi, paket publish, riwayat, tombol **Kirim ke produksi** |
| `/e/:code/review/:rev` | owner | Player 9:16, scrubber + penanda catatan, strip scene, tab Catatan / Checklist / Paket publish / File, kartu prompt revisi, **Approve & render final** (sesuai artboard Modern · Review) |
| `/queue` | owner | Antrean dan riwayat job, log lengkap, batal/ulang |
| `/upload` | owner, publisher | Mobile-first: episode final per platform, download video/thumbnail, salin caption, isi link, tandai tayang |
| `/settings` | owner | User, channel, token MCP, backup |
| ⌘K | owner | Cari episode, lompat ke review, kirim ke produksi |

Publisher cuma bisa akses `/upload` dan endpoint download untuk episode berstatus `final` ke atas.

---

## 10. Deploy

- **Image:** `falahlaz/shorts-studio:main`
- **Compose** (`~/apps/shorts-studio/docker-compose.yml`):
  - service `app`, `restart: unless-stopped`, `user: "1000:1000"`
  - `ports: 127.0.0.1:8094:8080`
  - volumes `./data:/data` dan `/home/falahlaz/Contents:/content`
  - healthcheck `/healthz`
- **Worker:** binary di-copy dari image yang sama (`docker cp`) ke `~/.local/bin/shorts-studio`, jadi versinya selalu sama dengan app. Unit `~/.config/systemd/user/shorts-studio-worker.service`, env `STUDIO_URL=http://127.0.0.1:8094`, `WORKER_TOKEN=...`.
- **Publik:** tambah ingress cloudflared `studio.arunoir.space → http://127.0.0.1:8094`. Path `/internal/*` ditolak kalau request datang lewat tunnel (dicek dari header `Cf-Connecting-Ip`), jadi cuma bisa dari lokal.
- **CI:** push ke `main` → `go test` + `npm run build` → build & push image → SSH deploy: `docker compose pull && up -d`, update binary worker, restart worker, cek `/healthz`.
- **Backup:** job harian di dalam app: `VACUUM INTO data/backups/studio-YYYYMMDD.db`, simpan 14 hari.

---

## 11. Fase eksekusi

Tiap fase selesai dengan hasil yang bisa dicoba. Fase 0 adalah go/no-go untuk desain MCP.

**Status (20 Des 2026):** Fase 0–6 sudah dibangun dan diuji end-to-end dengan Codex palsu (MCP → produksi → review → revisi via resume → final → distribusi → tayang). Yang masih menunggu uji nyata: (1) connector MCP dari aplikasi ChatGPT/Codex lo, (2) satu run Codex beneran untuk EP020, (3) GitHub repo + CI. Beda dari rencana: halaman antrean ada di `/jobs`; impor episode lama lewat tombol di Pengaturan (bukan CLI); `STUDIO_STATUS.json` diganti pesan akhir Codex yang divalidasi `--output-schema`.

### Fase 0: Spike (validasi risiko)
- **Langkah 0 (lo, 2 menit):** di ChatGPT → Settings → Apps & Connectors (atau Plugins) → Advanced, cek ada **Developer mode** / opsi **tambah custom MCP server** atau nggak. Ini nentuin jalur MCP atau Custom GPT Actions.
- Server Go minimal dengan `/mcp` (2 tool: `create_episode`, `save_handoff_file`) + auth.
- Dipasang sementara di `studio.arunoir.space`, lalu ditambahkan sebagai connector (jalur MCP) **atau** sebagai Action di Custom GPT "Shorts Studio" (jalur GPT).
- Cek:
  1. Metode auth apa yang diterima ChatGPT (OAuth wajib atau tidak).
  2. Tool tulis bisa dipanggil di sesi Project lo.
  3. Gimana cara paling mulus ngirim PNG storyboard/thumbnail: argumen tool atau `request_upload_link`.
- Cek flag `codex exec --json` (0.173) buat non-interaktif + perilakunya saat butuh approval.
- **Selesai kalau:** ChatGPT berhasil bikin episode + nulis file ke server, dan cara kirim gambar sudah dipilih. Hasilnya dicatat di `docs/MCP.md`.

### Fase 1: Fondasi
- Repo, struktur monorepo, config, migrasi DB, auth + role, CLI `user create`.
- Dockerfile, compose, CI build + deploy, healthcheck.
- Shell web: login, layout (rail, command bar), token desain Geist.
- **Selesai kalau:** app jalan di Docker di arunoir (dicoba via tailnet), lo dan pacar bisa login.

### Fase 2: Episode + MCP lengkap
- Semua tool MCP (bagian 7), upload link, validasi file wajib.
- Scanner folder episode + index `files` / `revisions`.
- Halaman Beranda (grid + tab tahap) dan Detail episode.
- **Selesai kalau:** satu sesi ChatGPT nyata bikin EP020 lengkap (naskah, storyboard, thumbnail, caption) dan semuanya kelihatan di web.

### Fase 3: Runner Codex
- Tabel jobs, API internal, worker host, SSE, kartu Codex live, halaman `/queue`.
- `docs/CODEX-CONTRACT.md` + tambahan satu aturan di AGENTS.md repo kerja.
- Test pakai fake codex, lalu satu run nyata EP019.
- **Selesai kalau:** klik **Kirim ke produksi** → preview `review/r0001/` muncul di web tanpa sentuh terminal.

### Fase 4: Review + loop revisi
- Player (range request + proxy 720p), scrubber + catatan bertimestamp, strip scene, checklist dari `STUDIO_STATUS.json`.
- `get_review` + `submit_revision_prompt` → kartu prompt → **Jalankan di Codex** → `r0002`.
- **Approve & render final** → job `final` → tahap `final`.
- **Selesai kalau:** satu siklus review → revisi → final selesai tanpa ZIP dan tanpa copy-paste.

### Fase 5: Distribusi
- Paket publish (edit di web), halaman `/upload` mobile, salin caption, download (video + thumbnail), tandai tayang + link, aktivitas.
- **Selesai kalau:** pacar lo upload satu episode ke TikTok dan FB cuma dari HP.

### Fase 6: Impor + go-live
- `shorts-studio import`: index EP004–EP018 dari `deliverables/` (gabungkan `-r0002`, `-final`, dll jadi revisi), tandai `legacy`.
- Backup harian, rate limit login, audit akses publik, cek `/internal` tertutup dari luar.
- Ingress publik aktif.
- **Selesai kalau:** semua episode lama kelihatan dan site publik aman dipakai berdua.

### Fase 7: Nanti
Kalender publikasi, analitik per platform, pembersihan cache/render lama, layar Shorts NextLayer, notifikasi (Telegram/email) kalau job selesai.

---

## 12. Testing

- Unit Go: validasi path dan nama file, state machine tahap, parser `STUDIO_STATUS.json`, scanner (fixture folder), auth/role.
- Integrasi: runner + fake codex end-to-end, tool MCP lewat client SDK.
- Frontend: build + typecheck; cek manual tiap fase di desktop dan HP.
- Sebelum go-live: `curl` dari luar ke `/internal/*` dan `/mcp` tanpa token harus ditolak.

---

## 13. Risiko

| Risiko | Mitigasi |
|---|---|
| Plus nggak bisa nambah custom MCP server | Jalur Custom GPT + Actions (REST/OpenAPI, API key). Instruksi Project ChatGPT dipindah ke instruksi GPT |
| ChatGPT butuh OAuth buat connector | Fase 0 memastikan dulu; kalau wajib, bikin OAuth server kecil (satu client, PKCE) di app |
| PNG dari ChatGPT nggak bisa dikirim lewat argumen tool | `request_upload_link`; cadangan terakhir: drag & drop di web |
| Codex berhenti minta approval / kena limit | Kontrak `STUDIO_STATUS.json` + deteksi exit; job jadi `needs_attention`, bukan gagal diam-diam |
| Container nulis file sebagai root | `user: 1000:1000` di compose |
| Batas 100 MB upload Cloudflare | Upload dari web cuma buat gambar/ZIP kecil; file besar tetap di server |
| Site publik diserang | Login wajib, rate limit, `/internal` cuma lokal, MCP cuma bisa nulis ke folder handoff/publish |
| Disk penuh (sekarang 239 GB kosong) | Cache bisa dihapus; peringatan di `/settings` kalau sisa < 20 GB |

---

## 14. Keputusan

| # | Keputusan | Jawaban |
|---|---|---|
| 1 | Nama repo | `shorts-studio` ✓ |
| 2 | Domain publik | `studio.arunoir.space` ✓ |
| 3 | Plan ChatGPT | **Plus**, jadi jalur MCP vs Custom GPT ditentukan di Fase 0 |
| 4 | Platform Randomly Logical | YouTube (owner), TikTok + Facebook (publisher) ✓ |
| 5 | Akun publisher | **Evira**. Login pakai **username** (`evira`) + password, nggak wajib email; password awal dibuat lewat `shorts-studio user create` |
