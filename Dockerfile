# Stage 1: Build embedded React review workbench
FROM node:22-alpine AS web-builder
RUN corepack enable && corepack prepare pnpm@latest --activate
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml* web/pnpm-workspace.yaml* ./
RUN pnpm install
COPY web/ ./
RUN pnpm build

# Stage 2: Build static zero-CGO Go binary
FROM golang:1.26-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . ./
COPY --from=web-builder /src/web/dist ./internal/webui/dist
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags "-s -w" -o /out/tapis ./cmd/tapis

# Stage 3: Minimal runtime image
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata poppler-utils && adduser -D -u 10001 tapis
USER tapis
WORKDIR /app
COPY --from=go-builder /out/tapis /usr/local/bin/tapis
COPY examples/pipelines /app/examples/pipelines
EXPOSE 8080
ENTRYPOINT ["tapis"]
CMD ["up", "--addr", ":8080", "--db", "/data/tapis.db", "--data-dir", "/data", "--pipeline", "/app/examples/pipelines/supplier_invoices.yaml"]
