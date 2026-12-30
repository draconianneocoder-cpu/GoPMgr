# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
#
# GoPMgr build automation. All targets are .PHONY because they
# represent actions, not files.

CC      := gcc
GO      := go
WAILS   := .tmp/wails-v3/bin/wails3
NPM     := npm
NATIVE_ENV := python3 scripts/native-go-env.py
# Build arguments are reviewed task variables (DEV, ARCH, EXTRA_LDFLAGS),
# never legacy Wails v2 CLI flags. GTK4 is the standard v3 CGO backend.
WAILS_BUILD_FLAGS ?=
GO_TEST_TAGS ?=
# The main package now lives at the repo root (canonical Wails layout), so
# Go quality gates scope to the root package, internal packages, and tracked
# tools. Avoid bare ./... because generated
# frontend dependencies may expose unrelated Go packages.
GO_PACKAGES := . ./internal/... ./tools/...

export CGO_ENABLED := 1
export CC

.PHONY: help build dev tidy test race verify lint lint-go lint-frontend lint-all \
        license-check license-check-tests clean-finder-metadata memory-scan memory-scan-tests package-linux package-linux-nfpm package-windows package-darwin package-macos package-macos-installer \
        check-release clean fonts icc check-pdfa frontend-stability pades-lock-test \
        frontend-build-budget frontend-smoke release-scope check-pades check-pades-external \
        check-pades-trusted pades-harness-tests check-encrypted-db linux-runtime-target \
        help-guide-current wails-version wails-cli-version wails-version-test package-version-lib-test tag-preflight config-check \
        installer-tool-pins windows-installer-scaffold required-font-assets reset-clean-test clean-test-reset-tests native-isolation-launch-tests macos-installer-tests \
        code-map code-map-current docs-ledger docs-ledger-check docs-ledger-history brand-assets coverage-ledger-current coverage-ledger-drift coverage-ratchet \
        coverage-ratchet-update coverage-go-cleanup-tests workspace-hygiene workspace-hygiene-tests cache-maintenance \
        pades-publish-test no-text-timestamp-ordering no-raw-import-in-tests pr-text-tests restart-mac-check-tests agents-skills-check agents-skills-sync linked-modules-check \
        module-notices module-notices-check sbom-check engine-advisories engine-advisories-check module-notices-tests package-tarball-tests \
        frontend-notices frontend-notices-check frontend-notices-tests wails-build-tests native-go-env-tests release-native-env-tests \
        tools-bootstrap tools-install tools-check tools-tests tools-qualify \
        shellcheck shellcheck-inventory shellcheck-tests shfmt-check shfmt-tests workflow-lint workflow-lint-tests workflow-security workflow-security-tests \
        secret-scan secret-scan-tests frontend-audit frontend-audit-tests

help: ## Show this help.
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2}'

tools-bootstrap: ## Explicitly download and verify task-local mise (network access).
	@python3 -B scripts/engineering/provision.py bootstrap

tools-install: ## Explicitly install the five locked auxiliary tools (network access).
	@python3 -B scripts/engineering/provision.py install

tools-check: ## Read-only offline auxiliary binary, policy and host dependency checks.
	@python3 -B scripts/engineering/provision.py check

tools-tests: ## Run offline provisioning boundary regression tests.
	@python3 -B scripts/engineering/provision_test.py

tools-qualify: ## Opt-in real trusted/safe mise install qualification (network access).
	@python3 -B scripts/engineering/provision_integration_test.py

shellcheck: ## Opt-in, read-only analysis of tracked first-party shells; findings fail.
	@python3 -B scripts/engineering/shellcheck.py

shellcheck-inventory: ## Print tracked shell dialects and ownership exclusions as JSON.
	@python3 -B scripts/engineering/shellcheck.py --inventory

shellcheck-tests: ## Verify shell inventory, analyzer failures and repaired script contracts.
	@python3 -B scripts/engineering/shellcheck_test.py
	@python3 -B scripts/engineering/shell_contract_test.py

shfmt-check: ## Opt-in, read-only formatting check for tracked first-party shells.
	@python3 -B scripts/engineering/shfmt_check.py

shfmt-tests: ## Verify formatting failures, scope and source/index preservation.
	@python3 -B scripts/engineering/shfmt_check_test.py

workflow-lint: ## Opt-in, read-only actionlint check of tracked workflows.
	@python3 -B scripts/engineering/workflow_lint.py

workflow-lint-tests: ## Verify workflow errors, analyzer identity and read-only boundaries.
	@python3 -B scripts/engineering/workflow_lint_test.py

workflow-security: ## Opt-in, read-only offline zizmor security check; any finding fails.
	@python3 -B scripts/engineering/workflow_security.py

workflow-security-tests: ## Verify workflow security risks, tool/output failures and recovery.
	@python3 -B scripts/engineering/workflow_security_test.py

secret-scan: ## Scan full git history with pinned gitleaks; findings fail.
	@python3 -B scripts/engineering/secret_scan.py

secret-scan-tests: ## Verify a removed secret is still found and is not printed.
	@python3 -B scripts/engineering/secret_scan_test.py

frontend-audit: ## Fail on a high or critical production npm advisory.
	@python3 -B scripts/engineering/frontend_audit.py

frontend-audit-tests: ## Verify a high production advisory fails and a dev-only one does not.
	@python3 -B scripts/engineering/frontend_audit_test.py

build: ## Build the production app with pinned Wails v3 tasks and native CGO.
	@bash scripts/wails-build.sh $(WAILS_BUILD_FLAGS)

wails-build-tests: ## Verify build failure, bundle, signing and platform contracts in isolated fixtures.
	@python3 -B scripts/wails-build-config_test.py
	@bash scripts/wails-v3-qualification_test.sh
	@bash scripts/wails-build_test.sh

dev: ## Run pinned Wails v3 development mode (Svelte + Go).
	$(WAILS) dev -config build/config.yml --port 5173

tidy: ## go mod tidy + npm install.
	$(GO) mod tidy
	cd frontend && $(NPM) install

fonts: ## Download the bundled TrueType fonts into internal/fonts/assets.
	@bash scripts/fetch-fonts.sh

required-font-assets: ## Verify the tracked IBM Plex (PDF/A baseline, app UI) and Source Sans 3 fonts and their provenance.
	@bash scripts/check-required-font-assets_test.sh
	@bash scripts/check-required-font-assets.sh

reset-clean-test: ## Move GoPMgr data to a recoverable backup for first-launch testing (quit GoPMgr first).
	@bash scripts/reset-clean-test.sh

clean-test-reset-tests: ## Verify clean-test reset/restore safety in isolated fixtures.
	@bash scripts/reset-clean-test_test.sh

native-isolation-launch-tests: ## Verify the macOS isolated native-launch harness with a fake app bundle.
	@bash scripts/launch-isolated-native_test.sh

icc: ## Download the sRGB ICC profile for the PDF/A OutputIntent.
	@bash scripts/fetch-icc.sh

check-pdfa: ## Validate generated PDFs, including signed and CJK ones, for PDF/A-2u conformance using veraPDF (hard gate; GOPMGR_PDFA_STRICT=0 to skip locally).
	@bash scripts/validate-pdfa.sh

check-pades: ## Generate and locally verify an embedded PAdES signed PDF sample.
	@bash scripts/validate-pades.sh

check-pades-external: ## Generate a fresh PAdES sample and run available external validators.
	@bash scripts/validate-pades-external.sh

check-pades-trusted: ## Classify trusted-source PAdES evidence; set GOPMGR_PADES_TRUSTED_REQUIRED=1 to require verified CLI trust.
	@bash scripts/validate-pades-trusted-source.sh

pades-harness-tests: ## Run deterministic local, external, locking, and trusted-source PAdES shell regressions.
	# Keep the real local generator alongside the fake-validator matrices: the
	# matrices isolate error branches, while generation exercises GoPMgr's
	# current CMS, RFC 3161, and PDF incremental-update implementation.
	@python3 -B scripts/pades-harness-lifecycle_test.py
	@bash scripts/pades-lock_test.sh
	@bash scripts/pades-publish_test.sh
	@bash scripts/validate-pades.sh
	@bash scripts/validate-pades-external_test.sh
	@bash scripts/validate-pades-trusted-source_test.sh
	@bash scripts/validate-pades-parallel_test.sh

pades-lock-test: ## Verify PAdES lock acquisition is bounded and never reclaims an existing lock.
	@bash scripts/pades-lock_test.sh

check-encrypted-db: ## Validate SQLCipher encrypted project DB create/open/migration/backup.
	@bash scripts/validate-encrypted-db.sh

release-native-env-tests: ## Verify standalone release and validator native environments.
	@python3 -B scripts/release-native-env_test.py

native-go-env-tests: ## Verify native test environments, target isolation and failure propagation.
	@python3 -B scripts/native-go-env_test.py

test: ## Run Go unit tests.
	$(NATIVE_ENV) "$(GO)" -- $(GO) test -tags "$(GO_TEST_TAGS)" $(GO_PACKAGES)

race: ## Run Go tests with the race detector (concurrency gate).
	# Bound package overlap, not t.Parallel or application goroutines. Always execute tests.
	$(NATIVE_ENV) "$(GO)" -- $(GO) test -race -p=1 -count=1 -tags "$(GO_TEST_TAGS)" $(GO_PACKAGES)

verify: memory-scan-tests release-native-env-tests native-go-env-tests wails-build-tests config-check docs-ledger-check license-check-tests installer-tool-pins windows-installer-scaffold required-font-assets clean-test-reset-tests native-isolation-launch-tests wails-version package-version-lib-test brand-assets coverage-go-cleanup-tests workspace-hygiene-tests pades-publish-test module-notices-check sbom-check module-notices-tests frontend-notices-check frontend-notices-tests package-tarball-tests test code-map-current frontend-stability frontend-build-budget coverage-ledger-current no-text-timestamp-ordering no-raw-import-in-tests pr-text-tests restart-mac-check-tests agents-skills-check linked-modules-check ## Fast pre-commit gate: config + documentation ledger + packaging/toolchain/font/native-launch/reset/cleanup/code-map/notices contracts + Go tests + frontend checks.
	@echo "verify: configuration, documentation ledger, packaging/Wails/font/native-launch/reset/code-map contracts, Go tests, svelte-check, and frontend build all passed."

code-map: ## Regenerate the portable first-party Go package dependency map.
	@$(GO) run ./tools/code-map

code-map-current: ## Fail when the checked-in package dependency map is stale.
	@$(GO) run ./tools/code-map -check

docs-ledger: ## Regenerate docs/LEDGER.md and the folder README lists from docs/ledger.json, then check. find=DOC-NNNN prints a document's paths.
	@if [ -n "$(find)" ]; then $(GO) run ./tools/docs-ledger -find "$(find)"; else $(GO) run ./tools/docs-ledger -write; fi

docs-ledger-check: ## Fail unless every file under docs/ is in the ledger and every ledger rule holds (docs/design/docs-reorganization-plan.md §6).
	@$(GO) run ./tools/docs-ledger

docs-ledger-history: ## Also compare the ledger with the one at the merge base of BASE (default origin/main); fails on shallow history.
	@$(GO) run ./tools/docs-ledger -history "$(or $(BASE),origin/main)"

brand-assets: ## Verify Bobby branding assets and the Wails native icon source.
	@node scripts/check-brand-assets.mjs

coverage-ledger-current: ## Fail if a *_test.go/*.{test,spec}.{ts,js} file exists that TEST_COVERAGE_LEDGER.md never mentions.
	@bash scripts/check-coverage-ledger-current_test.sh
	@bash scripts/check-coverage-ledger-current.sh

coverage-ledger-drift: ## Fail if a package-coverage heading in TEST_COVERAGE_LEDGER.md no longer matches live `go test -cover` output. Runs separately from local `verify` because it runs the full coverage pass; run it on a Mac before each pull request. The CI assurance job runs it on the pinned macOS baseline after each merge.
	@bash scripts/check-coverage-ledger-drift_test.sh
	@$(NATIVE_ENV) go -- bash scripts/check-coverage-ledger-drift.sh

no-text-timestamp-ordering: ## Fail if internal/db ORDER BYs on a bare created_at/updated_at TEXT column instead of its _unixnano sort-key sibling.
	@bash scripts/check-no-text-timestamp-ordering_test.sh
	@bash scripts/check-no-text-timestamp-ordering.sh

pr-text-tests: ## Fail if pull request text can contain the copyright personal name from AGENTS.md.
	@bash scripts/check-pr-text_test.sh

restart-mac-check-tests: ## Fail if the scheduled restart of CI's macOS check could restart anything but a check GitHub had no Mac for.
	@bash scripts/restart-mac-check_test.sh

agents-skills-check: ## Fail if the .claude/skills mirror differs from the .agents/skills source, or a skill exists only under .claude/skills.
	@bash scripts/check-agents-skills_test.sh
	@bash scripts/check-agents-skills.sh

linked-modules-check: ## Fail if a tracked Go module that replaces the root module, such as a spike, no longer resolves its packages.
	@bash scripts/check-linked-modules_test.sh
	@bash scripts/check-linked-modules.sh

agents-skills-sync: ## Regenerate the .claude/skills mirror from .agents/skills, where agent skills are written.
	@bash scripts/sync-agents-skills.sh

no-raw-import-in-tests: ## Fail if a frontend *.test.ts/*.spec.ts file imports another file via Vite's ?raw query, which silently shadows that file's coverage.all statement count to a false 0/0.
	@bash scripts/check-no-raw-import-in-tests_test.sh
	@bash scripts/check-no-raw-import-in-tests.sh

coverage-ratchet: ## Fail only if statement coverage drops below its recorded high-water mark (Go and frontend, tracked independently). Remains a manual signal; the CI assurance job currently enforces ledger-heading drift, not high-water-mark policy.
	@$(NATIVE_ENV) go -- bash scripts/coverage-ratchet.sh

coverage-ratchet-update: ## Re-run the ratchet and record any improved marks in coverage-baseline.json. Run this after adding tests; never after a real regression.
	@$(NATIVE_ENV) go -- bash scripts/coverage-ratchet.sh --update

coverage-go-cleanup-tests: ## Verify successful Go coverage runs self-clean and failed runs retain diagnostics.
	@bash scripts/coverage-go-cleanup_test.sh

workspace-hygiene: ## Report repository scratch classifications and sizes without deleting anything.
	@bash scripts/workspace-hygiene.sh

workspace-hygiene-tests: ## Verify the workspace report is confined, symlink-safe, and read-only.
	@bash scripts/workspace-hygiene_test.sh

pades-publish-test: ## Verify PAdES sample replacement preserves recoverable evidence on publication faults.
	@bash scripts/pades-publish_test.sh
	@bash scripts/validate-pades-cleanup_test.sh

cache-maintenance: ## Explicitly reclaim shared Go build/test cache and verify/garbage-collect npm cache; preserves module and node_modules dependencies.
	$(GO) clean -cache -testcache
	$(NPM) cache verify

frontend-stability: ## Run Svelte warning-clean and Sigma regression gates.
	@bash scripts/frontend-stability-check.sh

frontend-build-budget: ## Build frontend and enforce route-split bundle budgets.
	@bash scripts/frontend-build-budget.sh

frontend-smoke: ## Load + render App.svelte via Vite SSR to catch runtime mount crashes.
	@bash scripts/frontend-smoke-check.sh

release-scope: ## Verify release gates target GoPMgr-owned source only.
	@bash scripts/release-gate-scope-check.sh

config-check: ## Parse tracked YAML/TOML and enforce each tool's supported format.
	# Run controlled malformed/duplicate-key cases before trusting the live
	# repository result; both commands use the same parser implementation.
	@$(GO) test ./tools/config-check
	@$(GO) run ./tools/config-check

installer-tool-pins: ## Reject mutable or mismatched native installer tool selections.
	# Exercise drift cases in isolated fixtures before checking the live release
	# workflow, version record, and Linux packaging guidance.
	@bash scripts/check-installer-tool-pins_test.sh
	@bash scripts/check-installer-tool-pins.sh

windows-installer-scaffold: ## Validate GoPMgr-owned NSIS templates and Windows release wiring.
	@bash scripts/check-windows-installer-scaffold_test.sh
	@bash scripts/check-windows-installer-scaffold.sh
	@bash scripts/validate-windows-nsis-template_test.sh
	@bash scripts/validate-windows-nsis-template.sh
	@bash scripts/package-windows_test.sh

linux-runtime-target: ## Verify GTK4/WebKitGTK6 build and package dependencies without legacy fallback.
	@bash scripts/check-linux-runtime-target_test.sh
	@bash scripts/check-linux-runtime-target.sh

wails-version: ## Verify Wails runtime, CLI, and current documentation pins match go.mod.
	@bash scripts/check-wails-version.sh

wails-cli-version: ## Verify the installed Wails CLI also matches the go.mod pin.
	@GOPMGR_REQUIRE_WAILS_CLI=1 bash scripts/check-wails-version.sh

wails-version-test: ## Run isolated regression cases for the Wails version gate.
	@bash scripts/check-wails-version_test.sh

package-version-lib-test: ## Run isolated regression cases for the shared macOS package version derivation.
	@bash scripts/package-version-lib_test.sh

help-guide-current: ## Verify in-app Help Guide covers recent release corrections.
	@bash scripts/check-help-guide-current.sh

memory-scan-tests: ## Verify scanner failure, scope and native-environment contracts.
	@python3 -B scripts/memory-safety-scan_test.py

memory-scan: ## Run the memory-safety hardening gate.
	@bash scripts/memory-safety-scan.sh

lint-go: ## Lint Go packages with golangci-lint.
	@echo "Linting Go code..."
	golangci-lint run $(GO_PACKAGES)

lint-frontend: ## Lint Svelte + TS with the npm lint script.
	@echo "Linting Frontend code..."
	cd frontend && $(NPM) run lint

lint-all: lint-go lint-frontend ## Run both linters.

lint: lint-all ## Alias for lint-all.

module-notices: ## Regenerate third_party/GO-MODULE-NOTICES.txt from the Go modules linked into release builds (run after changing go.mod).
	$(GO) run ./tools/module-notices

module-notices-check: ## Fail if third_party/GO-MODULE-NOTICES.txt no longer matches the modules release builds link.
	$(GO) run ./tools/module-notices -check

sbom-check: ## Fail if tools/sbom/components.json does not review exactly what release builds ship (see docs/SBOM.md).
	$(GO) run ./tools/sbom check

engine-advisories-check: ## Fail if the vendored SQLite/SQLCipher/LibTomCrypt engine is not the one reviewed in tools/engine-advisories/reviewed.json (offline; also run by make test).
	$(GO) run ./tools/engine-advisories check

engine-advisories: ## Online, required by check-release: fail if NVD lists an advisory for the vendored SQLite, SQLCipher or LibTomCrypt without a disposition or with versions that cannot be compared, a reviewed advisory stops matching, NVD gives no verdict, or the review is over 90 days old or dated after today. Needs services.nvd.nist.gov (see docs/engineering/engine-advisories.md).
	$(GO) run ./tools/engine-advisories scan

frontend-notices: ## Regenerate third_party/FRONTEND-NOTICES.txt from the production frontend bundle (needs npm ci).
	cd frontend && node scripts/bundle-notices.mjs

frontend-notices-check: ## Fail if third_party/FRONTEND-NOTICES.txt no longer matches the npm packages in the production bundle.
	cd frontend && node scripts/bundle-notices.mjs --check

frontend-notices-tests: ## Unit-test the frontend notices generator.
	@node --test frontend/scripts/bundle-notices.test.mjs

module-notices-tests: ## Verify the packaging check that compares a built binary with the Go module notices.
	@bash scripts/verify-module-notices_test.sh

license-check: ## Verify REUSE/SPDX compliance without repository cleanup.
	reuse lint

license-check-tests: ## Verify licensing validation preserves files and propagates failures.
	@python3 -B scripts/engineering/license_check_test.py

clean-finder-metadata: ## Explicitly delete .DS_Store entries recursively; never a verification dependency.
	find . -name .DS_Store -delete

package-tarball-tests: ## Verify the tarball layout (scripts/package.sh) and its notices with a stub build.
	@bash scripts/package_test.sh

package-linux: ## Build a Linux tarball on a Linux host.
	@bash scripts/package.sh linux

package-windows: ## Build a Windows tarball on a Windows host.
	@bash scripts/package.sh windows

package-darwin: ## Build a macOS tarball on a macOS host.
	@bash scripts/package.sh darwin

package-macos: ## Build a macOS drag-to-Applications .dmg installer.
	@bash scripts/package-version-lib_test.sh
	@bash scripts/package-macos_test.sh
	@$(MAKE) build
	@bash scripts/package-macos.sh

macos-installer-tests: ## Verify fixed-location PKG policy and failure-safe publication on macOS.
	@bash scripts/package-macos-installer_test.sh

package-macos-installer: macos-installer-tests ## Build a local macOS .pkg installer for /Applications.
	@bash scripts/package-version-lib_test.sh
	@bash scripts/package-macos-installer.sh

package-linux-nfpm: ## Build .deb and .rpm via nfpm on a Linux host (distinct from package-linux, which builds a tarball).
	@bash scripts/package-version-lib_test.sh
	@bash scripts/package-linux_test.sh
	@$(MAKE) build
	@bash scripts/package-linux.sh

check-release: ## Run the full release gate (versions, REUSE, engine advisories (online), memory-safety, race, frontend, build, encrypted DB, PDF/A, PAdES).
	@bash scripts/check-release.sh

tag-preflight: ## Validate GOPMGR_RELEASE_TAG and run the full gate before tag-triggered packaging.
	# Test the tag contract before applying it to the real tag, then run the
	# complete gate in the same checkout that the package matrix will consume.
	@command -v reuse >/dev/null 2>&1 || { echo "tag-preflight: reuse is required; install the pinned release tool first." >&2; exit 1; }
	@bash scripts/check-release-tag_test.sh
	@bash scripts/check-release-tag.sh
	@$(MAKE) check-release

clean: ## Remove build artifacts while preserving source-owned platform assets.
	rm -rf build/bin/ build/packages/ bin/ frontend/dist/

# Companion website. Opt-in only; never prerequisites of application/release targets.
.PHONY: website-build website-tests website-check website-prepare-publication website-ci
website-build: ## Build the companion site into an ignored temporary directory.
	bash website/tools/build.sh

website-tests: ## Test the site's checkers. Needs Python 3.11 and full Git history, not Hugo.
	python3 -B -m unittest discover -s website/tools -p 'test_*.py'

website-check: website-tests ## Check a build. Set WEBSITE_REPORT to the report path.
	bash website/tools/check.sh --report "$(WEBSITE_REPORT)"

website-prepare-publication: ## Prepare a local commit. Set WEBSITE_REPORT. Fails closed without acceptance.
	bash website/tools/prepare-publication.sh --report "$(WEBSITE_REPORT)"

website-ci: ## Provision pinned Linux Hugo, build production output and check that exact artifact.
	bash website/tools/ci.sh
