# Fase 0: catatan spike

Tanggal: 20 Desember 2026

## Status (20 Des 2026, malam)

Spike sudah dipensiunkan. Tool MCP sekarang disajikan app asli (`internal/mcpserver`) di container `shorts-studio-app-1` pada port 8094, dengan URL dan token yang sama. Sandbox-nya ada di `~/apps/shorts-studio/data/mcp-sandbox/`. Isi request/response MCP dicatat di `data/logs/mcp-debug.log`.

## Yang sudah jalan (spike)

- Spike server `apps/server/cmd/spike`. Jalan sebagai unit transient `systemd --user` dengan nama `shorts-studio-spike`, di `127.0.0.1:8094`. Data sandbox ada di `.spike-data/` (bukan `~/Contents`).
- Tunnel Cloudflare terpisah `shorts-studio` (id `9df79f9a-efd4-40b4-9a31-504a3877e3c2`):
  - config: `~/.cloudflared/shorts-studio.yml`
  - unit: `~/.config/systemd/user/cloudflared-shorts-studio.service`
  - CNAME `studio.arunoir.space` mengarah ke tunnel ini. `/internal/*` diblok langsung di ingress (404).
  - Tunnel findbugs tidak diubah.
- Cara masuk MCP (streamable HTTP):
  1. `https://studio.arunoir.space/mcp` dengan header `Authorization: Bearer <SPIKE_TOKEN>`
  2. `https://studio.arunoir.space/mcp/<SPIKE_TOKEN>`, buat client yang cuma punya opsi "tanpa auth"
- Tool: `ping`, `list_episodes`, `create_episode`, `save_handoff_file`, `save_image` (base64), `request_upload_link` (+ `PUT /upload/{id}`).
- Lokal terverifikasi:
  - tanpa token → 401
  - Host asing → 403
  - storyboard EP018 2 MB lewat `save_image` base64 → tersimpan utuh
- Publik terverifikasi: `initialize` lewat tunnel berhasil.

## Gotcha

- `cloudflared tunnel route dns` ikut membaca `~/.cloudflared/config.yml` (tunnel findbugs). Wajib pakai `--config ~/.cloudflared/shorts-studio.yml ... --overwrite-dns <tunnel-id>`.
- go-sdk v1.9.1 menolak Host non-localhost kalau request masuk lewat loopback. Solusinya `DisableLocalhostProtection: true` + allowlist Host sendiri (`allowHosts`).

- Client OpenAI (`openai-mcp/1.0.0 (Codex)`) pakai protokol MCP **2026-07-28**. Di go-sdk v1.9.1, protokol ini cuma diterima kalau `StreamableHTTPOptions{Stateless: true}`. Tanpa itu, client berhenti setelah request pertama dan aplikasi bilang "The server couldn't complete MCP setup". Sudah diuji end-to-end dengan `cmd/probe` (client SDK, protokol 2026-07-28) lewat URL publik. Protokol lama (2025-06-18) tetap jalan.

## Codex CLI 0.173 (buat worker)

- `codex exec --json -C <repo-kerja> -s workspace-write --add-dir <folder-episode> -o <last-message-file> --output-schema <schema.json> "<prompt>"`
- `--output-schema` bisa memaksa pesan akhir berbentuk JSON `STUDIO_STATUS`, jadi nggak perlu file terpisah.
- `codex exec resume <session-id>` bisa dipakai buat revisi, supaya Codex melanjutkan konteks produksi sebelumnya.
- `--approve-for-me` mengarahkan approval ke review otomatis. Perlu diputuskan: dipakai, atau berhenti dengan `needs_approval`.

## Belum terjawab (butuh tes dari aplikasi ChatGPT/Codex lo)

1. Form "Add custom MCP server" menyediakan auth apa saja?
2. Tool bisa dipanggil dari **chat kreatif** di project Randomly Logical, atau cuma dari Codex? (dilihat dari `client` di `events.log`)
3. Gambar hasil generate bisa dikirim lewat `save_image` (base64) atau `request_upload_link`?
