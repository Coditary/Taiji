.PHONY: build proto tidy test test-cover vet ci mutate mutate-dry mutate-module mutate-diff taiji-tools globwalk

TAIJI_TOOLS_BIN := taiji-tools/target/release/taiji-tools
GLOBWALK_BIN := globwalk/target/release/taiji-globwalk

taiji-tools:
	CARGO_TARGET_DIR=$(CURDIR)/taiji-tools/target cargo build --release --manifest-path taiji-tools/Cargo.toml

# Legacy alias (superseded by taiji-tools glob).
globwalk: taiji-tools

build: taiji-tools
	GOTOOLCHAIN=$${GOTOOLCHAIN:-auto} go build -o bin/taiji ./cmd/taiji
	cp -f $(TAIJI_TOOLS_BIN) bin/taiji-tools

proto:
	buf generate

tidy:
	go mod tidy

test:
	go test ./...

# Unit tests are everything except the integration package and TestIntegration*.
test-unit:
	go test $$(go list ./... | grep -v '/internal/integration$$') -count=1 -skip 'TestIntegration'

# Integration tests use the in-process runtime. The dummy provider is the mock.
test-integration:
	go test ./internal/integration/ -count=1
	go test ./internal/memory/ -count=1 -run 'TestIntegration'

# The dummy provider is the mock used by tests. Run its own cases explicitly.
test-mocks:
	go test ./internal/provider/ -count=1 -run 'Dummy'

vet:
	go vet ./...

# fmt and the 80% coverage gate stay separate: gofmt still reports existing
# files, and internal/... is below COVER_MIN. make test-cover checks that gate.
# No Go fuzz targets exist in this module.
ci: vet test-unit test-integration test-mocks

COVER_MIN ?= 80
COVER_PKGS ?= ./internal/...

test-cover:
	chmod +x ./scripts/check_go_coverage.sh
	COVER_MIN=$(COVER_MIN) COVER_PKGS='$(COVER_PKGS)' ./scripts/check_go_coverage.sh

# Mutation testing (gremlins). Default: ./internal/provider (fast). Override: make mutate MUTATE_PKG=./internal/agent
MUTATE_PKG ?= ./internal/provider

mutate:
	./scripts/mutate.sh $(MUTATE_PKG)

mutate-dry:
	./scripts/mutate.sh --dry-run $(MUTATE_PKG)

mutate-module:
	./scripts/mutate.sh --module

mutate-diff:
	./scripts/mutate.sh --diff
