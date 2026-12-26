# Every check people, agents and CI run is a target here. `make help` lists
# them. Tools are pinned in tools/go.mod and run through `go tool`.
SHELL := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c
# GNU Make 3.81 (macOS) ignores .SHELLFLAGS; bash also reads its options from
# SHELLOPTS, so a pipe in a recipe fails with any of its commands there too
# (internal/checks tests it with the make on PATH).
export SHELLOPTS := pipefail
.DEFAULT_GOAL := help

TOOL := go tool -modfile=tools/go.mod
# golangci-lint has a module of its own: its dependencies clash with gitleaks'.
LINT := go tool -modfile=tools/lint/go.mod golangci-lint
VERSION ?= dev
NATIVE_ARCH := $(shell go env GOARCH)
ARCH ?= $(NATIVE_ARCH)
COMPOSE := deploy/compose/compose
STATE := deploy/compose/.state
# Node.js 25 and later ship without corepack. make corepack installs the one
# tools/corepack pins (by its integrity, and Dependabot keeps it current);
# make and what it runs find it first.
export PATH := $(CURDIR)/tools/corepack/node_modules/.bin:$(PATH)
# What runs pnpm depends on it: npm writes this file at each install, so a
# changed lockfile installs again.
COREPACK := tools/corepack/node_modules/.package-lock.json
# corepack reads the pnpm version from web/package.json, so it runs from there.
PNPM := cd web && corepack pnpm
# The design system comes from GitHub Packages. pnpm expands no variable in a
# repository's .npmrc credentials, so NODE_AUTH_TOKEN (CI, or
# `NODE_AUTH_TOKEN=$(gh auth token) make …`) reaches it through pnpm's
# environment configuration; without it the user's own pnpm config applies.
PNPM_AUTH := cd web && $(if $(NODE_AUTH_TOKEN),env "pnpm_config_//npm.pkg.github.com/:_authToken=$$NODE_AUTH_TOKEN") corepack pnpm
# The documentation site is a package of its own in docs/ (docs/.vitepress).
DOCS_PNPM := cd docs && corepack pnpm
# The largest the built documentation site may be, in KB (make docs-build):
# it ships in the web image, and markup repeated on every page (the frame,
# a sidebar) grows it by megabytes unnoticed. It is ~17.2 MB.
DOCS_BUDGET_KB := 23040

# Linters beyond rho-kit's set; on the command line because the kit's block
# owns linters.enable in .golangci.yml.
GOLANGCI_EXTRA := modernize,bodyclose,noctx,sloglint,usetesting,nolintlint,misspell,nestif,dupl,maintidx,cyclop,revive,lll

# Licenses a dependency may have: permissive or file-level, so it may ship
# in Aiyori's images under Aiyori's own license (LICENSE) with its notices.
ALLOWED_LICENSES := Apache-2.0,MIT,BSD-2-Clause,BSD-3-Clause,ISC,MPL-2.0,Unlicense,Zlib
# Modules go-licenses cannot classify, each checked by hand: Aiyori itself,
# under its own license (LICENSE), which is no dependency's; segmentio/asm
# (through the MCP SDK) is MIT No Attribution (MIT-0) at v1.2.1, which
# go-licenses does not recognise. Check again when it updates.
LICENSES_UNRECOGNISED := github.com/data-insights-ai/aiyori github.com/segmentio/asm

.PHONY: help
help: ## List the targets
	@grep -hE '^[a-z][a-z0-9-]*:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-18s %s\n", $$1, $$2}'

## Getting started

.PHONY: setup dev corepack
setup: ## Once after cloning: check the toolchain, install the web and docs dependencies and the commit hook
	@go version >/dev/null || { echo "setup: install Go; the go line in go.mod fetches the version it names" >&2; exit 1; }
	@node -e 'process.exit(+process.versions.node.split(".")[0] >= 26 ? 0 : 1)' || { echo "setup: Node.js 26 or newer is needed (.node-version)" >&2; exit 1; }
	@$(MAKE) --no-print-directory corepack
	@docker compose version >/dev/null 2>&1 || echo "setup: no Docker Compose; make lint test need none, make dev-up and the integration tests do"
	@$(MAKE) --no-print-directory web-install || { echo "setup: the design system comes from GitHub Packages: gh auth refresh -s read:packages, then NODE_AUTH_TOKEN=\$$(gh auth token) make setup (CONTRIBUTING.md, Setting up)" >&2; exit 1; }
	@$(MAKE) --no-print-directory docs-install hooks
	@echo "setup: done. make dev runs the web app on its mocks; make check while you work; make lint test before a commit."

corepack: $(COREPACK) ## Install the corepack that runs pnpm (tools/corepack): Node.js ships without it from 25

$(COREPACK): tools/corepack/package-lock.json
	@cd tools/corepack && npm ci --ignore-scripts --no-fund --no-audit --silent

dev: web-install ## The web app on its mocks, without a backend, with the documentation at /docs/
	$(PNPM) dev:mock

## Code generation

# Generated code: *.gen.go and *.gen.ts from api/openapi.yaml, and each
# module's postgres/gen from its migrations and queries (sqlc.yaml).
GENERATED := '*.gen.go' '*.gen.ts' 'internal/*/postgres/gen/' 'internal/modules/*/internal/postgres/gen/' 'web/public/llms.txt' 'api/openapi.yaml' 'api/surface/' 'sqlc.yaml' 'deploy/web/Caddyfile' 'deploy/compose/prometheus/rules.yml'

.PHONY: generate generate-go
generate: $(COREPACK) generate-go ## Regenerate code from api/openapi.yaml and the SQL queries
	$(PNPM) generate

# In this order: modgen writes sqlc.yaml, and the MCP and A2A generators
# compile the app, whose stores call the queries sqlc generates. modgen
# imports none of the app.
generate-go: ## Regenerate the Go server types and the sqlc stores
	go generate -run modgen ./internal/api
	$(TOOL) sqlc generate
	go generate ./...

# A generated file git does not know yet is as missing as a changed one.
.PHONY: check-generated check-generated-go
check-generated: generate ## Fail when generated code is not committed
check-generated-go: generate-go ## Fail when what Go generates is not committed (CI's Go job)
check-generated check-generated-go:
	@git diff --exit-code -- $(GENERATED) && new=$$(git ls-files --others --exclude-standard -- $(GENERATED)) && [ -z "$$new" ] || \
		{ echo "generated code is out of date: run make generate and commit it $$new" >&2; exit 1; }

## Checks for every change

.PHONY: lint
lint: lint-config lint-commits api-breaking go-lint deadcode web-lint docs-check k8s-lint actions-lint migrations-lint secrets vulns ## All static checks

.PHONY: lint-commits
lint-commits: ## Every commit since the last release tag is a Conventional Commit signed off by a CLA signer, Dependabot's dependency updates exempt (CONTRIBUTING.md)
	go run ./internal/changelog/cmd/changelog check

# The public surface's changes since the last release tag, oasdiff's JSON
# changelogs: the REST contract's, and the rest of the surface's (ADR
# 0033) as `changelog surface` writes it as OpenAPI at the tag and now
# from the contract's webhooks and x-endpoints and the snapshots of the
# MCP tools and the A2A card (api/surface/), so one diff engine and its
# rules judge both. `changelog base` names the tag (build/api/base.txt),
# the one the commit and version checks start from too; it fails in a
# shallow clone. Without a release tag (a new repository before its first
# release) there is nothing to compare: []. api/oasdiff-levels.txt lowers
# a value added to a response enum to WARN (clients tolerate values they
# do not know) and raises a removed optional field of an answer or
# payload to ERR (a client may read it), and keeps a field added to one
# at INFO (a client ignores what it does not know; ADR 0033).
REST_CHANGES := build/api/changes.json
SURFACE_CHANGES := build/api/surface-changes.json
API_CHANGES := $(REST_CHANGES),$(SURFACE_CHANGES)

.PHONY: api-changes api-breaking
api-changes:
	@mkdir -p build/api; \
	go run ./internal/changelog/cmd/changelog base >build/api/base.txt || exit 1; \
	if [ -z "$$(cat build/api/base.txt)" ]; then \
		echo "api-changes: no release tag vX.Y.Z in the history, so before the first release: no API compared"; \
		echo '[]' >$(REST_CHANGES); echo '[]' >$(SURFACE_CHANGES); exit 0; \
	fi; \
	git show "$$(cat build/api/base.txt):api/openapi.yaml" >build/api/base.yaml; \
	$(TOOL) oasdiff changelog build/api/base.yaml api/openapi.yaml --format json --severity-levels api/oasdiff-levels.txt >$(REST_CHANGES) || exit 1; \
	go run ./internal/changelog/cmd/changelog surface build/api/surface-base.json "$$(cat build/api/base.txt)" || exit 1; \
	go run ./internal/changelog/cmd/changelog surface build/api/surface.json || exit 1; \
	$(TOOL) oasdiff changelog build/api/surface-base.json build/api/surface.json --format json --severity-levels api/oasdiff-levels.txt >$(SURFACE_CHANGES)

api-breaking: api-changes ## A break of the last release's public surface (oasdiff ERR on REST, MCP tools, webhook and slash-command payloads, A2A, federation) has a breaking commit that changes api/; with VERSION=vX.Y.Z any break needs a new minor (0.x) or major (ADR 0033)
	go run ./internal/changelog/cmd/changelog api "$$(cat build/api/base.txt)" $(API_CHANGES) $(filter v%,$(VERSION))

.PHONY: lint-config
lint-config: ## The rho-kit block in .golangci.yml is the pinned one
	@digest=$$(sed -n '/^# rho-kit golangci.yml begin$$/,/^# rho-kit golangci.yml end$$/p' .golangci.yml | shasum -a 256 | cut -d' ' -f1); \
	test "$$digest" = "$$(cat .golangci.sha256)" || { echo ".golangci.yml: the rho-kit block differs from .golangci.sha256" >&2; exit 1; }

.PHONY: fmt
fmt: $(COREPACK) ## Format the Go and web code in place (golangci-lint run reports what this fixes)
	$(LINT) fmt ./...
	$(PNPM) format

.PHONY: go-lint
# --allow-parallel-runners: without it a second run (an agent in another
# worktree) fails at once on golangci-lint's lock; the analysis cache is
# Go's, safe for concurrent processes.
go-lint: ## golangci-lint with zero issues, formatting included; the integration tag adds files and takes none away
	$(LINT) config verify
	$(LINT) run --allow-parallel-runners --enable $(GOLANGCI_EXTRA) --build-tags integration ./...

.PHONY: deadcode
# -test counts what only a test calls as used: a fake or a test helper.
# Generated code (sqlc's gen/, the API's types) holds what its source
# declares, used or not.
deadcode: ## No function that nothing calls, not even a test
	@out=$$($(TOOL) deadcode -test -tags integration ./...) || exit 1; \
	out=$$(printf '%s\n' "$$out" | grep -Ev '(/gen/|\.gen\.go:)' || true); \
	test -z "$$out" || { printf '%s\n' "$$out" >&2; echo "no dead code (make deadcode): delete each function above that nothing calls, not even a test" >&2; exit 1; }

.PHONY: web-lint
web-lint: web-install ## Types, ESLint, unused code, copied code, folder boundaries, the design system's token lint and Prettier for the web app
	$(PNPM) typecheck
	$(PNPM) lint
	$(PNPM) lint:unused
	$(PNPM) lint:copies
	$(PNPM) lint:deps
	$(PNPM) lint:tokens
	$(PNPM) format:check

# The source's known vulnerabilities (docs/explanation/security.md,
# Supply chain): govulncheck reports those whose code Aiyori calls, and
# the Go database rates none, so each with a fix stops it; pnpm audit
# reads the web app's lockfile (--prod) and stops on one of severity high
# or above with a fix. dev/scan-exceptions.yaml holds the accepted ones
# until they expire.
SCAN_EXCEPTIONS := dev/scan-exceptions.yaml

.PHONY: vulns go-vulns web-vulns
vulns: go-vulns web-vulns ## No known vulnerability with a fix in the Go code Aiyori calls, the web app's production dependencies or the documentation site's

go-vulns:
	$(TOOL) govulncheck -format json ./... | go run ./internal/checks/cmd/vulns go $(SCAN_EXCEPTIONS)

# pnpm audit fails when it finds anything, so its report goes through a
# file; the command fails on one that is no report. The documentation
# site's dependencies are all development ones, and vitepress and Vue ship
# in every instance's /docs/, so all of them count. pnpm audit reads only
# the lockfiles: CI runs this in the web job, without the site installed.
web-vulns: $(COREPACK)
	@mkdir -p build/scan
	($(PNPM) audit --prod --json) >build/scan/web.json || true
	($(DOCS_PNPM) audit --json) >build/scan/docs.json || true
	go run ./internal/checks/cmd/vulns web $(SCAN_EXCEPTIONS) <build/scan/web.json
	go run ./internal/checks/cmd/vulns web $(SCAN_EXCEPTIONS) <build/scan/docs.json

.PHONY: actions-lint
# With GITHUB_TOKEN (CI's Go lint job) pinact also asks GitHub that each
# pinned commit is the one of the tag in its comment: a commit of the
# same repository's network that no release names (an imposter commit)
# passes the Dependabot exemption of the sign-off check (CONTRIBUTING.md),
# which cannot tell. Without a token, locally and offline, it checks only
# that every action is pinned.
actions-lint: ## Every action a workflow runs is pinned by its commit with its version in a comment, that version's commit where GITHUB_TOKEN is set (pinact)
	$(TOOL) pinact run --fix=false $(if $(GITHUB_TOKEN),--verify-comment,--no-api)

.PHONY: migrations-lint
migrations-lint: $(COREPACK) ## Every migration keeps its locks on tables that exist short (Squawk, .squawk.toml)
	@cd tools/squawk && corepack pnpm install --frozen-lockfile --silent
	tools/squawk/node_modules/.bin/squawk $$(git ls-files '*/migrations/*.sql')

.PHONY: secrets
secrets: ## No secret in the working tree or the history, and the API key rule fires
	$(TOOL) gitleaks git --no-banner --redact .
	$(TOOL) gitleaks dir --no-banner --redact .
	dev/gitleaks-rule.sh $(TOOL) gitleaks

.PHONY: licenses licenses-go licenses-web licenses-docs
licenses: licenses-go licenses-web licenses-docs ## Every Go and npm production dependency has a license that lets it ship in Aiyori; npm tools have an allowed one

licenses-go:
	$(TOOL) go-licenses check ./... --allowed_licenses=$(ALLOWED_LICENSES) $(addprefix --ignore ,$(LICENSES_UNRECOGNISED)) 2>&1 | { grep -v '^W' || true; }

licenses-web: web-install
	$(PNPM) licenses list --prod --json | node scripts/check-licenses.mjs --prod
	$(PNPM) licenses list --dev --json | node scripts/check-licenses.mjs --dev

# Every package of the site is a development dependency; those whose code
# reaches visitors (docs/.vitepress/shipping.ts) are held to the shipping
# licenses.
licenses-docs: docs-install
	$(DOCS_PNPM) licenses list --dev --json | node ../web/scripts/check-licenses.mjs --dev
	$(DOCS_PNPM) licenses list --dev --json | node .vitepress/shipping.ts | node ../web/scripts/check-licenses.mjs --prod

# THIRD_PARTY_LICENSES: the licenses and notices of the third-party code
# the images ship, built with them and never committed. The aiyori image
# carries it at /THIRD_PARTY_LICENSES, the web image at /docs/ (Dockerfiles).
# The Go modules of the linux binary come from go-licenses (its report,
# not the modules LICENSES_UNRECOGNISED names: Aiyori itself, and MIT-0,
# which asks for no notice), the web app's packages and the documentation
# site's shipped ones from pnpm's license data.
.PHONY: third-party-licenses
third-party-licenses: web-install docs-install ## Write build/THIRD_PARTY_LICENSES for the images
	@mkdir -p build
	@# Built for this machine, then run for the linux binary's packages.
	@go build -modfile=tools/go.mod -o build/tools/go-licenses github.com/google/go-licenses/v2
	@set -e; { printf 'Third-party software in Aiyori and its licenses\n\n'; \
	printf 'The Go standard library and runtime are in the aiyori binary under the BSD-3-Clause\nlicense of the Go Authors, whose text golang.org/x/sys below carries.\n\n'; \
	printf '%s\nThe aiyori binary\n%s\n' "$$(printf '=%.0s' {1..80})" "$$(printf '=%.0s' {1..80})"; \
	GOOS=linux GOARCH=amd64 build/tools/go-licenses report ./cmd/aiyori --template tools/third-party-licenses.tmpl \
		$(addprefix --ignore ,$(LICENSES_UNRECOGNISED)) 2>/dev/null; \
	(cd web && corepack pnpm licenses list --prod --json | node scripts/third-party-licenses.mjs 'The web app'); \
	(cd docs && corepack pnpm licenses list --dev --json | node .vitepress/shipping.ts \
		| node ../web/scripts/third-party-licenses.mjs 'The documentation site at /docs/'); \
	} >build/THIRD_PARTY_LICENSES.new
	@mv build/THIRD_PARTY_LICENSES.new build/THIRD_PARTY_LICENSES
	@echo "build/THIRD_PARTY_LICENSES: $$(grep -c '^License: ' build/THIRD_PARTY_LICENSES) components"

# COVER=<file> writes the Go tests' coverage profile there (the release
# gate reports it); a package counts what its own tests cover.
GO_COVER = $(if $(COVER),-coverprofile=$(COVER))

# A package's time limit only catches a hang: a test waits for events, so
# a busy machine makes it slower, never red (AGENTS.md, tests).
GO_HANG := 10m

# Packages whose whole-program analyses build only without -race
# (//go:build !race): the detector checks none of their code and makes
# them five times slower and three times larger, past a CI runner's memory.
# They run after the race suite, alone.
GO_NORACE := ./internal/app/auditing
# GO_NORACE_IN are those of them that PKG (default ./...) covers, written
# with or without ./ and /... (a pattern also covers its own directory).
go_pkg_norm = $(addprefix ./,$(patsubst ./%,%,$(1)))
GO_NORACE_IN = $(filter $(foreach p,$(call go_pkg_norm,$(or $(PKG),./...)),$(patsubst %/...,%/%,$p) $(patsubst %/...,%,$p)),$(GO_NORACE))

.PHONY: test
test: web-install ## Unit tests and repository checks (no Docker) [COVER=profile]
	go test -race -timeout $(GO_HANG) $(GO_COVER) ./...
	go test -timeout $(GO_HANG) $(GO_NORACE)
	$(PNPM) test

.PHONY: check test-go test-web e2e
check: web-install ## The quick loop: lint and unit tests of what changed against main (dev/check.sh); make lint test before a commit
	dev/check.sh

test-go: ## Go unit tests, all or one package: make test-go [PKG=./internal/chat/...] [RUN=TestName]
	go test -race -timeout $(GO_HANG) $(or $(PKG),./...) $(if $(RUN),-run '$(RUN)')
	$(if $(GO_NORACE_IN),go test -timeout $(GO_HANG) $(GO_NORACE_IN) $(if $(RUN),-run '$(RUN)'))

test-web: web-install ## Vitest of some files or folders: make test-web FILES=src/features/chat
	$(PNPM) exec vitest run $(FILES)

# Each fuzz target runs FUZZTIME on its own; the release gate runs them all.
# A failing input lands in its package's testdata/fuzz, where go test
# replays it from then on: fix the bug and commit the input with it.
FUZZTIME ?= 20s
.PHONY: fuzz
fuzz: ## Every fuzz target (parsers of outside input), FUZZTIME (20s) each: make fuzz [FUZZTIME=2m] [RUN=FuzzName]
	@grep -rl --include='*_test.go' '^func Fuzz' internal | sort | while read -r file; do \
		for target in $$(sed -n 's/^func \(Fuzz[A-Za-z0-9]*\)(.*/\1/p' "$$file"); do \
			case "$$target" in $(or $(RUN),*)) ;; *) continue ;; esac; \
			echo "fuzz: $$target ($$(dirname "$$file"))"; \
			go test -run '^$$' -fuzz "^$$target\$$" -fuzztime $(FUZZTIME) "./$$(dirname "$$file")" | grep -v '^fuzz: elapsed' || exit 1; \
		done; \
	done

# A free port of the system's choosing, so a spec runs beside another
# worktree's; the installable app's build only for pwa.spec.ts.
FREE_PORT = $(shell node -e "const s=require('net').createServer().listen(0,()=>{console.log(s.address().port);s.close()})")
.PHONY: e2e-browsers
# The browsers of the Playwright in the lockfile: an update of it needs
# its own browser builds, which this fetches once and skips after.
e2e-browsers: web-install ## Install the browsers the pinned Playwright drives (chromium for desktop and phone, webkit for iphone)
	$(PNPM) exec playwright install chromium webkit

e2e: e2e-browsers ## One browser spec while you debug it: make e2e SPEC=e2e/chat.spec.ts [PROJECT=phone] [REPEAT=3]
	@test -n "$(SPEC)" || { echo "usage: make e2e SPEC=e2e/<name>.spec.ts [PROJECT=chromium|phone|iphone] [REPEAT=3]" >&2; exit 2; }
	cd web && E2E_PORT=$(FREE_PORT) E2E_PWA_PORT=$(FREE_PORT) E2E_PWA=$(if $(findstring pwa,$(SPEC)),1,0) \
		E2E_POLICY_PORT=$(FREE_PORT) E2E_POLICY=$(if $(findstring policy,$(SPEC)),1,0) \
		corepack pnpm exec playwright test $(patsubst web/%,%,$(SPEC)) $(if $(PROJECT),--project $(PROJECT)) $(if $(REPEAT),--repeat-each $(REPEAT))

.PHONY: test-e2e
test-e2e: e2e-browsers ## Browser tests of the web app on its mocks (heavy: run batched)
	$(PNPM) e2e

.PHONY: web-sweep
web-sweep: e2e-browsers ## Screenshots of every screen at four widths, light and dark, in German, on the mocks seeded large, into web/screenshots for looking at (no comparison)
	$(PNPM) sweep

.PHONY: test-services-up test-services-down
test-services-up: ## Start two PostgreSQL clusters, Redis and S3 (SeaweedFS) on loopback for the integration tests
	@# PostgreSQL runs aiyori-postgres:dev: one built for another architecture
	@# only exits with "exec format error" in its log, which the wait hides.
	@arch=$$(docker image inspect -f '{{.Architecture}}' aiyori-postgres:dev 2>/dev/null || true); \
	if [ -n "$$arch" ] && [ "$$arch" != "$(NATIVE_ARCH)" ]; then \
		echo "test-services-up: aiyori-postgres:dev is built for $$arch, this machine runs $(NATIVE_ARCH): run make image" >&2; exit 1; \
	fi
	@# -p: a COMPOSE_PROJECT_NAME set for a second local stack would put the
	@# test services into that stack's project and replace its containers.
	docker compose -p aiyori-test -f dev/test-services.yaml up -d --wait

test-services-down: ## Stop the integration test services (their data is in memory) and what the outage test left
	docker compose -p aiyori-test -f dev/test-services.yaml down
	for project in $$(docker compose ls --all --quiet --filter name=aiyori-outage-); do docker compose -p "$$project" down --volumes; done

.PHONY: test-integration
test-integration: test-services-up ## Adapter tests against real PostgreSQL, Redis and S3 (heavy: run batched) [COVER=profile]
	go test -race -timeout 15m -tags integration $(GO_COVER) ./...

## Images and the local stack

.PHONY: web-install
web-install: $(COREPACK) ## Install the web app's dependencies from the lockfile
	$(PNPM_AUTH) install --frozen-lockfile --silent
	@# The mock worker lives in mock-public/, which Vite serves only in mock mode.
	$(PNPM) exec msw init mock-public --save=false >/dev/null

.PHONY: web-build
# The page shows the release it was built as and compares it with the
# server's (web/src/app/AppVersion.tsx).
web-build: export VITE_AIYORI_VERSION = $(VERSION)
web-build: web-install ## Build the web app into web/dist
	$(PNPM) build
	@test ! -e web/dist/mockServiceWorker.js || { echo "web/dist contains the mock worker" >&2; exit 1; }
	@# A source map would ship the source in the web image; the build writes none.
	@test -z "$$(find web/dist -name '*.map')" || { echo "web/dist contains source maps" >&2; exit 1; }
	@# The first load holds the shell and the sign-in check, within its gzip budget.
	@node web/scripts/first-load-budget.mjs

.PHONY: build
build: ## Build the binary for linux/$(ARCH)
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) go build -trimpath \
		-ldflags "-s -w -X main.version=$(VERSION)" -o build/linux-$(ARCH)/aiyori ./cmd/aiyori

# image_build: a build into the local store without the provenance
# attestation buildx adds by default. It carries the build's own times,
# so every rebuild got another image ID for the same content, and the
# release gate keys the integration tests' pass on the postgres image's
# ID (dev/release.sh). Releases get their provenance from the release
# workflow (ADR 0028), not from this build.
image_build = docker buildx build --load --provenance=false --platform linux/$(ARCH)

.PHONY: image
image: build web-build docs-build third-party-licenses postgres-image ## Build the aiyori, web and postgres images (ARCH=amd64 VERSION=vX.Y.Z for a host)
	$(image_build) --build-arg VERSION=$(VERSION) \
		$(call image_tags,aiyori) -f deploy/Dockerfile .
	$(image_build) $(call image_tags,aiyori-web) -f deploy/web/Dockerfile .

.PHONY: postgres-image
postgres-image: ## Build the aiyori-postgres image alone, which the integration tests run on
	$(image_build) $(call image_tags,aiyori-postgres) deploy/postgres

# image_tags: :dev, which the local stack and the test services run, only
# for this machine's architecture; an image for another one (a host's)
# would replace it with one this machine cannot start. A release VERSION
# also tags :VERSION, the name a host's .env gives the image.
image_tags = $(if $(filter $(ARCH),$(NATIVE_ARCH)),-t $(1):dev,-t $(1):dev-$(ARCH)) $(if $(filter-out dev,$(VERSION)),-t $(1):$(VERSION))

.PHONY: dev-secrets
dev-secrets: ## Create the local stack's secrets once
	deploy/compose/secrets.sh $(STATE)

.PHONY: dev-up
# The start of a deploy (deploy/compose/deploy.sh), so the local stack
# takes a new login or Redis rule as a host does.
dev-up: image ## Start the local stack and wait until it is healthy
	AIYORI_STATE=$(abspath $(STATE)) deploy/compose/deploy.sh start

# The command that prints Caddy's local CA, the address the calls go to
# and the promtool that asks Prometheus for its targets (empty: the one in
# the Compose service); k8s-smoke reads the CA from the web pod, calls the
# kind cluster and asks the prometheus pod.
SMOKE_CA ?= AIYORI_STATE=$(abspath $(STATE)) $(COMPOSE) exec -T web cat /data/caddy/pki/authorities/local/root.crt
SMOKE_URL ?= https://localhost:8443
SMOKE_PROMTOOL ?=

.PHONY: dev-smoke
dev-smoke: ## Call the API and the documentation through Caddy, trusting Caddy's local CA, and check every Prometheus target is up (deploy.sh smoke)
	@ca=$$(mktemp); trap 'rm -f "$$ca"' EXIT; \
	$(SMOKE_CA) >"$$ca"; \
	SMOKE_URL=$(SMOKE_URL) SMOKE_CA_FILE="$$ca" AIYORI_STATE=$(abspath $(STATE)) SMOKE_PROMTOOL="$(SMOKE_PROMTOOL)" deploy/compose/deploy.sh smoke

.PHONY: dev-ca
dev-ca: ## Save Caddy's local CA to $(STATE)/caddy-root.crt, for your browser to trust
	AIYORI_STATE=$(abspath $(STATE)) $(COMPOSE) exec -T web cat /data/caddy/pki/authorities/local/root.crt >$(STATE)/caddy-root.crt
	@echo "trust $(STATE)/caddy-root.crt in your browser or system (docs/tutorials/run-locally.md)"

.PHONY: dev-invite
dev-invite: ## Print a one-time invitation link: make dev-invite EMAIL=you@example.org [ROLE=admin]
	@test -n "$(EMAIL)" || { echo "usage: make dev-invite EMAIL=you@example.org [ROLE=admin]" >&2; exit 1; }
	@AIYORI_STATE=$(abspath $(STATE)) $(COMPOSE) run --rm --no-deps -T api invite -email "$(EMAIL)" -role "$(or $(ROLE),admin)"

.PHONY: load
# The admin is invited only while the state has none.
load: ## Load test of the local stack (make dev-up): make load ARGS="-mode ramp|soak -people 1000 -rate 20 -duration 1h"
	@AIYORI_STATE=$(abspath $(STATE)) $(COMPOSE) exec -T web cat /data/caddy/pki/authorities/local/root.crt >$(STATE)/caddy-root.crt
	@invite=$$(test -f $(STATE)/load.json || AIYORI_STATE=$(abspath $(STATE)) $(COMPOSE) run --rm --no-deps -T api invite -email load-admin@example.org -role admin); \
	AIYORI_STATE=$(abspath $(STATE)) go run ./internal/loadtest/cmd/aiyori-load -ca $(STATE)/caddy-root.crt -state $(STATE)/load.json -invite "$$invite" $(ARGS)

.PHONY: dev-down
dev-down: ## Stop the local stack, keep its data
	AIYORI_STATE=$(abspath $(STATE)) $(COMPOSE) down

.PHONY: dev-clean
dev-clean: ## Stop the local stack and delete its data, certificates and secrets
	AIYORI_STATE=$(abspath $(STATE)) $(COMPOSE) down --volumes
	@test -n "$(STATE)" && rm -rf "$(STATE)"

## Kubernetes (deploy/OPERATIONS.md, Kubernetes)

KUSTOMIZE := $(TOOL) kustomize build --load-restrictor LoadRestrictionsNone
# Every kustomization an operator applies; kubernetes_test.go renders the same.
K8S_BUILDS := deploy/kubernetes/base deploy/kubernetes/overlays/dev deploy/kubernetes/overlays/production deploy/kubernetes/overlays/instance deploy/kubernetes/overlays/instance/audit-prune deploy/kubernetes/overlays/instance/platform deploy/kubernetes/audit-prune \
	deploy/kubernetes/sandbox deploy/kubernetes/overlays/cluster deploy/kubernetes/overlays/dev/sandbox deploy/kubernetes/overlays/production/sandbox deploy/kubernetes/overlays/instance/sandbox
# Kubernetes 1.36, the oldest with MutatingAdmissionPolicy GA, which the
# sandboxes need; its schemas and cert-manager's and External Secrets' are
# the files of deploy/kubernetes/schemas.sha256, checked by their checksums.
K8S_VERSION := 1.36.4
K8S_CACHE := $(or $(XDG_CACHE_HOME),$(HOME)/.cache)/aiyori-kubeconform
# The smoke cluster, and cert-manager pinned by its manifest's checksum.
KIND := $(TOOL) kind
KIND_CLUSTER := aiyori-smoke
CERT_MANAGER := https://github.com/cert-manager/cert-manager/releases/download/v1.21.3/cert-manager.yaml
CERT_MANAGER_SHA256 := c04a51295adda2b1a775146751f973e787190778c7f35180861d9678876e5c74
KIND_KUBECTL := docker exec -i $(KIND_CLUSTER)-control-plane kubectl --kubeconfig=/etc/kubernetes/admin.conf

.PHONY: k8s-lint k8s-smoke
k8s-lint: ## Validate every rendered Kubernetes kustomization with kubeconform
	@# No catalog has a schema of CustomResourceDefinition itself; the
	@# sandbox's are OpenSandbox's, unchanged (deploy/kubernetes/sandbox/cluster/crds).
	@schemas=$$(deploy/kubernetes/schemas.sh "$(K8S_CACHE)") || exit 1; \
	for build in $(K8S_BUILDS); do \
		$(KUSTOMIZE) $$build | $(TOOL) kubeconform -strict -summary -skip CustomResourceDefinition -kubernetes-version $(K8S_VERSION) $$schemas || exit 1; \
	done

k8s-smoke: image ## Deploy the dev overlay on kind, call it as dev-smoke does, run a sandbox script, check refused pods, delete the cluster (heavy: run batched)
	@set -e; manifest=$$(mktemp); trap '$(KIND) delete cluster --name $(KIND_CLUSTER); rm -f "$$manifest"' EXIT; \
	$(KIND) create cluster --name $(KIND_CLUSTER) --config deploy/kubernetes/overlays/dev/kind-config.yaml --wait 5m; \
	$(KIND) load docker-image --name $(KIND_CLUSTER) aiyori:dev aiyori-web:dev aiyori-postgres:dev; \
	curl --fail --silent --show-error --location --output "$$manifest" $(CERT_MANAGER); \
	echo "$(CERT_MANAGER_SHA256)  $$manifest" | shasum -a 256 -c - >/dev/null; \
	$(KIND_KUBECTL) apply -f - <"$$manifest" >/dev/null; \
	$(KIND_KUBECTL) -n cert-manager wait --for=condition=Available deployment --all --timeout=5m; \
	$(KIND_KUBECTL) wait --for=jsonpath='{.webhooks[0].clientConfig.caBundle}' validatingwebhookconfiguration/cert-manager-webhook --timeout=5m; \
	$(KIND_KUBECTL) create namespace aiyori; \
	KUBECTL="$(KIND_KUBECTL)" deploy/kubernetes/secrets.sh deploy/kubernetes/.state aiyori; \
	KUBECTL="$(KIND_KUBECTL)" deploy/kubernetes/deploy.sh deploy/kubernetes/overlays/dev; \
	$(MAKE) --no-print-directory dev-smoke SMOKE_URL=https://localhost:18443 SMOKE_CA="$(KIND_KUBECTL) -n aiyori exec deploy/web -- cat /data/caddy/pki/authorities/local/root.crt" SMOKE_PROMTOOL="$(KIND_KUBECTL) -n aiyori exec deploy/prometheus -- promtool"; \
	KUBECTL="$(KIND_KUBECTL)" deploy/kubernetes/sandbox-smoke.sh

## Demo mode (deploy/OPERATIONS.md, Demo mode)

# A project of its own, so a demo never runs on the local stack's volumes.
DEMO := AIYORI_STATE=$(abspath $(STATE)) deploy/compose/compose -p aiyori-demo -f deploy/compose/demo.yaml

.PHONY: demo-up demo-ca demo-reset demo-down demo-clean
demo-up: dev-secrets image ## Start a seeded demo (DEMO_LANGUAGE=en|de|es) that resets every DEMO_RESET_INTERVAL (24h)
	$(DEMO) up -d --wait
	$(MAKE) demo-ca demo-reset
	$(DEMO) --profile demo up -d demo

demo-ca: ## Save Caddy's local CA for the demo seed (empty with a public certificate)
	@$(DEMO) exec -T web cat /data/caddy/pki/authorities/local/root.crt >$(STATE)/caddy-root.crt 2>/dev/null || : >$(STATE)/caddy-root.crt

demo-reset: ## Reset the demo to its seed now
	$(DEMO) run --rm demo demo

demo-down: ## Stop the demo, keep its data
	$(DEMO) --profile demo down

demo-clean: ## Stop the demo and delete its data
	$(DEMO) --profile demo down --volumes

## Documentation site

.PHONY: docs-install docs-check docs-build docs docs-preview
docs-install: $(COREPACK) ## Install the documentation site's tools from the lockfile
	$(DOCS_PNPM) install --frozen-lockfile --silent

docs-check: docs-install ## The documentation site's checks without a build or browser: an operation or MCP tool without description, a broken link, a page missing from the navigation, raw HTML outside code
	go run ./internal/apidocs/cmd/apidocs docs
	go run ./cmd/aiyori mcp-docs docs
	$(DOCS_PNPM) typecheck
	$(DOCS_PNPM) check

docs-build: docs-check ## Build the documentation site into docs/.vitepress/dist for /docs/ of the web image, and check it against its Content-Security-Policy and its size budget
	$(DOCS_PNPM) build
	$(DOCS_PNPM) csp
	@size=$$(du -sk docs/.vitepress/dist | cut -f1); [ "$$size" -le $(DOCS_BUDGET_KB) ] \
		|| { echo "docs/.vitepress/dist is $$size KB, over its budget of $(DOCS_BUDGET_KB) KB" >&2; exit 1; }

docs: docs-build ## Build the documentation site and run axe over it (needs Chromium)
	$(DOCS_PNPM) a11y

docs-preview: $(COREPACK) ## Serve the built documentation site at http://localhost:4173/docs/
	$(DOCS_PNPM) preview

## Public website (homepage/, .github/workflows/pages.yml)

# The path GitHub Pages serves the repository's site at; the workflow
# passes the one configure-pages reports.
PAGES_BASE ?= /aiyori/

.PHONY: pages pages-check
pages: web-install docs-check third-party-licenses ## Build the public website into build/pages: the homepage, and the handbook under $(PAGES_BASE)docs/; the instances' /docs/ build stays as it is
	$(PNPM) exec di-lint-tokens ../homepage
	rm -rf build/pages
	$(DOCS_PNPM) build --base $(PAGES_BASE)docs/ --outDir ../build/pages/docs
	@# As the web image serves it at /docs/ (deploy/web/Dockerfile); .txt, so Pages shows it as text.
	cp build/THIRD_PARTY_LICENSES build/pages/docs/THIRD_PARTY_LICENSES.txt
	node homepage/build.mjs build/pages

pages-check: ## The built public website in Chromium: axe, light and dark, desk and phone, nothing loaded from elsewhere; SHOTS=<dir> also saves screenshots
	node homepage/check.mjs build/pages $(PAGES_BASE) $(SHOTS)

## Releases (.claude/skills/release)

.PHONY: release-notes release-tag
release-notes: ## Gate merged main (lint, unit with coverage, fuzzing, integration and e2e side by side; a rerun on the same commit reuses what passed), then write the changelog section (a pre-release's notes): make release-notes VERSION=vX.Y.Z[-beta.N|-rc.N] [FRESH=1] [STATE=<the seed stack's state>]
	FRESH=$(FRESH) STATE=$(abspath $(STATE)) dev/release.sh notes $(VERSION)

release-tag: ## After editing the notes: docs, release commit, tag, push, follow the release workflow (a pre-release: tag with its notes, push): make release-tag VERSION=vX.Y.Z[-beta.N|-rc.N]
	dev/release.sh tag $(VERSION)

.PHONY: changelog hooks
changelog: api-changes ## Write the release's section at the top of CHANGELOG.md from the commits and the API changes since the last release; a pre-release's notes into build/release/notes-vX.Y.Z-beta.N.md or -rc.N.md: make changelog VERSION=vX.Y.Z[-beta.N|-rc.N]
	@case "$(VERSION)" in \
	v[0-9]*.[0-9]*.[0-9]*-beta.[0-9]* | v[0-9]*.[0-9]*.[0-9]*-rc.[0-9]*) mkdir -p build/release && go run ./internal/changelog/cmd/changelog write "$(VERSION)" $(API_CHANGES) >"build/release/notes-$(VERSION).md" ;; \
	v[0-9]*.[0-9]*.[0-9]*) go run ./internal/changelog/cmd/changelog write "$(VERSION)" $(API_CHANGES) ;; \
	*) echo "usage: make changelog VERSION=vX.Y.Z[-beta.N|-rc.N]" >&2; exit 2 ;; \
	esac

# The hook goes into the hooks directory every worktree shares; a checkout
# without the command (an older branch) skips the check.
hooks: ## Install a commit-msg hook that checks each message as lint-commits does
	@hook="$$(git rev-parse --git-common-dir)/hooks/commit-msg"; \
	if [ -e "$$hook" ] && ! grep -q 'make hooks' "$$hook"; then echo "$$hook exists and is not ours" >&2; exit 1; fi; \
	mkdir -p "$$(dirname "$$hook")"; \
	printf '%s\n' '#!/bin/sh' '# Installed by make hooks (Makefile): the check of make lint-commits.' \
		'[ -d internal/changelog/cmd/changelog ] || exit 0' \
		'exec go run ./internal/changelog/cmd/changelog message "$$1"' >"$$hook"; \
	chmod +x "$$hook"; echo "installed $$hook"
