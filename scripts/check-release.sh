#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Final release gate. Exits non-zero on any failure so it can be
# wired into CI.

set -eu
cd "$(dirname "$0")/.."

GO_PACKAGES=(. ./internal/... ./tools/update-manifest)

echo "Running Final Release Gates for GoPMgr..."

# --- 1. Version consistency ------------------------------------------
APP_VERSION=$(grep -oE 'Version *= *"[^"]+"' internal/cli/parser.go | head -1 | sed -E 's/.*"([^"]+)".*/\1/')
WAILS_VERSION="$(python3 -B scripts/wails-build-config.py version)"

if [ "$APP_VERSION" != "$WAILS_VERSION" ]; then
	echo "Version mismatch: CLI ($APP_VERSION) vs Wails ($WAILS_VERSION)"
	exit 1
fi
echo "Versions match: $APP_VERSION"

# Keep the Wails runtime, build CLI, and current documentation on one pinned
# version. This is separate from the product-version check above because both
# values live in go.mod/workflows rather than build/config.yml info.version.
if ! WAILS3="${WAILS3:-.tmp/wails-v3/bin/wails3}" GOPMGR_REQUIRE_WAILS_CLI=1 bash scripts/check-wails-version.sh >/dev/null; then
	echo "Wails version consistency failed. Run 'make wails-cli-version' for details."
	exit 1
fi
echo "Wails toolchain version verified."

# --- 2. Configuration formats and required structure -----------------
# Hosted automation reads these files before GoPMgr can run any recovery
# code. Validate the complete tracked inventory early so malformed YAML/TOML
# or an unsupported format conversion cannot make later gates disappear.
if ! make config-check >/dev/null; then
	echo "Configuration validation failed. Run 'make config-check' for details."
	exit 1
fi
echo "Tracked configuration files verified."

# --- 2a. Native installer tool versions ------------------------------
# Tag builds run on three hosted operating systems, so fail locally if a
# workflow edit reintroduces @latest, unversioned NSIS, or unused create-dmg.
if ! make installer-tool-pins >/dev/null; then
	echo "Installer tool pin validation failed. Run 'make installer-tool-pins' for details."
	exit 1
fi
echo "Native installer tool versions verified."

# --- 2b. Required embedded font assets -------------------------------
# PDF/A forbids unembedded core fonts. Validate the tracked IBM Plex baseline
# (and the other bundled fonts) before the expensive build and veraPDF gates so
# a clean-checkout omission produces a direct, actionable failure.
if ! make required-font-assets >/dev/null; then
	echo "Required font asset validation failed. Run 'make required-font-assets' for details."
	exit 1
fi
echo "Required embedded font assets verified."

# --- 2c. Windows installer source contract ---------------------------
# Any host can prove that the Windows job will consume reviewed templates
# and verify the built binary. When makensis is available, the
# target also compiles a harmless NSIS fixture without claiming a native build.
if ! make windows-installer-scaffold >/dev/null; then
	echo "Windows installer scaffold validation failed. Run 'make windows-installer-scaffold' for details."
	exit 1
fi
echo "Windows installer source contract verified."

# --- 2d. REUSE / SPDX licensing --------------------------------------
# Match the release workflow's pinned encoding-capable REUSE installation.
# Validation never cleans Finder metadata; use explicit maintenance for that.
REUSE_INSTALL_HINT="pipx install 'reuse[charset-normalizer]==6.2.0'"

if ! command -v reuse >/dev/null 2>&1; then
	echo "reuse is required for release validation. Install with: $REUSE_INSTALL_HINT" >&2
	exit 1
fi
if ! reuse --version >/dev/null 2>&1; then
	echo "reuse cannot run. Reinstall with: $REUSE_INSTALL_HINT" >&2
	exit 1
fi
if ! make license-check; then
	echo "REUSE/SPDX compliance failed. Run 'make license-check' for details." >&2
	exit 1
fi
echo "Licensing compliant."

# --- 2e. Vendored engine advisories (SEC-06) --------------------------
# Owner decision DEC-ADVISORY-SCAN (2026-11-14): required before every tag,
# with no skip mode. It needs services.nvd.nist.gov, and fails when NVD lists
# an advisory without a disposition or with versions that cannot be compared,
# when a reviewed advisory stops matching, when NVD gives no verdict, or when
# the review in tools/engine-advisories/reviewed.json is more than 90 days old
# or dated after today.
# Its output is release evidence. See docs/engineering/engine-advisories.md.
if ! make engine-advisories; then
	echo "Vendored engine advisory scan failed. Run 'make engine-advisories' for details." >&2
	exit 1
fi
echo "Vendored engine advisories checked."

# --- 2f. Frontend build budget ----------------------------------------
if [ -f scripts/frontend-build-budget.sh ]; then
	if ! bash scripts/frontend-build-budget.sh >/dev/null; then
		echo "Frontend build budget failed. Run 'make frontend-build-budget' for details."
		exit 1
	fi
	echo "Frontend build budget passed."
fi

# The frontend-build-budget gate above produces the repo-root frontend/dist
# that the root main package embeds, so the Go gates below compile cleanly.

# --- 3. Release gate scope -------------------------------------------
if [ -f scripts/release-gate-scope-check.sh ]; then
	if ! bash scripts/release-gate-scope-check.sh >/dev/null; then
		echo "Release gate scope check failed. Run 'make release-scope' for details."
		exit 1
	fi
	echo "Release gate scope verified."
fi

# --- 3b. Linux runtime target ----------------------------------------
if [ -f scripts/check-linux-runtime-target.sh ]; then
	if ! bash scripts/check-linux-runtime-target.sh >/dev/null; then
		echo "Linux runtime target check failed. Run 'make linux-runtime-target' for details."
		exit 1
	fi
	echo "Linux runtime target verified."
fi

# --- 4. Frontend stability gate --------------------------------------
if [ -f scripts/frontend-stability-check.sh ]; then
	if ! bash scripts/frontend-stability-check.sh >/dev/null; then
		echo "Frontend stability gate failed. Run 'make frontend-stability' for details."
		exit 1
	fi
	echo "Frontend stability gate passed."
fi

# --- 4b. Frontend runtime smoke check --------------------------------
# Loads and renders App.svelte through the real Vite + Svelte compiler.
# Catches load-time crashes (e.g. a $state rune in a plain .ts) that
# svelte-check and the build pass but that leave #app empty in the app.
if [ -f scripts/frontend-smoke-check.sh ]; then
	if ! bash scripts/frontend-smoke-check.sh >/dev/null; then
		echo "Frontend runtime smoke check failed. Run 'make frontend-smoke' for details."
		exit 1
	fi
	echo "Frontend runtime smoke check passed."
fi

# --- 5. Memory-safety gate -------------------------------------------
if [ -f scripts/memory-safety-scan.sh ]; then
	if ! bash scripts/memory-safety-scan.sh >/dev/null; then
		echo "Memory-safety gate failed. Run 'make memory-scan' for details."
		exit 1
	fi
	echo "Memory-safety gate passed."
else
	echo "memory-safety-scan.sh missing; skipping."
fi

# --- 6. Race detector ------------------------------------------------
if command -v go >/dev/null 2>&1; then
	# Keep race output visible in hosted logs. Suppressing it reduced a
	# Linux-only failure to an unactionable exit code and forced another tag
	# run merely to identify the failing package.
	# Account/root fixtures do real memory-hard KDF work. Bound package
	# overlap, not within-package concurrency; never reuse cached race results.
	if ! python3 scripts/native-go-env.py go -- go test -race -p=1 -count=1 "${GO_PACKAGES[@]}"; then
		echo "Race detector flagged tests. Run 'make race' for details."
		exit 1
	fi
	echo "Race detector clean."
fi

# --- 7. Production build (reviewed Wails v3 tasks) --------------------
# make build calls scripts/wails-build.sh, generates bindings before frontend
# compilation, applies the production tag and builds native CGO output in
# build/bin. Product metadata comes from build/config.yml info.version;
# release linker identity is carried through GOPMGR_RELEASE_LDFLAGS.
if ! make build >/dev/null; then
	# shellcheck disable=SC2016 # Print the command literally for the caller to run.
	echo 'Final build failed (install task-local Wails v3.1.0: GOBIN="$PWD/.tmp/wails-v3/bin" go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0).'
	exit 1
fi
echo "Build verified."

# --- 8. Encrypted database validation gate ----------------------------
if [ -f scripts/validate-encrypted-db.sh ]; then
	if ! bash scripts/validate-encrypted-db.sh >/dev/null 2>&1; then
		echo "Encrypted database validation gate failed. Run 'make check-encrypted-db' for details."
		exit 1
	fi
	echo "Encrypted database validation gate passed."
fi

# --- 9. PDF/A-2u validation gate (hard) ---------------------------------
# Strict: a missing validator/ICC/sample set fails the release rather than
# certifying PDF/A-2u conformance we could not actually verify.
if [ -f scripts/validate-pdfa.sh ]; then
	# Run the hermetic helper/container-contract regression before invoking the
	# installed validator. This catches mutable image tags and output-parser
	# regressions even when the current machine takes only the CLI branch.
	if ! bash scripts/validate-pdfa-lib_test.sh; then
		echo "PDF/A harness regression failed. Run 'bash scripts/validate-pdfa-lib_test.sh' for details."
		exit 1
	fi
	if ! GOPMGR_PDFA_STRICT=1 bash scripts/validate-pdfa.sh; then
		echo "PDF/A-2u validation gate failed. Run 'make check-pdfa' for details."
		exit 1
	fi
	echo "PDF/A harness and PDF/A-2u validation gates passed."
fi

# --- 10. PAdES harness regression gate -------------------------------
# This includes the real local generator plus hermetic external, locking, and
# trusted-source matrices. Running only validate-pades.sh would miss failures
# in the release-evidence harnesses that wrap the generated signature.
if ! make pades-harness-tests >/dev/null; then
	echo "PAdES harness regression gate failed. Run 'make pades-harness-tests' for details."
	exit 1
fi
echo "PAdES harness regression gate passed."

echo "GoPMgr local release gates passed; complete the platform and publication evidence separately."
