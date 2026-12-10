# Local entry points for the network system application. CI runs `lint`,
# `test`, `cover` and `integration`, mirroring these targets one to one;
# nothing here pushes or publishes: the repository is the delivery.
#
# The product is a Go module: the page declaration, the item readings, the
# endpoint action surface and the browser-local acknowledgement, plus the
# packaged artifact kos-sdk produces.

SHELL := /bin/sh
GO ?= go

# COVERAGE_MIN is the statement rate the unit suite must reach. COVERAGE_FILE is
# the profile the gate reads; the denominator is every statement of the
# production package, zero-hit files included.
COVERAGE_MIN ?= 80
COVERAGE_FILE ?= coverage.out

# The install/uninstall/reinstall proof needs a real API server; the pinned
# envtest release supplies it. It is a separate entry point, not part of the
# unit suite or its coverage gate: installing the packaged bytes is only
# observable against a control plane.
ENVTEST_K8S_VERSION ?= 1.37.0
ENVTEST_ASSETS ?= $(CURDIR)/bin/envtest
ENVTEST_ARCHIVE := envtest-v$(ENVTEST_K8S_VERSION)-$(shell $(GO) env GOOS)-$(shell $(GO) env GOARCH).tar.gz
ENVTEST_URL := https://github.com/kubernetes-sigs/controller-tools/releases/download/envtest-v$(ENVTEST_K8S_VERSION)/$(ENVTEST_ARCHIVE)
ENVTEST_STAMP := $(ENVTEST_ASSETS)/.version
ENVTEST_BINARIES := kube-apiserver etcd
# The release publishes one sha512 sidecar per archive; hosts without coreutils
# can pass SHA512SUM="shasum -a 512".
SHA512SUM ?= sha512sum

.PHONY: all build verify fmt-check vet lint test cover cover-negative integration acceptance envtest-version envtest-assets clean

all: verify test

build:
	$(GO) build ./...

# verify is the compatibility entry the default `all` target and callers use:
# it runs both source checks, so `make` cannot report success without them.
verify: fmt-check vet

# fmt-check fails on any file gofmt would rewrite, so a stale format cannot hide
# behind a passing test run.
fmt-check:
	@unformatted=$$(gofmt -l $$(git ls-files '*.go')); \
	if [ -n "$$unformatted" ]; then \
		echo "gofmt required for:"; echo "$$unformatted"; exit 1; \
	fi

vet:
	$(GO) vet ./...

lint: verify

# test runs the pure unit suite: the product reads a fake cluster and a fixed
# resolver, so neither a control plane, a device nor a network is needed.
test:
	$(GO) test ./pkg/... -count=1 -v

# cover runs the production unit suite and fails when the statement rate is
# below COVERAGE_MIN. The comparison happens on the raw counts, so a value
# rounding up to the threshold cannot pass, and a zero denominator fails.
cover:
	$(GO) test ./pkg/... -count=1 -covermode=count -coverprofile=$(COVERAGE_FILE)
	@total=$$(awk 'NR>1 {t+=$$2} END {print t+0}' $(COVERAGE_FILE)); \
	covered=$$(awk 'NR>1 && $$3>0 {c+=$$2} END {print c+0}' $(COVERAGE_FILE)); \
	pct=$$(awk -v c=$$covered -v t=$$total 'BEGIN {printf "%.2f", (t ? 100*c/t : 0)}'); \
	echo "coverage: $$covered/$$total statements = $$pct% (threshold $(COVERAGE_MIN)%)"; \
	awk -v c=$$covered -v t=$$total -v min=$(COVERAGE_MIN) \
		'BEGIN {exit !(t > 0 && 100*c/t >= min)}' || \
		{ echo "coverage below $(COVERAGE_MIN)%"; exit 1; }

# cover-negative proves the gate itself rejects a measured rate below the
# threshold: an impossible threshold must make the same cover target fail with
# its own diagnostic. A compile error, a failing test or an unreadable profile
# must fail this check instead of counting as a threshold rejection. CI runs it
# on every head, so the failing path has an accessible execution record.
cover-negative:
	@log=$$(mktemp); \
	trap 'rm -f "$$log"' EXIT; \
	status=0; \
	$(MAKE) --no-print-directory cover COVERAGE_MIN=100 >"$$log" 2>&1 || status=$$?; \
	cat "$$log"; \
	if [ "$$status" -eq 0 ]; then \
		echo "the coverage gate accepted a threshold above the measured coverage"; exit 1; \
	fi; \
	if ! awk '/^coverage: [0-9]+\/[0-9]+ statements = / { split($$2, counts, "/"); if (counts[2] + 0 > 0 && counts[1] + 0 < counts[2] + 0) measured = 1 } END { exit !measured }' "$$log"; then \
		echo "the coverage gate failed without a measured below-threshold rate"; exit 1; \
	fi; \
	if ! grep -q "coverage below 100%" "$$log"; then \
		echo "the coverage gate did not report the below-threshold diagnostic"; exit 1; \
	fi; \
	echo "the coverage gate rejected a measured rate below the threshold"

# integration proves the retained independent entries against a real API
# server. It is external to the unit coverage gate.
integration: envtest-assets
	KUBEBUILDER_ASSETS="$(ENVTEST_ASSETS)" $(GO) test ./tests/integration/... -count=1 -v

# acceptance runs the legacy suite restored until the mapping is confirmed.
# The cleanup that removes it happens only after that confirmation, separately.
# Every package starts its own envtest control plane, and starting all thirteen
# at once times out here, so the packages run one at a time.
acceptance: envtest-assets
	KUBEBUILDER_ASSETS="$(ENVTEST_ASSETS)" $(GO) test ./tests/acceptance/... -count=1 -v -p 1

# envtest-version is the only place the pinned control-plane version is written
# down: CI reads it for the cache key, so the two cannot drift apart.
envtest-version:
	@echo $(ENVTEST_K8S_VERSION)

# envtest-assets unpacks the pinned control plane only after the published
# sha512 matches. The stamp is written last, and only once both binaries are
# executable: a failed unpack leaves no ready marker, so the next run re-downloads.
envtest-assets:
	@set -e; \
	has_binaries() { \
		for b in $(ENVTEST_BINARIES); do [ -x "$(ENVTEST_ASSETS)/$$b" ] || return 1; done; \
	}; \
	if [ "$$(cat "$(ENVTEST_STAMP)" 2>/dev/null)" = "$(ENVTEST_K8S_VERSION)" ] && has_binaries; then \
		exit 0; \
	fi; \
	echo "downloading $(ENVTEST_URL)"; \
	tmp=$$(mktemp -d); \
	trap 'rm -rf "$$tmp"' EXIT; \
	curl -fsSL "$(ENVTEST_URL)" -o "$$tmp/$(ENVTEST_ARCHIVE)"; \
	curl -fsSL "$(ENVTEST_URL).sha512" -o "$$tmp/$(ENVTEST_ARCHIVE).sha512"; \
	want=$$(cut -d' ' -f1 "$$tmp/$(ENVTEST_ARCHIVE).sha512"); \
	got=$$($(SHA512SUM) "$$tmp/$(ENVTEST_ARCHIVE)" | cut -d' ' -f1); \
	if [ -z "$$want" ] || [ "$$want" != "$$got" ]; then \
		echo "sha512 mismatch for $(ENVTEST_ARCHIVE)" >&2; \
		exit 1; \
	fi; \
	rm -rf "$(ENVTEST_ASSETS)"; \
	mkdir -p "$(ENVTEST_ASSETS)"; \
	tar -xzf "$$tmp/$(ENVTEST_ARCHIVE)" -C "$(ENVTEST_ASSETS)" --strip-components=2 "controller-tools/envtest"; \
	if ! has_binaries; then \
		echo "envtest assets incomplete: $(ENVTEST_BINARIES) must be executable under $(ENVTEST_ASSETS)" >&2; \
		exit 1; \
	fi; \
	printf '%s\n' "$(ENVTEST_K8S_VERSION)" > "$(ENVTEST_STAMP)"

clean:
	$(GO) clean -testcache
	rm -f $(COVERAGE_FILE)
