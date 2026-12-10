# Stage 1: Build embedded React review workbench
FROM node:22-alpine AS web-builder
RUN corepack enable && corepack prepare pnpm@10 --activate
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml* web/pnpm-workspace.yaml* ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

# Stage 2: Build static zero-CGO Go binary
FROM golang:1.26-alpine AS go-builder
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . ./
RUN rm -rf ./internal/webui/dist/*
COPY --from=web-builder /src/web/dist ./internal/webui/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/tapis ./cmd/tapis

# Stage 3: Minimal non-root runtime image
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata poppler-utils \
    && adduser -D -u 10001 tapis \
    && mkdir -p /data /app/examples/pipelines \
    && ln -s /data /app/data \
    && chown -R tapis:tapis /data /app

COPY --from=go-builder /out/tapis /usr/local/bin/tapis
COPY LICENSE NOTICE /licenses/
COPY --chown=tapis:tapis examples/pipelines /app/examples/pipelines

USER tapis
WORKDIR /app
VOLUME ["/data"]
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/api/v1/health >/dev/null 2>&1 || exit 1

ENTRYPOINT ["tapis"]
CMD ["up", "--addr", ":8080", "--db", "/data/tapis.db", "--data-dir", "/data"]
