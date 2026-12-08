GO ?= go
BINS := apiserver fileserver webserver async-delete launcher healthprobe
BIN_DIR ?= bin
COMPOSE := docker compose -f docker/compose.go.yaml
GO_PACKAGES := ./cmd/... ./internal/... ./pkg/... ./test/...

.PHONY: all build test lint golangci-lint vet fmt fmt-check fix fix-check docker-build up down $(BINS)

all: fix-check fmt-check vet test build

build: $(BINS)

$(BINS):
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags="-s -w" -o $(BIN_DIR)/$@ ./cmd/$@

test:
	$(GO) test -race $(GO_PACKAGES)

vet:
	$(GO) vet $(GO_PACKAGES)

GOLANGCI_LINT_VERSION := v2.15.0

lint: fmt-check vet fix-check golangci-lint

golangci-lint:
	$(GO) run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run ./...

fmt:
	gofmt -w cmd internal pkg

fmt-check:
	@out=$$(gofmt -l cmd internal pkg); \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

fix:
	$(GO) fix $(GO_PACKAGES)

fix-check:
	$(GO) fix -diff $(GO_PACKAGES)

docker-build:
	$(COMPOSE) build

up:
	$(COMPOSE) up -d --build

down:
	$(COMPOSE) down
