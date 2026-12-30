VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
DATE ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)

.PHONY: build install clean test test-ssh-e2e test-ssh-harness test-openbao-policy test-all release-snapshot engine-protocol

build:
	@echo "Building kube-dc $(VERSION)..."
	go build -ldflags "$(LDFLAGS)" -o kube-dc ./cmd/kube-dc

install: build
	@echo "Installing to /usr/local/bin..."
	sudo cp kube-dc /usr/local/bin/

clean:
	rm -f kube-dc
	rm -rf dist/

test:
	go test -v ./...

# SSH end-to-end specs for the git adapter. They are env-gated, so a
# plain `make test` SKIPS them silently -- which is why the credential
# regressions they cover (agent vs key-file fallback, fetch-vs-push auth,
# userless URLs) went unproven for so long. This target stands up the
# throwaway sshd and runs the whole credential matrix: agent-only,
# key-file-only, wrong-key agent + key file, empty agent + key file.
# Requires sshd, ssh-agent and git on the host.
test-ssh-e2e: test-ssh-harness
	../hack/ssh-e2e-harness.sh matrix

# Adversarial checks on the harness's own teardown safety. Fast, needs no
# network, and guards the guardrails: a harness that reports a clean
# teardown while leaking a process makes every other gate untrustworthy.
test-ssh-harness:
	../hack/ssh-e2e-harness.sh selftest

# Regenerate the engine protocol's JSON Schema and TypeScript from its Go types
# (internal/engine/protocol). `make test` fails while they are out of date.
engine-protocol:
	KUBE_DC_UPDATE_ENGINE_PROTOCOL=1 go test ./internal/engine/protocol/schemagen -run TestGeneratedFilesAreCurrent -count=1

# The controller policy's effective capabilities in a real OpenBao dev server
# (internal/bootstrap/openbao/policy_vmssh_test.go): OpenBao applies only the
# most specific matching rule, so a new exact path can take rights away from
# a glob. A plain `make test` skips it without a bao binary; this target
# fails instead. Needs OpenBao 2.x as `bao` in PATH.
test-openbao-policy:
	@command -v bao >/dev/null 2>&1 || { echo "test-openbao-policy needs the OpenBao binary as bao in PATH (https://openbao.org/downloads)" >&2; exit 1; }
	KUBE_DC_REQUIRE_BAO=1 go test ./internal/bootstrap/openbao -run '^TestEmbeddedHCL_' -count=1

# Everything a change to this module should pass before review.
test-all: test test-ssh-e2e test-openbao-policy

# Build for all platforms locally (requires goreleaser)
release-snapshot:
	goreleaser check
	goreleaser release --snapshot --clean
	KUBE_DC_VERIFY_SNAPSHOT=1 go test -count=1 -run '^TestGoReleaser' ./internal/selfupdate

# Build for specific platform
build-linux-amd64:
	GOOS=linux GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/kube-dc-linux-amd64 ./cmd/kube-dc

build-linux-arm64:
	GOOS=linux GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/kube-dc-linux-arm64 ./cmd/kube-dc

build-darwin-amd64:
	GOOS=darwin GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/kube-dc-darwin-amd64 ./cmd/kube-dc

build-darwin-arm64:
	GOOS=darwin GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/kube-dc-darwin-arm64 ./cmd/kube-dc

build-windows-amd64:
	GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/kube-dc-windows-amd64.exe ./cmd/kube-dc

build-all: build-linux-amd64 build-linux-arm64 build-darwin-amd64 build-darwin-arm64 build-windows-amd64
	@echo "All binaries built in dist/"
