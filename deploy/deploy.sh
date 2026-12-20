#!/usr/bin/env bash
# Runs on arunoir (CI pipes it over SSH): build the image for one commit from a
# deploy-only checkout, restart the app, and update the Codex worker when it
# changed and no job is running. Usage: deploy.sh <commit sha>
set -euo pipefail
SHA=${1:?commit sha}
APP_DIR=$HOME/apps/shorts-studio
SRC=$APP_DIR/src
export XDG_RUNTIME_DIR=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}

if [ ! -d "$SRC/.git" ]; then
  git clone -q https://github.com/falahlaz/shorts-studio.git "$SRC"
fi
cd "$SRC"
git fetch -q origin main
git reset -q --hard "$SHA"
VERSION=$(git rev-parse --short HEAD)

# Consistent DB copy before migrations run.
mkdir -p "$APP_DIR/data/backups"
python3 - "$APP_DIR/data/studio.db" "$APP_DIR/data/backups/pre-deploy-$VERSION.db" <<'PY'
import sqlite3, sys, os
if os.path.exists(sys.argv[1]):
    src = sqlite3.connect(sys.argv[1]); dst = sqlite3.connect(sys.argv[2])
    src.backup(dst); dst.close(); src.close()
PY
ls -1t "$APP_DIR"/data/backups/pre-deploy-*.db 2>/dev/null | tail -n +6 | xargs -r rm -f

make -s image VERSION="$VERSION"
cd "$APP_DIR"
docker compose up -d
for i in $(seq 1 30); do
  if curl -fs http://127.0.0.1:8094/healthz 2>/dev/null | grep -q "\"$VERSION\""; then ok=1; break; fi
  sleep 2
done
[ "${ok:-}" = 1 ] || { echo "app did not become healthy on $VERSION"; docker compose logs --tail 50 app; exit 1; }
echo "app healthy on $VERSION"

# Worker: rebuild, and swap only if the binary changed and Codex is idle
# (restarting the worker would kill a running job).
cd "$SRC/apps/server"
CGO_ENABLED=0 go build -trimpath -o /tmp/shorts-studio-worker.new ./cmd/worker
if cmp -s /tmp/shorts-studio-worker.new "$APP_DIR/bin/shorts-studio-worker"; then
  echo "worker unchanged"
else
  running=$(python3 -c "import sqlite3;print(sqlite3.connect('file:$APP_DIR/data/studio.db?mode=ro',uri=True).execute(\"SELECT COUNT(*) FROM jobs WHERE status='running'\").fetchone()[0])")
  if [ "$running" != 0 ]; then
    echo "WARNING: worker changed but a Codex job is running; run 'make worker' later"
  else
    install -D -m 755 /tmp/shorts-studio-worker.new "$APP_DIR/bin/shorts-studio-worker"
    install -D -m 644 "$SRC/deploy/shorts-studio-worker.service" "$HOME/.config/systemd/user/shorts-studio-worker.service"
    systemctl --user daemon-reload
    systemctl --user restart shorts-studio-worker
    echo "worker updated"
  fi
fi
rm -f /tmp/shorts-studio-worker.new
docker image prune -f >/dev/null
