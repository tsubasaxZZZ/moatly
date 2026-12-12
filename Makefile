# moatly の開発用の Makefile。`make help` で一覧を出す。
# 結合テスト（integration）は Podman（MOATLY_RUNTIME=docker なら Docker）が要る。テストは tests/integration/（Go と testscript）。
# 詳しくは README の Development の節。

GO      ?= go
# GoReleaser runs through go run (pinned version), so it is not installed on the machine.
GORELEASER ?= $(GO) run github.com/goreleaser/goreleaser/v2@v2.20.4
BIN     := bin/moatly
SOURCES := $(shell find cmd internal containers -type f) go.mod go.sum
# The integration tests build moatly themselves. -v shows each item and how long each section took.
INTEGRATION = $(GO) test -tags integration -count=1 -timeout 60m -v ./tests/integration/

.DEFAULT_GOAL := build
.PHONY: build test vet test-install check release-check release-snapshot integration integration-docker test-net test-agent test-workdir test-mcp test-oauth test-tls test-otel all clean help

build: $(BIN) ## Build bin/moatly

$(BIN): $(SOURCES)
	$(GO) build -o $(BIN) ./cmd/moatly

test: ## Run the Go unit tests
	$(GO) test ./...

vet: ## Run go vet (also on the integration tests, which it does not run)
	$(GO) vet ./...
	$(GO) vet -tags integration ./...

test-install: ## Test install.sh against a fake release (no network), and scripts/ci-image.sh
	tests/install.sh
	tests/ci-image.sh

check: vet test test-install ## Run go vet, the unit tests and the install.sh test

release-check: ## Check .goreleaser.yaml
	$(GORELEASER) check

release-snapshot: ## Build the release archives into bin/dist without publishing
	$(GORELEASER) release --snapshot --clean

integration: ## Run all integration tests (Podman, or the runtime in MOATLY_RUNTIME)
	$(INTEGRATION) -run '^TestIntegration$$'

integration-docker: ## Run all integration tests with Docker
	MOATLY_RUNTIME=docker $(MAKE) integration

test-net: ## Integration test: what the agent can and cannot reach
	$(INTEGRATION) -run '^TestIntegration$$/^net$$'

test-agent: ## Integration test: the agent's container (tools, permissions, image)
	$(INTEGRATION) -run '^TestIntegration$$/^agent$$'

test-workdir: ## Integration test: work folder, history, agent config, API key
	$(INTEGRATION) -run '^TestIntegration$$/^workdir$$'

test-mcp: ## Integration test: outside MCP servers through the relay (no auth, fixed token)
	$(INTEGRATION) -run '^TestIntegration$$/^mcp$$'

test-oauth: ## Integration test: MCP OAuth sign-in and token renewal
	$(INTEGRATION) -run '^TestIntegration$$/^oauth$$'

test-tls: ## Integration test: LLM with a private CA or a self-signed certificate
	$(INTEGRATION) -run '^TestIntegration$$/^tls$$'

test-otel: ## Integration test: OpenTelemetry through the relay (path limits, credentials, goose's traces)
	$(INTEGRATION) -run '^TestIntegration$$/^otel$$'

all: check integration ## Run everything: vet, unit tests and integration tests

clean: ## Remove bin/
	rm -rf bin

help: ## Show this list
	@grep -hE '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-17s %s\n", $$1, $$2}'
