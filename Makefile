# Set sane defaults for Make
SHELL = bash
.DELETE_ON_ERROR:
MAKEFLAGS += --warn-undefined-variables
MAKEFLAGS += --no-builtin-rules

# Set default goal such that `make` runs `make help`
.DEFAULT_GOAL := help

# An app exists only after it has app.yaml. Ignore incomplete work directories.
APPS := $(sort $(patsubst apps/%/app.yaml,%,$(wildcard apps/*/app.yaml)))
APP ?= golang-starter
PACKAGE ?=
DISTRO ?=
PAGES_DIR ?= $(CURDIR)/out/pages
# Optional Markdown file for docs-check. Empty or missing paths check all docs.
export FILE ?=
# Retry failed link checks in Make and the shared pre-commit script.
export LYCHEE_CHECK_RETRIES ?= 2
export LYCHEE_CHECK_RETRY_WAIT ?= 5
# Release bump type for `make release` (major | minor | patch)
TYPE ?= patch
APP_DIR = apps/$(APP)
APP_CONFIG = $(APP_DIR)/app.yaml
APP_BINARY = $(shell awk -F': *' '/^binary:/ {gsub(/"/, "", $$2); print $$2; exit}' $(APP_CONFIG) 2>/dev/null)
APP_NAME = $(shell awk -F': *' '/^name:/ {gsub(/"/, "", $$2); print $$2; exit}' $(APP_CONFIG) 2>/dev/null)
APP_MAIN_PATH = $(shell v=$$(awk -F': *' '/^mainPath:/ {gsub(/"/, "", $$2); print $$2; exit}' $(APP_CONFIG) 2>/dev/null); if test -n "$$v"; then echo "$$v"; else echo "$(APP_DIR)"; fi)
APP_CGO_ENABLED = $(shell v=$$(awk -F': *' '/^cgoEnabled:/ {gsub(/"/, "", $$2); print $$2; exit}' $(APP_CONFIG) 2>/dev/null); if [ "$$v" = "true" ] || [ "$$v" = "1" ]; then echo 1; else echo 0; fi)
APP_SWAGGER_ENABLED = $(shell awk -F': *' '/^swaggerEnabled:/ {gsub(/"/, "", $$2); print $$2; exit}' $(APP_CONFIG) 2>/dev/null)
APP_SWAGGER_GENERAL_INFO = $(shell awk -F': *' '/^swaggerGeneralInfo:/ {gsub(/"/, "", $$2); print $$2; exit}' $(APP_CONFIG) 2>/dev/null)
APP_WASM_MAIN_PATH = $(shell awk -F': *' '/^wasmMainPath:/ {gsub(/"/, "", $$2); print $$2; exit}' $(APP_CONFIG) 2>/dev/null)
APP_WASM_OUTPUT = $(APP_DIR)/internal/server/web/app.wasm
APP_PACKAGES = ./$(APP_DIR)/... ./pkg/...
APP_ENV_FILE ?= $(APP_DIR)/.env
APP_COSIGN_KEY ?= $(APP_DIR)/$(APP_BINARY).key
# Per-app demo script run by `make APP=<app> demo`; each app stores its own.
APP_DEMO ?= $(APP_DIR)/demo.sh

# Go and binary tools are installed from their respective manifests. Go tools
# get their own module graphs; release binaries are downloaded to the same
# repository-local tool directory.
TOOLS_BIN := $(CURDIR)/.tools/bin
GOLANGCI_LINT := $(TOOLS_BIN)/golangci-lint
GO_TOOLS := $(CURDIR)/scripts/manage-go-tools.sh
GO_TOOL_MANIFEST ?= $(CURDIR)/tools/go-tools.tsv
BINARY_TOOLS := $(CURDIR)/scripts/manage-binary-tools.sh
BINARY_TOOL_MANIFEST ?= $(CURDIR)/tools/binary-tools.tsv
GO_VERSION := $(shell awk '$$1 == "go" { print $$2; exit }' go.mod)
# The Go directive may be a language version (for example, 1.27). Toolchain
# names require a patch component, so use the first release in that series.
GO_TOOLCHAIN := $(shell awk '$$1 == "go" { count = split($$2, version, "."); printf "go%s%s\n", $$2, (count == 2 ? ".0" : ""); exit }' go.mod)
# Use the character code for "#" because GNU awk warns that \# is an unknown
# regexp escape, while an unescaped # would start a Make comment here.
GO_TOOL_NAMES := $(shell if test -f "$(GO_TOOL_MANIFEST)"; then awk -F '\t' 'NF && substr($$1, 1, 1) != sprintf("%c", 35) { print $$1 }' "$(GO_TOOL_MANIFEST)"; fi)
GO_TOOL_INSTALL_TARGETS := $(addsuffix -install,$(GO_TOOL_NAMES))
BINARY_TOOL_NAMES := $(shell if test -f "$(BINARY_TOOL_MANIFEST)"; then awk -F '\t' 'NF && substr($$1, 1, 1) != sprintf("%c", 35) { print $$1 }' "$(BINARY_TOOL_MANIFEST)"; fi)
BINARY_TOOL_INSTALL_TARGETS := $(addsuffix -install,$(BINARY_TOOL_NAMES))
# `override` prevents an inherited or command-line PATH/GOTOOLCHAIN from
# bypassing the repository's pinned tools or the Go version declared in go.mod.
# +auto still permits Go to select a newer toolchain when the module explicitly
# requires one, while the declared version remains the default for this repo.
# Keep assignment and export separate for macOS's GNU Make 3.81.
override PATH := $(TOOLS_BIN):$(PATH)
override GOTOOLCHAIN := $(GO_TOOLCHAIN)+auto
export PATH GOTOOLCHAIN

PRE_COMMIT_GO_TOOL_NAMES := gomplate goreleaser go-critic golangci-lint goimports gosec staticcheck
PRE_COMMIT_GO_TOOL_INSTALL_TARGETS := $(addsuffix -install,$(PRE_COMMIT_GO_TOOL_NAMES))

# Path to the makefile currently being read: the saved wrapper copy when invoked
# as `make -f <wrapper>` (weekly-docker-refresh copies the current Makefile aside
# before checking out an older release commit), else this Makefile. GNU make does
# not propagate `-f` into recursive $(MAKE), so recipes that must keep using the
# wrapper re-pass it explicitly via `-f "$(THIS_MAKEFILE)"`.
THIS_MAKEFILE := $(firstword $(MAKEFILE_LIST))

# Build info
BUILDER = make
NOW = $(shell git log -1 --format=%cI)

# Version control
VERSION = $(shell tag=$$(git describe --tags --match 'apps/$(APP)/v*' --dirty 2>/dev/null || true); if test -n "$$tag"; then basename "$$tag"; else echo local; fi)
APP_LATEST_TAG = $(shell git tag --list 'apps/$(APP)/v*' 2>/dev/null | grep -E '^apps/$(APP)/v[0-9]+\.[0-9]+\.[0-9]+$$' | sort -V | tail -n 1 || true)
APP_VERSION_TAG = $(shell tag='$(APP_LATEST_TAG)'; if test -n "$$tag"; then basename "$$tag"; else echo v0.0.0; fi)
COMMIT = $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BRANCH = $(shell branch=$$(git symbolic-ref --quiet --short HEAD 2>/dev/null || true); if test -n "$$branch"; then echo "$$branch"; else echo unknown; fi)

# Linker flags
PKG = $(shell head -n 1 go.mod | cut -c 8-)
VERSION_PACKAGE = $(PKG)/pkg/version
LDFLAGS = -s -w
LDFLAGS += \
	-X $(VERSION_PACKAGE).Version=$(VERSION) \
	-X $(VERSION_PACKAGE).Commit=$(COMMIT) \
	-X $(VERSION_PACKAGE).Branch=$(BRANCH) \
	-X $(VERSION_PACKAGE).BuiltAt=$(NOW) \
	-X $(VERSION_PACKAGE).Builder=$(BUILDER)

# Docker image info
IMAGE_AUTHOR = toozej
# Docker repository names must be lower-case, so lower-case the app name
# (e.g. RSSFFS -> rssffs). Derive from the app name (not the binary) to match
# the image published by CI and the GoReleaser/Compose templates, which key
# off app.yaml's `name` field.
IMAGE_NAME = $(shell echo '$(APP_NAME)' | tr '[:upper:]' '[:lower:]')
IMAGE_TAG = latest
IMAGE_REGISTRY ?=
DIST_DIR ?= $(CURDIR)/dist/$(APP)

COSIGN_IDENTITY_REGEXP := '^https://github.com/toozej/monogo/.github/workflows/(release|weekly-docker-refresh).yaml@refs/(tags/.*|heads/main)$$'
COSIGN_OIDC_ISSUER := 'https://token.actions.githubusercontent.com'
# Seconds to wait between attempts when Cosign exits with code 10 (no signatures found).
COSIGN_VERIFY_RETRY_DELAYS ?=

.PHONY: all list-apps app-list import new-app delete-app migrate-internal-package app-check common-generate app-generate swagger-generate generate generate-all app-templates-check templates-check vet test build release release-all delete-release re-release verify verify-checksums verify-docker verify-docker-all-registries run up down docker-vet docker-test docker-build distroless-build distroless-run install local local-all local-update-deps local-vet local-vendor local-test local-cover local-build local-wasm-build wasm-build-all local-run local-kill local-iterate release-test reproducibility-test local-install docker-login go-tools-install binary-tools-install binary-tools-update release-tools-install docker-refresh-tools-install ci-release ci-docker-refresh system-tools-install pre-commit-tools-install pre-commit-install pre-commit-update pre-commit-run pre-commit pre-reqs licenses licenses-all update-golang-version upload-secrets-to-gh upload-secrets-envfile-to-1pass docs diagrams mutation-test test-changed watch-test profile-cpu profile-mem profile-all benchmark demo clean clean-all help
.PHONY: common-generate-no-prereqs app-generate-no-prereqs swagger-generate-no-prereqs generate-no-prereqs generate-all-no-prereqs app-templates-check-no-generate docker-vet-no-generate docker-test-no-generate docker-build-no-generate release-test-no-generate local-no-prereqs local-vet-no-prereqs ci-docker-refresh-no-prereqs pre-commit-install-no-prereqs pre-commit-run-no-generate licenses-no-prereqs licenses-all-no-prereqs
.PHONY: $(GO_TOOL_INSTALL_TARGETS) $(BINARY_TOOL_INSTALL_TARGETS)
.PHONY: pre-commit-update-pins pre-commit-update-install pre-commit-update-validate pre-commit-hooks-no-generate govulncheck go-tools-test package-publish-test
.PHONY: vale-sync vale lychee docs-check binary-tools-test pages-build pages-check

all: pre-commit-tools-install ## Run default workflow for every app using Docker where available
	$(MAKE) generate-all-no-prereqs local-update-deps local-vendor pre-commit-install-no-prereqs pre-commit-run-no-generate licenses-all-no-prereqs
	@set -e; \
	for app in $(APPS); do \
		$(MAKE) app-check docker-vet-no-generate clean docker-test-no-generate docker-build-no-generate release-test-no-generate APP=$$app; \
	done

local: app-check pre-commit-tools-install ## Run default workflow for APP using locally installed tools
	$(MAKE) local-no-prereqs APP=$(APP)

local-no-prereqs: app-check
	$(MAKE) generate-no-prereqs local-update-deps local-vendor APP=$(APP)
	$(MAKE) local-vet-no-prereqs pre-commit-install-no-prereqs pre-commit-run-no-generate licenses-no-prereqs APP=$(APP)
	$(MAKE) clean local-test local-build release-test-no-generate APP=$(APP)

local-all: pre-commit-tools-install ## Run local vet, test, build, and release checks for every app
	@for app in $(APPS); do $(MAKE) local-no-prereqs APP=$$app; done

list-apps: ## List monorepo apps
	@printf '%s\n' $(APPS)

import: ## Import a Go service repo into apps/, preserving history and release metadata; usage: make import APP=[vcs-host/]owner/repo IMPORT_ARGS=--metadata-only
	$(CURDIR)/scripts/import-app.sh "$(APP)" $(IMPORT_ARGS)

new-app: ## Scaffold a new minimal app under apps/<name>/ and generate its build configs; usage: make new-app APP=<app-name>
	$(CURDIR)/scripts/create-new-app.py "$(APP)"

delete-app: ## Remove apps/<name>/ and clean shared references; usage: make delete-app APP=<app-name>
	$(CURDIR)/scripts/delete-app.py "$(APP)"

migrate-internal-package: ## Move apps/APP/internal/PACKAGE to pkg/PACKAGE and verify affected apps; usage: make migrate-internal-package APP=golang-starter PACKAGE=starter
	$(CURDIR)/scripts/migrate-internal-package.sh "$(APP)" "$(PACKAGE)"

app-check: ## Validate APP points at a configured app
	@test -n "$(APP)" || (echo "APP is required, e.g. make test APP=golang-starter" && exit 1)
	@test -f "$(APP_CONFIG)" || (echo "No app config found at $(APP_CONFIG)" && exit 1)
	@test -n "$(APP_BINARY)" || (echo "No binary configured in $(APP_CONFIG)" && exit 1)

common-generate: pre-reqs ## Generate root shared configs from templates/common
	$(MAKE) common-generate-no-prereqs APP=$(APP)

common-generate-no-prereqs: app-check
	$(CURDIR)/scripts/render-common-configs.sh $(APP)

app-generate: pre-reqs ## Generate APP Docker, GoReleaser, Compose, and Air configs with gomplate
	$(MAKE) app-generate-no-prereqs APP=$(APP)

app-generate-no-prereqs: app-check
	$(CURDIR)/scripts/render-app-configs.sh $(APP)
	@# Gate on the source declaring a swaggerEnabled key rather than on the helper
	@# script's presence: the weekly refresh runs against historical release commits
	@# whose app.yaml predates Swagger, while a moved/non-executable script should
	@# fail loudly here instead of silently skipping docs for the current tree.
	@if grep -q '^swaggerEnabled:' "$(APP_CONFIG)"; then \
		$(MAKE) swagger-generate-no-prereqs APP=$(APP); \
	fi

app-list: list-apps

swagger-generate: app-check swag-install ## Generate Swagger API documentation when enabled in app.yaml
	$(MAKE) swagger-generate-no-prereqs APP=$(APP)

swagger-generate-no-prereqs: app-check swag-install
	APP_SWAGGER_ENABLED=$(APP_SWAGGER_ENABLED) \
		APP_SWAGGER_GENERAL_INFO="$(APP_SWAGGER_GENERAL_INFO)" \
		$(CURDIR)/scripts/generate-swagger.sh $(APP)

generate: pre-reqs ## Generate root shared configs and APP configs
	$(MAKE) generate-no-prereqs APP=$(APP)

generate-no-prereqs: common-generate-no-prereqs app-generate-no-prereqs

generate-all: pre-reqs ## Generate root shared configs and configs for every app
	$(MAKE) generate-all-no-prereqs APP=$(APP)

generate-all-no-prereqs:
	$(MAKE) common-generate-no-prereqs APP=$(APP)
	@for app in $(APPS); do $(MAKE) app-generate-no-prereqs APP=$$app; done


app-templates-check: app-generate goreleaser-install ## Render and check generated config for APP
	$(MAKE) app-templates-check-no-generate APP=$(APP)

app-templates-check-no-generate: app-check goreleaser-install
	goreleaser check --config $(APP_DIR)/.goreleaser.yml

templates-check: pre-reqs goreleaser-install ## Render and check generated config for every app
	@for app in $(APPS); do $(MAKE) app-generate-no-prereqs app-templates-check-no-generate APP=$$app; done

vet: local-vet ## Run goimports and go vet for APP

test: local-test ## Run Go tests for APP

.PHONY: package-install-test
package-install-test: ## Test the latest signed releases. Set DISTRO or APP to limit the test.
	python3 scripts/test-package-install.py $(if $(DISTRO),--os "$(DISTRO)") $(if $(filter command line environment,$(origin APP)),--app "$(APP)")

build: docker-build ## Build APP Docker image

release: local-test ## Release APP: VERSION=<vX.Y.Z> or TYPE=<major|minor|patch> (one required). Pushes tag and lets CI publish
	@set -euo pipefail; \
	if [ "$(origin VERSION)" != "file" ] && [ "$(origin VERSION)" != "default" ] && [ "$(origin VERSION)" != "undefined" ]; then \
		test -n "$(VERSION)" || { echo "VERSION cannot be empty when provided explicitly."; exit 1; }; \
		echo "$(VERSION)" | grep -qE '^v[0-9]+\.[0-9]+\.[0-9]+$$' || { echo "VERSION must look like vX.Y.Z (got '$(VERSION)')."; exit 1; }; \
		new_version="$(VERSION)"; \
		release_reason="version $(VERSION) provided"; \
	else \
		test -n "$(TYPE)" || { echo "Either VERSION or TYPE must be provided."; exit 1; }; \
		case "$(TYPE)" in major|minor|patch) ;; *) echo "TYPE must be major, minor, or patch (got '$(TYPE)')."; exit 1 ;; esac; \
		latest=$$( { git tag --list 'apps/$(APP)/v*'; git ls-remote --tags --refs origin 'apps/$(APP)/v*' 2>/dev/null | sed 's#.*refs/tags/##'; } \
			| grep -E '^apps/$(APP)/v[0-9]+\.[0-9]+\.[0-9]+$$' | sort -V | tail -n 1 || true); \
		if [ -n "$$latest" ]; then version_tag="$${latest##*/}"; base="$${version_tag#v}"; else base="0.0.0"; fi; \
		IFS=. read -r major minor patch <<< "$$base"; \
		case "$(TYPE)" in \
			major) major=$$((major + 1)); minor=0; patch=0 ;; \
			minor) minor=$$((minor + 1)); patch=0 ;; \
			patch) patch=$$((patch + 1)) ;; \
		esac; \
		new_version="v$${major}.$${minor}.$${patch}"; \
		release_reason="$(TYPE) bump from $${latest:-<none>}"; \
	fi; \
	new_tag="apps/$(APP)/$${new_version}"; \
	if git rev-parse -q --verify "refs/tags/$$new_tag" >/dev/null 2>&1 || git ls-remote --exit-code --tags origin "refs/tags/$$new_tag" >/dev/null 2>&1; then \
		echo "$$new_tag already exists locally or on origin; aborting."; exit 1; \
	fi; \
	echo "Releasing $(APP) $$new_version ($$release_reason) at commit $$(git rev-parse --short HEAD)..."; \
	git tag -a "$$new_tag" -m "$(APP) $$new_version"; \
	git push origin "refs/tags/$$new_tag"; \
	echo "Pushed $$new_tag; the Release workflow will build, sign, and publish $(APP)."

delete-release: ## Delete a release: its GitHub release plus the apps/APP/VERSION tag locally and on origin; usage: make delete-release APP=<app-name> VERSION=<vX.Y.Z>
	@set -euo pipefail; \
	test -n "$(APP)" || { echo "APP is required, e.g. make delete-release APP=go-listen VERSION=v1.2.3"; exit 1; }; \
	if [ "$(origin VERSION)" = "file" ] || [ "$(origin VERSION)" = "default" ]; then \
		echo "VERSION must be passed explicitly, e.g. make delete-release APP=$(APP) VERSION=v1.2.3"; exit 1; \
	fi; \
	echo "$(VERSION)" | grep -qE '^v[0-9]+\.[0-9]+\.[0-9]+$$' || { echo "VERSION must look like vX.Y.Z (got '$(VERSION)')."; exit 1; }; \
	tag="apps/$(APP)/$(VERSION)"; \
	echo "Deleting release $$tag (GitHub release + local/origin tags)..."; \
	if command -v gh >/dev/null 2>&1; then \
		if gh release view "$$tag" >/dev/null 2>&1; then \
			gh release delete "$$tag" --yes && echo "  deleted GitHub release $$tag"; \
		else \
			echo "  no GitHub release $$tag (skipping)"; \
		fi; \
	else \
		echo "  gh not installed (skipping GitHub release deletion)"; \
	fi; \
	if git rev-parse -q --verify "refs/tags/$$tag" >/dev/null 2>&1; then \
		git tag -d "$$tag" >/dev/null && echo "  deleted local tag $$tag"; \
	else \
		echo "  no local tag $$tag (skipping)"; \
	fi; \
	if git ls-remote --exit-code --tags origin "refs/tags/$$tag" >/dev/null 2>&1; then \
		git push origin --delete "refs/tags/$$tag" && echo "  deleted origin tag $$tag"; \
	else \
		echo "  no origin tag $$tag (skipping)"; \
	fi; \
	echo "Done."

re-release: delete-release release ## Delete and re-release APP at VERSION; usage: make re-release APP=<app-name> VERSION=<vX.Y.Z>
	@echo "Re-release complete."

release-all: ## Release all apps with previous releases using TYPE=<major|minor|patch>
	@set -euo pipefail; \
	if [ -z "$(TYPE)" ]; then \
		echo "TYPE is required, e.g. make release-all TYPE=patch"; \
		exit 1; \
	fi; \
	case "$(TYPE)" in major|minor|patch) ;; *) echo "TYPE must be major, minor, or patch (got '$(TYPE)')."; exit 1 ;; esac; \
	echo "Finding all apps with previous releases..."; \
	released_apps=$$( \
		{ \
			git tag --list 'apps/*/v*'; \
			git ls-remote --tags --refs origin 'apps/*/v*' 2>/dev/null | sed 's#.*refs/tags/##' || true; \
		} | sed -nE 's#^apps/([^/]+)/v[0-9]+\.[0-9]+\.[0-9]+$$#\1#p' | sort -u \
	); \
	release_count=0; \
	for app in $(APPS); do \
		if grep -Fx "$$app" <<< "$$released_apps" >/dev/null; then \
			echo "=== Releasing $$app with TYPE=$(TYPE) ==="; \
			$(MAKE) release APP=$$app TYPE=$(TYPE); \
			release_count=$$((release_count + 1)); \
		fi; \
	done; \
	if [ "$$release_count" -eq 0 ]; then \
		echo "No apps with previous releases were found locally or on origin."; \
	fi

verify: app-check cosign-install ## Verify APP Docker image with Cosign (keyless)
	@set -- $(COSIGN_VERIFY_RETRY_DELAYS); \
	image="$(IMAGE_REGISTRY)$(IMAGE_AUTHOR)/$(IMAGE_NAME):$(IMAGE_TAG)"; \
	while :; do \
		status=0; \
		cosign verify \
			--certificate-identity-regexp $(COSIGN_IDENTITY_REGEXP) \
			--certificate-oidc-issuer $(COSIGN_OIDC_ISSUER) \
			"$$image" || status=$$?; \
		if [ "$$status" -ne 10 ] || [ "$$#" -eq 0 ]; then exit "$$status"; fi; \
		printf 'Cosign found no signatures for %s. Retry in %s seconds.\n' "$$image" "$$1" >&2; \
		sleep "$$1" || exit $$?; \
		shift; \
	done

verify-checksums: app-check cosign-install ## Verify APP release checksums with Cosign (keyless)
	cosign verify-blob \
		--bundle $(DIST_DIR)/checksums.txt.sigstore.json \
		--certificate-identity-regexp $(COSIGN_IDENTITY_REGEXP) \
		--certificate-oidc-issuer $(COSIGN_OIDC_ISSUER) \
		$(DIST_DIR)/checksums.txt

verify-docker: verify ## Alias for verify

verify-docker-all-registries: app-check cosign-install ## Verify APP Docker images on all registries with Cosign (keyless)
	@for registry in "" "ghcr.io/" "quay.io/"; do \
		echo "=== Verifying $${registry:-DockerHub} ===" && \
		cosign verify \
			--certificate-identity-regexp $(COSIGN_IDENTITY_REGEXP) \
			--certificate-oidc-issuer $(COSIGN_OIDC_ISSUER) \
			$${registry}$(IMAGE_AUTHOR)/$(IMAGE_NAME):$(IMAGE_TAG); \
	done

docker-vet: generate ## Run go vet for APP in Docker
	$(MAKE) docker-vet-no-generate APP=$(APP)

docker-vet-no-generate: app-check
	docker build --target vet -f $(CURDIR)/$(APP_DIR)/Dockerfile -t $(IMAGE_AUTHOR)/$(IMAGE_NAME):$(IMAGE_TAG) .

docker-test: generate ## Run go test for APP in Docker
	$(MAKE) docker-test-no-generate APP=$(APP)

docker-test-no-generate: app-check
	docker build --progress=plain --target test -f $(CURDIR)/$(APP_DIR)/Dockerfile -t $(IMAGE_AUTHOR)/$(IMAGE_NAME):$(IMAGE_TAG) .

.PHONY: docker-structure-test
docker-structure-test: docker-build container-structure-test-install ## Test the final APP Docker image
	@set -e; \
	tmpdir=$$(mktemp -d); \
	trap 'rm -rf "$$tmpdir"' EXIT; \
	gomplate -d "app=$(APP_CONFIG)" -f templates/app/container-structure-test.yaml.tmpl -o "$$tmpdir/test.yaml"; \
	container-structure-test test --image "$(IMAGE_AUTHOR)/$(IMAGE_NAME):$(IMAGE_TAG)" --config "$$tmpdir/test.yaml"

docker-build: generate ## Build APP Docker image
	$(MAKE) docker-build-no-generate APP=$(APP)

docker-build-no-generate: app-check
	docker build -f $(CURDIR)/$(APP_DIR)/Dockerfile \
		--build-arg VERSION=$(VERSION) \
		--build-arg COMMIT=$(COMMIT) \
		--build-arg BRANCH=$(BRANCH) \
		--build-arg SOURCE_DATE_EPOCH=$(shell git log -1 --format=%ct) \
		--build-arg BUILT_AT=$(NOW) \
		--build-arg BUILDER=$(BUILDER) \
		-t $(IMAGE_AUTHOR)/$(IMAGE_NAME):$(IMAGE_TAG) .

run: app-check ## Run built APP Docker image
	-docker kill $(IMAGE_NAME)
	if test -e $(CURDIR)/.env; then \
		docker run --rm --name $(IMAGE_NAME) --env-file $(CURDIR)/.env $(IMAGE_AUTHOR)/$(IMAGE_NAME):$(IMAGE_TAG); \
	else \
		echo "No environment variables found at $(CURDIR)/.env. Cannot run."; \
	fi

up: docker-test docker-build ## Run APP Docker Compose project with built image
	docker compose -f $(APP_DIR)/docker-compose.yml down --remove-orphans
	docker compose -f $(APP_DIR)/docker-compose.yml up -d

down: app-check ## Stop APP Docker Compose project
	docker compose -f $(APP_DIR)/docker-compose.yml down --remove-orphans

distroless-build: app-check generate ## Build APP Docker image using distroless as final base
	docker build -f $(CURDIR)/$(APP_DIR)/Dockerfile.distroless \
		--build-arg VERSION=$(VERSION) \
		--build-arg COMMIT=$(COMMIT) \
		--build-arg BRANCH=$(BRANCH) \
		--build-arg SOURCE_DATE_EPOCH=$(shell git log -1 --format=%ct) \
		--build-arg BUILT_AT=$(NOW) \
		--build-arg BUILDER=$(BUILDER) \
		-t $(IMAGE_AUTHOR)/$(IMAGE_NAME):$(IMAGE_TAG)-distroless .

distroless-run: app-check ## Run built APP Docker image using distroless as final base
	docker run --rm --name $(IMAGE_NAME) -v $(CURDIR)/config:/config $(IMAGE_AUTHOR)/$(IMAGE_NAME):$(IMAGE_TAG)-distroless

install: app-check ## Install APP via `go install` from the latest release commit, or download the latest release binary
	@set -euo pipefail; \
	app_tag=$$(git ls-remote --tags --refs origin 'apps/$(APP)/v*' 2>/dev/null \
		| awk '{sub(/^refs\/tags\//, "", $$2); print $$2}' \
		| grep -E '^apps/$(APP)/v[0-9]+\.[0-9]+\.[0-9]+$$' \
		| sort -V | tail -n 1 || true); \
	if [ -z "$$app_tag" ]; then \
		echo "No apps/$(APP)/vX.Y.Z release tag found on origin. Cannot resolve latest release."; \
		exit 1; \
	fi; \
	version_tag="$${app_tag##*/}"; \
	if command -v go >/dev/null 2>&1; then \
		commit=$$(git ls-remote origin "refs/tags/$$app_tag" "refs/tags/$$app_tag^{}" | awk 'END {print $$1}'); \
		echo "Installing $(APP_BINARY) via go install from $$app_tag ($$commit)..."; \
		go install $(PKG)/$(APP_MAIN_PATH)@$$commit; \
	else \
		goos=$$(uname -s); goarch=$$(uname -m); \
		case "$$goarch" in \
			x86_64|amd64) goarch=x86_64 ;; \
			i386|i686) goarch=i386 ;; \
			aarch64|arm64) goarch=arm64 ;; \
			armv7*|armv6*|armhf|arm) goarch=arm ;; \
		esac; \
		url="https://github.com/toozej/monogo/releases/download/$$app_tag/$(APP_NAME)_$${goos}_$${goarch}.tar.gz"; \
		echo "Downloading $(APP_BINARY) $$version_tag for $${goos}_$${goarch} from $$url..."; \
		tmp=$$(mktemp -d); \
		curl --fail --silent --show-error -L -o "$$tmp/$(APP_BINARY).tgz" "$$url"; \
		tar -xzf "$$tmp/$(APP_BINARY).tgz" -C "$$tmp/"; \
		chmod +x "$$tmp/$(APP_BINARY)"; \
		sudo mv "$$tmp/$(APP_BINARY)" /usr/local/bin/$(APP_BINARY); \
		rm -rf "$$tmp"; \
	fi

local-update-deps: ## Run `go get -t -u ./...` to update Go module dependencies
	go get -t -u ./...

local-vet: goimports-install ## Run goimports and go vet for APP
	$(MAKE) local-vet-no-prereqs APP=$(APP)

local-vet-no-prereqs: app-check goimports-install
	goimports -w $(APP_DIR) pkg
	go vet $(APP_PACKAGES)

local-vendor: ## Run `go mod tidy & vendor` using locally installed golang toolchain
	go mod tidy
	go mod vendor

local-test: app-check local-wasm-build ## Run Go tests for APP
	go test -race -coverprofile $(APP_DIR)/c.out -v $(APP_PACKAGES)
	@echo -e "\nStatements missing coverage"
	@grep -e " 0$$" $(APP_DIR)/c.out || true

local-cover: app-check ## View APP coverage report in web browser
	go tool cover -html=$(APP_DIR)/c.out

local-build: app-check local-wasm-build ## Build APP using locally installed golang toolchain
	CGO_ENABLED=$(APP_CGO_ENABLED) go build -trimpath -o $(CURDIR)/out/$(APP_BINARY) -ldflags="$(LDFLAGS)" ./$(APP_MAIN_PATH)

local-wasm-build: app-check ## Build APP's go-app WebAssembly client when wasmMainPath is configured
	@if test -n "$(APP_WASM_MAIN_PATH)"; then \
		mkdir -p "$(dir $(APP_WASM_OUTPUT))"; \
		GOOS=js GOARCH=wasm CGO_ENABLED=0 go build -trimpath -mod=mod -o "$(APP_WASM_OUTPUT)" ./$(APP_WASM_MAIN_PATH); \
	fi

wasm-build-all: ## Build WebAssembly clients required by apps before repository-wide checks
	@set -e; \
	for app in $(APPS); do \
		wasm_main_path=$$(awk -F': *' '/^wasmMainPath:/ {gsub(/"/, "", $$2); print $$2; exit}' "apps/$$app/app.yaml"); \
		if test -n "$$wasm_main_path"; then \
			$(MAKE) --no-print-directory local-wasm-build APP=$$app; \
		fi; \
	done

local-run: app-check ## Run locally built APP binary
	if test -e $(CURDIR)/.env; then \
		set -a && . $(CURDIR)/.env && set +a && $(CURDIR)/out/$(APP_BINARY); \
	else \
		echo "No environment variables found at $(CURDIR)/.env. Cannot run."; \
	fi

local-kill: app-check ## Kill any currently running locally built APP binary
	-pkill -f '$(CURDIR)/out/$(APP_BINARY)'

local-iterate: app-check generate air-install ## Run APP local build and run via air when files change
	air -c $(APP_DIR)/.air.toml

demo: app-check local-build ## Run APP demo script (apps/APP/demo.sh) against the freshly built binary
	@if test -f "$(APP_DEMO)"; then \
		echo "=== Running $(APP) demo ($(APP_DEMO)) ==="; \
		APP="$(APP)" \
		APP_DIR="$(CURDIR)/$(APP_DIR)" \
		APP_BINARY="$(APP_BINARY)" \
		BIN="$(CURDIR)/out/$(APP_BINARY)" \
		REPO_ROOT="$(CURDIR)" \
		bash "$(APP_DEMO)"; \
	else \
		echo "No demo script for $(APP) (expected $(APP_DEMO))."; \
		echo "Add an executable bash script there to enable 'make APP=$(APP) demo'."; \
	fi

reproducibility-test: app-generate goreleaser-install ## Compare two clean snapshots of APP
	@set -eu; \
	tmpdir=$$(mktemp -d); \
	trap 'rm -rf "$$tmpdir"' EXIT; \
	for run in 1 2; do \
		GORELEASER_CURRENT_TAG=$(APP_VERSION_TAG) goreleaser release --snapshot --clean \
			--skip=docker,sign,sbom,publish --config $(APP_DIR)/.goreleaser.yml; \
		cp dist/$(APP)/checksums.txt "$$tmpdir/$$run"; \
	done; \
	test -s "$$tmpdir/1"; \
	diff -u "$$tmpdir/1" "$$tmpdir/2"

release-test: app-generate goreleaser-install ## Check GoReleaser config and build APP snapshot
	$(MAKE) release-test-no-generate APP=$(APP)

release-test-no-generate: app-templates-check-no-generate
	GORELEASER_CURRENT_TAG=$(APP_VERSION_TAG) goreleaser build --clean --snapshot --config $(APP_DIR)/.goreleaser.yml

local-install: local-build ## Install compiled APP binary to local machine
	sudo cp $(CURDIR)/out/$(APP_BINARY) /usr/local/bin/$(APP_BINARY)
	sudo chmod 0755 /usr/local/bin/$(APP_BINARY)

upload-secrets-to-gh: app-check ## Upload APP secrets from apps/APP/.env to GitHub Actions Secrets + Dependabot
	$(CURDIR)/scripts/upload_secrets_to_github.sh "$(APP_BINARY)" "$(APP_ENV_FILE)" "$(APP_COSIGN_KEY)"

upload-secrets-envfile-to-1pass: app-check ## Upload APP secrets and apps/APP/.env file to 1Password
	$(CURDIR)/scripts/upload_secrets_to_1password.sh secrets "$(APP_BINARY)" "$(APP_ENV_FILE)"
	$(CURDIR)/scripts/upload_secrets_to_1password.sh envfile "$(APP_BINARY)" "$(APP_ENV_FILE)"

docker-login: ## Login to Docker registries used to publish images to
	if test -e $(CURDIR)/.env; then \
		set -a && . $(CURDIR)/.env && set +a; \
		export DOCKER_CONFIG=$$(mktemp -d); \
		mkdir -p $${DOCKER_CONFIG}; \
		DOCKERHUB_AUTH=$$(echo -n "$${DOCKERHUB_USERNAME}:$${DOCKERHUB_TOKEN}" | base64); \
		QUAY_AUTH=$$(echo -n "$${QUAY_USERNAME}:$${QUAY_TOKEN}" | base64); \
		GHCR_AUTH=$$(echo -n "$${GITHUB_USERNAME}:$${GH_GHCR_TOKEN}" | base64); \
		printf '{"credsStore":"","credHelpers":{},"auths":{"index.docker.io":{"auth":"%s"},"quay.io":{"auth":"%s"},"ghcr.io":{"auth":"%s"}}}\n' "$$DOCKERHUB_AUTH" "$$QUAY_AUTH" "$$GHCR_AUTH" > $${DOCKER_CONFIG}/config.json; \
	else \
		echo "No container registry credentials found, need to add them to ./.env. See README.md for more info"; \
	fi

go-tools-install: $(GO_TOOL_INSTALL_TARGETS) ## Install every Go tool pinned in tools/go-tools.tsv

$(GO_TOOL_INSTALL_TARGETS): %-install:
	TOOLS_BIN="$(TOOLS_BIN)" $(GO_TOOLS) install $*

binary-tools-install: $(BINARY_TOOL_INSTALL_TARGETS) ## Install every binary tool pinned in tools/binary-tools.tsv

binary-tools-test: ## Test binary archive installation and updates without network access
	scripts/test-binary-tools.sh

$(BINARY_TOOL_INSTALL_TARGETS): %-install:
	TOOLS_BIN="$(TOOLS_BIN)" BINARY_TOOL_MANIFEST="$(BINARY_TOOL_MANIFEST)" $(BINARY_TOOLS) install $*

vale-sync: vale-install ## Synchronize pinned Vale styles
	"$(TOOLS_BIN)/vale" sync --config="$(CURDIR)/.vale.ini" --no-global

vale: ## Check Markdown prose with Vale (only errors fail)
	+TOOLS_BIN="$(TOOLS_BIN)" scripts/check-docs.sh vale

lychee: ## Check Markdown links with lychee and retry failed checks
	+TOOLS_BIN="$(TOOLS_BIN)" scripts/check-docs.sh lychee

docs-check: vale-install lychee-install ## Install tools, sync styles, and check Markdown (optional FILE=path)
	DOCS_CHECK_FILE="$$FILE" $(MAKE) -k vale lychee

release-tools-install: gomplate-install swag-install goreleaser-install cosign-install syft-install ## Install pinned release tools

docker-refresh-tools-install: gomplate-install swag-install goreleaser-install cosign-install ## Install pinned Docker-refresh tools (omits syft; the refresh runs GoReleaser with --skip=sbom)

ci-release: app-check release-tools-install ## Build, sign, and publish APP release artifacts in CI
	$(MAKE) app-generate-no-prereqs APP=$(APP)
	goreleaser release --clean --config $(APP_DIR)/.goreleaser.yml

ci-docker-refresh: app-check docker-refresh-tools-install ## Rebuild and publish APP Docker images in CI
	$(MAKE) ci-docker-refresh-no-prereqs APP=$(APP)

ci-docker-refresh-no-prereqs: app-check
	$(MAKE) -f "$(THIS_MAKEFILE)" app-generate-no-prereqs APP=$(APP)
	goreleaser release --clean --skip=announce,archive,before,homebrew,nfpm,sbom,validate --config $(APP_DIR)/.goreleaser.yml

pre-reqs: gomplate-install swag-install ## Install repository prerequisites

pre-commit: pre-commit-install pre-commit-run ## Install and run pre-commit hooks

binary-tools-update: ## Update binary tool versions in tools/binary-tools.tsv
	BINARY_TOOL_MANIFEST="$(BINARY_TOOL_MANIFEST)" $(BINARY_TOOLS) update

system-tools-install: binary-tools-install ## Install non-Go tools needed by repository checks
	command -v apt >/dev/null 2>&1 && apt-get update || echo "package manager not apt"
	# uv (Python packaging tool used by Python pre-commit hooks)
	@if ! command -v uv >/dev/null 2>&1; then \
		if command -v brew >/dev/null 2>&1; then \
			brew install uv; \
		elif command -v pipx >/dev/null 2>&1; then \
			pipx install uv >/dev/null 2>&1 || pipx install uv || pipx upgrade uv || true; \
		else \
			python3 -m pip install --break-system-packages --upgrade uv || python3 -m pip install --user --upgrade uv || echo "uv not found; install from https://docs.astral.sh/uv/"; \
		fi; \
	fi
	# shellcheck
	command -v shellcheck >/dev/null 2>&1 || brew install shellcheck || apt install -y shellcheck || sudo dnf install -y ShellCheck || sudo apt install -y shellcheck
	# graphviz for dot
	command -v dot >/dev/null 2>&1 || brew install graphviz || sudo apt install -y graphviz || sudo dnf install -y graphviz
	# pre-commit CLI
	grep --silent "VERSION=\"12 (bookworm)\"" /etc/os-release && apt install -y --no-install-recommends python3-pip && python3 -m pip install --break-system-packages --upgrade pre-commit || echo "OS is not Debian 12 bookworm"
	command -v pre-commit >/dev/null 2>&1 || brew install pre-commit || sudo dnf install -y pre-commit || sudo apt install -y pre-commit

pre-commit-tools-install: go-tools-install system-tools-install ## Install pinned tools and hook environments
	pre-commit install-hooks

pre-commit-install: pre-commit-tools-install ## Install the local Git pre-commit hook
	$(MAKE) pre-commit-install-no-prereqs

pre-commit-install-no-prereqs:
	pre-commit install
	# git runs .git/hooks/pre-commit outside make, where the repo-local pinned
	# tools in .tools/bin are not on PATH. The tekwizely Go hooks (golangci-lint,
	# gosec, staticcheck, go-critic, goimports) and the goreleaser-check hook
	# resolve their binaries from PATH. Derive the checkout root at hook runtime so
	# a moved clone still uses its own tools and its Go version from go.mod.
	@hook="$$(git rev-parse --git-path hooks/pre-commit)"; \
	if [ -f "$$hook" ] && ! grep -q 'monogo-repo-tools-env' "$$hook"; then \
		tmp="$$(mktemp)"; \
		{ head -n 1 "$$hook"; \
		  echo 'repo_root="$$(git rev-parse --show-toplevel)"  # monogo-repo-tools-env'; \
		  echo 'export PATH="$$repo_root/.tools/bin:$$PATH"'; \
		  echo 'go_version="$$(awk '\''$$1 == "go" { print $$2; exit }'\'' "$$repo_root/go.mod")"'; \
		  echo 'case "$$go_version" in *.*.*) go_toolchain="go$$go_version" ;; *.*) go_toolchain="go$$go_version.0" ;; *) go_toolchain="go$$go_version" ;; esac'; \
		  echo 'export GOTOOLCHAIN="$$go_toolchain+auto"'; \
		  tail -n +2 "$$hook"; } >"$$tmp"; \
		cat "$$tmp" >"$$hook"; \
		rm -f "$$tmp"; \
		echo "Configured repository tools and Go toolchain in $$hook"; \
	fi

pre-commit-update: ## Update pinned tools and pre-commit hook revisions, then verify
	$(MAKE) pre-commit-update-pins
	$(MAKE) pre-commit-update-install
	$(MAKE) pre-commit-update-validate

pre-commit-update-pins: system-tools-install ## Update Go and binary tool pins and hook revisions
	TOOLS_BIN="$(TOOLS_BIN)" $(GO_TOOLS) update
	BINARY_TOOL_MANIFEST="$(BINARY_TOOL_MANIFEST)" $(BINARY_TOOLS) update
	pre-commit autoupdate

pre-commit-update-install: ## Install updated tool pins
	$(MAKE) go-tools-install
	$(MAKE) binary-tools-install

pre-commit-update-validate: ## Regenerate app configs and validate updated tools
	$(MAKE) generate-all-no-prereqs
	$(MAKE) pre-commit-run-no-generate

pre-commit-run: pre-commit-tools-install generate-all ## Run pre-commit hooks, govulncheck, and license checks against all files
	$(MAKE) pre-commit-run-no-generate licenses-all-no-prereqs

pre-commit-run-no-generate:
	# Keep both checks mandatory, but run the vulnerability scan even if a hook fails.
	$(MAKE) -k pre-commit-hooks-no-generate govulncheck

pre-commit-hooks-no-generate: $(PRE_COMMIT_GO_TOOL_INSTALL_TARGETS) wasm-build-all
	test -x "$(GOLANGCI_LINT)"
	pre-commit run --all-files

govulncheck: govulncheck-install wasm-build-all ## Scan Go packages for known vulnerabilities
	"$(TOOLS_BIN)/govulncheck" ./...

go-tools-test: ## Test Go tool retry behavior without network access
	bash scripts/test-go-tools.sh

package-publish-test: ## Test concurrent package publication with local Git repositories
	bash scripts/test-publish-package-file.sh

licenses: go-licenses-install ## Report third-party licenses for APP
	$(MAKE) licenses-no-prereqs APP=$(APP)

licenses-no-prereqs: app-check go-licenses-install
	go-licenses report $(PKG)/apps/$(APP)

licenses-all: go-licenses-install ## Report third-party licenses for every app
	$(MAKE) licenses-all-no-prereqs

licenses-all-no-prereqs:
	@for app in $(APPS); do $(MAKE) licenses-no-prereqs APP=$$app; done

update-golang-version: ## Update to latest Golang version across the repo
	@VERSION=`curl -s "https://go.dev/dl/?mode=json" | jq -r '.[0].version' | sed 's/go//'`; \
	$(CURDIR)/scripts/update_golang_version.sh $$VERSION

docs: app-check ## Serve Go documentation
	@echo "=== Serving Go documentation (browser opens to $(APP)) ==="
	@echo "go doc -http prints its URL below (e.g. http://localhost:<port>) and opens your browser to"
	@echo "the ./$(APP_MAIN_PATH) package. Every package in the module stays browsable from there."
	@echo "Press Ctrl+C to stop the server."
	go doc -http ./$(APP_MAIN_PATH)

pages-build: ## Generate the static GitHub Pages site and Go documentation
	go run -mod=readonly ./site -out "$(PAGES_DIR)"

pages-check: pages-build ## Check generated Pages links, assets, and documentation coverage
	python3 site/tests/check_links.py "$(PAGES_DIR)"

diagrams: app-generate ## Generate APP architectural diagrams using go-diagrams
	@echo "Generating architectural diagrams for $(APP)..."
	go run ./$(APP_DIR)/cmd/diagrams
	cd ./docs/diagrams/$(APP)/go-diagrams && for i in $$(find . -name '*.dot'); do \
		dot -Tpng $$i > $${i%.dot}.png; \
	done
	@echo "Diagram PNGs generated in ./docs/diagrams/$(APP)/go-diagrams/"

mutation-test: app-check gremlins-install ## Run APP mutation testing using go-gremlins
	@echo "Running mutation tests for $(APP)..."
	# A reversed loop increment can exhaust the runner's memory. Limit each mutant.
	@set -e; for pkg in $(APP_PACKAGES); do \
		gremlins unleash --test-memory-limit 1536M -E "vendor/" $$pkg; \
	done
	@echo "Mutation testing completed"

test-changed: ## Run tests only for packages with changes since last commit
	@echo "Running tests for changed packages..."
	@CHANGED_PACKAGES=$$(git diff --name-only HEAD~1 | grep '\.go$$' | xargs -I {} dirname {} | sort -u | xargs -I {} go list ./{}... 2>/dev/null | grep -v 'no Go files'); \
	if [ -n "$$CHANGED_PACKAGES" ]; then \
		echo "Testing packages: $$CHANGED_PACKAGES"; \
		go test -race -v $$CHANGED_PACKAGES; \
	else \
		echo "No changed Go packages found"; \
	fi

watch-test: ## Watch for file changes and run tests for changed packages
	@echo "Watching for changes and running tests..."
	@while true; do \
		CHANGED_PACKAGES=$$(git diff --name-only HEAD | grep '\.go$$' | xargs -I {} dirname {} | sort -u | xargs -I {} go list ./{}... 2>/dev/null | grep -v 'no Go files'); \
		if [ -n "$$CHANGED_PACKAGES" ]; then \
			echo "Changed packages detected: $$CHANGED_PACKAGES"; \
			go test -race -v $$CHANGED_PACKAGES; \
		fi; \
		sleep 2; \
	done

profile-cpu: app-check ## Generate APP CPU performance profile
	@echo "Generating CPU profile for $(APP)..."
	mkdir -p $(CURDIR)/profiles/$(APP)
	go test -bench=. -cpuprofile=$(CURDIR)/profiles/$(APP)/cpu.prof $(APP_PACKAGES)
	@echo "CPU profile generated at $(CURDIR)/profiles/$(APP)/cpu.prof"
	go tool pprof -http $(CURDIR)/profiles/$(APP)/cpu.prof

profile-mem: app-check ## Generate APP memory performance profile
	@echo "Generating memory profile for $(APP)..."
	mkdir -p $(CURDIR)/profiles/$(APP)
	go test -bench=. -memprofile=$(CURDIR)/profiles/$(APP)/mem.prof $(APP_PACKAGES)
	@echo "Memory profile generated at $(CURDIR)/profiles/$(APP)/mem.prof"
	go tool pprof -http $(CURDIR)/profiles/$(APP)/mem.prof

profile-all: profile-cpu profile-mem ## Generate both CPU and memory profiles for APP

benchmark: app-check ## Run APP benchmarks
	@echo "Running benchmarks for $(APP)..."
	go test -bench=. -benchmem $(APP_PACKAGES)

clean: app-check ## Remove locally compiled binaries, profiles, generated docs, and built APP image
	@echo "=== Cleaning $(APP) artifacts ==="
	@rm -f $(CURDIR)/out/$(APP_BINARY)
	@rm -rf $(CURDIR)/profiles/$(APP)
	@rm -rf $(CURDIR)/docs/diagrams/$(APP)
	@rm -rf $(CURDIR)/dist/$(APP)
	@rm -rf $(APP_DIR)/demo-output
	@rm -rf $(APP_DIR)/c.out
	@rm -rf $(APP_DIR)/*.bundle
	@rm -rf $(CURDIR)/manpages/$(APP_BINARY).1.gz
	@rm -rf $(CURDIR)/completions/$(APP_BINARY).bash
	@rm -rf $(CURDIR)/completions/$(APP_BINARY).fish
	@rm -rf $(CURDIR)/completions/$(APP_BINARY).zsh
	-docker image rm $(IMAGE_AUTHOR)/$(IMAGE_NAME):$(IMAGE_TAG)

clean-all: ## Remove generated artifacts for every app
	@for app in $(APPS); do $(MAKE) clean APP=$$app; done
	@rm -rf $(CURDIR)/dist/
	@rm -rf $(CURDIR)/profiles/
	@rm -rf $(CURDIR)/completions/
	@rm -rf $(CURDIR)/manpages/

help: ## Display help text
	@grep -E '^[a-zA-Z0-9_-]+ ?:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-30s\033[0m %s\n", $$1, $$2}'

.PHONY: macports
macports: app-check ## Generate a Portfile from the release archive
	bash scripts/publish-packages.sh "$(APP)" "$(VERSION)" macports
