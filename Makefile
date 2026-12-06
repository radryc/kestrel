BINARY      ?= kestrel
VERSION     ?= dev
COMMIT      := $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_TIME  := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
MODULE      := github.com/radryc/kestrel
LDFLAGS     := -s -w \
	-X $(MODULE)/internal/buildinfo.Version=$(VERSION) \
	-X $(MODULE)/internal/buildinfo.Commit=$(COMMIT) \
	-X $(MODULE)/internal/buildinfo.BuildTime=$(BUILD_TIME)

.DEFAULT_GOAL := build

.PHONY: all help web build run test lint fmt vet docker clean validate-partition coverage

all: build

help:
	@echo "Kestrel targets:"
	@echo "  make web     Build the React app into internal/web/dist"
	@echo "  make build   Build the UI and the Go binary at bin/$(BINARY)"
	@echo "  make run     Run the server from source (dev auth, local ledger)"
	@echo "  make test    Run Go tests"
	@echo "  make coverage  Run tests with the 90% Tier A coverage gate"
	@echo "  make lint    Run go vet"
	@echo "  make validate-partition  Validate the Guardian partition bundle"
	@echo "  make docker  Build the container image"
	@echo "  make clean   Remove build output"

web:
	cd web && npm install --no-audit --no-fund && npm run build

build: web
	CGO_ENABLED=0 go build -trimpath \
		-ldflags "$(LDFLAGS)" \
		-o bin/$(BINARY) ./cmd/kestrel

run:
	KESTREL_LEDGER_DIR=./ledger go run ./cmd/kestrel

test:
	go test ./...

coverage:
	go test ./... -coverpkg=./... -covermode=atomic -coverprofile=coverage.out
	python3 scripts/coverage_gate.py --profile coverage.out

lint: vet

vet:
	go vet ./...

fmt:
	gofmt -w cmd internal

docker:
	docker build -t $(BINARY):$(VERSION) .

validate-partition:
	guardianctl partition validate-local --root guardian/partitions

clean:
	rm -rf bin
