# Public Interactive Sandbox Image for Tapis (zero API keys, zero external egress, hourly auto-reset)
# Build from the repository root:
#   docker build -f examples/demo-sandbox/Dockerfile -t tapis-demo-sandbox .

FROM node:22-alpine AS web-builder
WORKDIR /src/web
RUN corepack enable && corepack prepare pnpm@10 --activate
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml* ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

FROM golang:1.26-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . ./
RUN rm -rf ./internal/webui/dist/*
COPY --from=web-builder /src/web/dist/ ./internal/webui/dist/
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X main.version=demo-sandbox" -o /out/tapis ./cmd/tapis

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
 && adduser -D -u 10001 tapis \
 && mkdir -p /data /app/demo-pipelines \
 && ln -s /data /app/data \
 && chown -R tapis:tapis /data /app
WORKDIR /app
COPY --from=go-builder /out/tapis /usr/local/bin/tapis
COPY LICENSE NOTICE /licenses/
COPY examples/demo-sandbox/pipelines/ /app/demo-pipelines/
COPY examples/demo-sandbox/demo-entrypoint.sh /usr/local/bin/demo-entrypoint.sh
RUN chmod +x /usr/local/bin/demo-entrypoint.sh

USER tapis
EXPOSE 8080
ENV PORT=8080
ENV DEMO_RESET_INTERVAL_SECONDS=3600

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- "http://127.0.0.1:${PORT}/api/v1/health" >/dev/null 2>&1 || exit 1

ENTRYPOINT ["/usr/local/bin/demo-entrypoint.sh"]
