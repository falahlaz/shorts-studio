VERSION ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
IMAGE   ?= falahlaz/shorts-studio:main
APP_DIR ?= $(HOME)/apps/shorts-studio

.PHONY: test web build image deploy logs user worker

test:
	cd apps/server && go vet ./... && go test ./...
	cd apps/web && npm run build

web:
	cd apps/web && npm run build
	rm -rf apps/server/internal/web/dist/assets && cp -r apps/web/dist/. apps/server/internal/web/dist/

build: web
	cd apps/server && CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$(VERSION)" -o ../../bin/shorts-studio ./cmd/shorts-studio

image:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE) .

# Local deploy on arunoir (CI does the same over SSH).
deploy: image
	cd $(APP_DIR) && docker compose up -d && sleep 3 && curl -fsS http://127.0.0.1:8094/healthz

logs:
	cd $(APP_DIR) && docker compose logs -f --tail 100

# make user U=evira N=Evira R=publisher   (prompts for the password)
user:
	cd $(APP_DIR) && docker compose exec -T app shorts-studio user create --username $(U) --name "$(N)" --role $(R)

# Build and (re)start the host Codex worker (systemd user unit).
worker:
	cd apps/server && CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$(VERSION)" -o $(APP_DIR)/bin/shorts-studio-worker ./cmd/worker
	mkdir -p $(HOME)/.config/systemd/user && cp deploy/shorts-studio-worker.service $(HOME)/.config/systemd/user/
	systemctl --user daemon-reload && systemctl --user enable shorts-studio-worker && systemctl --user restart shorts-studio-worker
