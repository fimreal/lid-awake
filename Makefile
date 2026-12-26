BINARY := lid-awake
MENUBAR_BINARY := lid-awake-menubar
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo v0.1.0-dev)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_DATE ?= $(shell date -u +%Y-%m-%d)
LDFLAGS := -X git.epurs.com/agentteams/lid-awake/internal/version.Version=$(VERSION) \
           -X git.epurs.com/agentteams/lid-awake/internal/version.Commit=$(COMMIT) \
           -X git.epurs.com/agentteams/lid-awake/internal/version.BuildDate=$(BUILD_DATE)

.PHONY: build build-menubar package-menubar-app test test-race test-integration vet clean

build:
	go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/lid-awake

build-menubar:
	go build -ldflags "$(LDFLAGS)" -o bin/$(MENUBAR_BINARY) ./cmd/lid-awake-menubar

package-menubar-app: build-menubar
	bash scripts/package-menubar-app.sh \
		--bin bin/$(MENUBAR_BINARY) \
		--version "$(VERSION)" \
		--out-app "dist/Lid Awake.app" \
		--out-zip "dist/LidAwake_$(VERSION)_darwin_arm64.zip"

test:
	go test -v ./...

test-race:
	go test -race ./...

test-integration:
	go test -v -tags=integration ./...

vet:
	go vet ./...

clean:
	rm -rf bin dist
