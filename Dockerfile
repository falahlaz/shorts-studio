# syntax=docker/dockerfile:1

FROM node:22-alpine AS web
WORKDIR /src/apps/web
COPY apps/web/package.json apps/web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY apps/web/ ./
RUN npm run build

FROM golang:1.26-alpine AS server
WORKDIR /src/apps/server
COPY apps/server/go.mod apps/server/go.sum ./
RUN go mod download
COPY apps/server/ ./
COPY --from=web /src/apps/web/dist ./internal/web/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/shorts-studio ./cmd/shorts-studio

FROM alpine:3.22
RUN apk add --no-cache ffmpeg tzdata ca-certificates wget
COPY --from=server /out/shorts-studio /usr/local/bin/shorts-studio
ENV STUDIO_ADDR=0.0.0.0:8080 \
    STUDIO_DATA_DIR=/data \
    STUDIO_CONTENT_ROOT=/content \
    TZ=Asia/Jakarta
# Run as the host user (falahlaz, 1000) so files written into ~/Contents stay theirs.
USER 1000:1000
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=5 CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1
ENTRYPOINT ["shorts-studio"]
CMD ["serve"]
