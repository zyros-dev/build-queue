# One entry point for building and checking. `make check` is what CI runs.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
GOLANGCI := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0

.PHONY: build web go check check-go check-web test fmt dev

build: web go            ## build the page, then the single bq binary

web:                     ## build the web page into web/dist (embedded in the binary)
	cd web && pnpm install --frozen-lockfile && pnpm build

go:
	go build -ldflags "-X main.version=$(VERSION)" -o bin/bq ./cmd/bq

check: check-go check-web ## everything CI checks

check-go:
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed on:"; gofmt -l .; exit 1)
	go vet ./...
	$(GOLANGCI) run
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...
	go test -race ./...

check-web:
	cd web && pnpm install --frozen-lockfile && pnpm check && pnpm test

test:
	go test -race ./...
	cd web && pnpm test

fmt:
	gofmt -w .
	cd web && pnpm format

dev:                     ## run the page with live reload against a local `bq server`
	cd web && pnpm dev
