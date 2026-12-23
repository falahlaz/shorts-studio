# Shorts Studio

CMS produksi YouTube Shorts: handoff dari ChatGPT (MCP) → produksi Codex atau Claude → review → final → distribusi (YouTube, TikTok, Facebook).

- Rencana: [docs/PLAN.md](docs/PLAN.md) · catatan MCP/Fase 0: [docs/MCP.md](docs/MCP.md)
- Backend Go (`apps/server`), web React + Vite + Tailwind (`apps/web`), SQLite di `/data/studio.db`.
- Kontrak agent dan worker: [docs/CODEX-CONTRACT.md](docs/CODEX-CONTRACT.md).

## Cara pakai (alur)

1. **ChatGPT** (connector MCP Shorts Studio): `create_episode` → `save_handoff_file` (CODEX_PROMPT.md, script_locked.txt, shot_directions.md, acceptance_criteria.md, dst.) → `save_image` / `request_upload_link` (storyboard, thumbnail) → `save_publish_package` per platform → `mark_handoff_ready`.
2. **Web** (`studio.arunoir.space`): episode muncul di Beranda → pilih **Codex** atau **Claude** → **Mulai produksi** → worker menjalankannya di host → preview masuk `review/r0001/`.
3. **Review**: tonton, catat per detik (tombol N), lalu bilang ke ChatGPT “cek review EPxxx” → `get_review` + `submit_revision_prompt` → **Jalankan di Codex/Claude** → `r0002`. MCP mati? “Salin brief” lalu tempel ke chat.
4. **Approve & render final** → `final/` → **Setujui & kirim ke distribusi**.
5. **Siap upload**: Evira download video + thumbnail, salin caption TikTok/FB, tandai **Sudah upload**. Lo untuk YouTube.

Folder episode baru: `~/Contents/<Channel>/episodes/EPxxx-slug/{handoff,review/rNNNN,final,publish,revisions}`. Episode lama (`deliverables/`) diimpor dari Pengaturan sebagai “episode lama” (hanya dilihat).

## Dev

```sh
make test                      # go vet + go test + build web
cd apps/web && npm run dev     # Vite, proxy /api ke BACKEND_URL (default 127.0.0.1:8080)
make build && STUDIO_DATA_DIR=./.dev STUDIO_COOKIE_SECURE=false ./bin/shorts-studio serve
```

## Deploy (arunoir)

Push ke `main` → GitHub Actions: test (Go + web), lalu SSH ke arunoir lewat Cloudflare Tunnel dan jalanin `deploy/deploy.sh` (checkout `~/apps/shorts-studio/src`, backup DB, build image, `compose up`, update worker kalau berubah dan nggak ada job jalan). Secret repo: `SSH_PRIVATE_KEY`, `SSH_HOST`, `SSH_USER`. Manual:

App jalan di Docker dari `~/apps/shorts-studio` (`docker-compose.yml` + `.env`, contoh di `deploy/`). Port `127.0.0.1:8094`, publik lewat tunnel Cloudflare `shorts-studio` (`~/.cloudflared/shorts-studio.yml`, unit `cloudflared-shorts-studio` di systemd --user).

```sh
make deploy                               # build image lokal + compose up + healthcheck
make user U=evira N=Evira R=publisher     # buat user / reset password (password dibaca dari stdin)
make logs
make worker                               # build worker host + (re)start unit systemd --user shorts-studio-worker
```

Worker: `~/apps/shorts-studio/bin/shorts-studio-worker`, unit `~/.config/systemd/user/shorts-studio-worker.service`, token `STUDIO_WORKER_TOKEN` dari `.env` app. Log: `journalctl --user -u shorts-studio-worker -f`. Backup DB harian otomatis ke `~/apps/shorts-studio/data/backups/` (14 terakhir).

Uji MCP dari terminal: `./bin/probe https://studio.arunoir.space/mcp/<token>` (list tool + ping) atau `./bin/probe <url> list_episodes '{}'`.
