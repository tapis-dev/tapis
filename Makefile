.PHONY: all build build-web build-go check-copy check-sdk test-fixtures bench test race vet check up clean

BINARY := bin/tapis
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
LDFLAGS := -s -w -X main.version=$(VERSION)

all: build

check-copy:
	cd web && pnpm check:copy && pnpm check:i18n && pnpm test

check-sdk:
	./web/node_modules/.bin/tsc -p sdk/typescript/tsconfig.json --noEmit
	./web/node_modules/.bin/tsc -p sdk/typescript/tsconfig.json
	node --test sdk/typescript/index.test.mjs
	node --test examples/integrations/xero-webhook/bridge.test.mjs
	python3 -m py_compile sdk/python/tapis_sdk.py
	python3 -m unittest discover -s sdk/python -p "test_*.py" -v

bench:
	go run ./benchmarks/cmd/bench

build-web:
	cd web && pnpm install --frozen-lockfile
	cd web && pnpm build
	rm -rf internal/webui/dist/*
	cp -R web/dist/* internal/webui/dist/
	touch internal/webui/dist/.gitkeep

build-go:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/tapis

build: build-web build-go

test-fixtures:
	@set -eu; \
	count=0; \
	for f in $$(find templates/fixtures -type f -name '*.json' | sort); do \
		./$(BINARY) test --fixture "$$f"; \
		count=$$((count + 1)); \
	done; \
	test "$$count" -gt 0 || { echo "no template fixtures found"; exit 1; }; \
	echo "All $$count template fixtures passed."

test:
	go test ./...

race:
	go test -race -count=1 ./...

vet:
	go vet ./...

check: check-copy check-sdk vet race

up: build
	./$(BINARY) up --pipeline examples/pipelines/supplier_invoices.yaml

clean:
	rm -rf bin/ data/ tapis.db tapis.db-shm tapis.db-wal web/dist/
