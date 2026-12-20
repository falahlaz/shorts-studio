# Shorts Studio

CMS produksi YouTube Shorts: handoff dari ChatGPT (MCP) → produksi Codex → review → final → distribusi (YouTube, TikTok, Facebook).

- Rencana: [docs/PLAN.md](docs/PLAN.md) · catatan MCP/Fase 0: [docs/MCP.md](docs/MCP.md)
- Backend Go (`apps/server`), web React + Vite + Tailwind (`apps/web`), SQLite di `/data/studio.db`.

## Dev

```sh
make test                      # go vet + go test + build web
cd apps/web && npm run dev     # Vite, proxy /api ke BACKEND_URL (default 127.0.0.1:8080)
make build && STUDIO_DATA_DIR=./.dev STUDIO_COOKIE_SECURE=false ./bin/shorts-studio serve
```

## Deploy (arunoir)

App jalan di Docker dari `~/apps/shorts-studio` (`docker-compose.yml` + `.env`, contoh di `deploy/`). Port `127.0.0.1:8094`, publik lewat tunnel Cloudflare `shorts-studio` (`~/.cloudflared/shorts-studio.yml`, unit `cloudflared-shorts-studio` di systemd --user).

```sh
make deploy                               # build image lokal + compose up + healthcheck
make user U=evira N=Evira R=publisher     # buat user / reset password (password dibaca dari stdin)
make logs
```
