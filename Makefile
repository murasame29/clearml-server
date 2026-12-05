GO ?= go
BINS := apiserver fileserver webserver async-delete healthprobe
BIN_DIR ?= bin
COMPOSE := docker compose -f docker/compose.go.yaml

.PHONY: all build test lint vet fmt fmt-check fix fix-check docker-build up down $(BINS)

all: fix-check fmt-check vet test build

build: $(BINS)

$(BINS):
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags="-s -w" -o $(BIN_DIR)/$@ ./cmd/$@

test:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

lint: fmt-check vet fix-check

fmt:
	gofmt -w cmd internal pkg

fmt-check:
	@out=$$(gofmt -l cmd internal pkg); \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

fix:
	$(GO) fix ./...

fix-check:
	$(GO) fix -diff ./...

docker-build:
	$(COMPOSE) build

up:
	$(COMPOSE) up -d --build

down:
	$(COMPOSE) down
