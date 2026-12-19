BINARY := lid-awake
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo v0.1.0-dev)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_DATE ?= $(shell date -u +%Y-%m-%d)
LDFLAGS := -X git.epurs.com/multica_agents/lid-awake/internal/version.Version=$(VERSION) \
           -X git.epurs.com/multica_agents/lid-awake/internal/version.Commit=$(COMMIT) \
           -X git.epurs.com/multica_agents/lid-awake/internal/version.BuildDate=$(BUILD_DATE)

.PHONY: build test test-race test-integration vet clean

build:
	go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/lid-awake

test:
	go test -v ./...

test-race:
	go test -race ./...

test-integration:
	go test -v -tags=integration ./...

vet:
	go vet ./...

clean:
	rm -rf bin
