#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later

set -euo pipefail
cd "$(dirname "$0")/.."

fail=0
go_scope_matches="$(mktemp "${TMPDIR:-/tmp}/gopmgr-go-scope-matches.XXXXXX")"
go_list_scope="$(mktemp "${TMPDIR:-/tmp}/gopmgr-go-list-scope.XXXXXX")"
# A relative path under the ignored .tmp/, so a TMPDIR with a space or
# mounted noexec cannot break the advisory probe below.
mkdir -p .tmp
advisory_stub_dir="$(mktemp -d .tmp/gopmgr-advisory-stub.XXXXXX)"
readme_text="$(tr '\n' ' ' <README.md)"
agent_text="$(tr '\n' ' ' <docs/DEVELOPER_HANDBOOK.md)"
trap 'rm -f "$go_scope_matches" "$go_list_scope"; rm -rf "$advisory_stub_dir"' EXIT

# The scope matcher is intentionally narrower than a general documentation
# search: historical validation records must not be treated as live commands.
if [ "${GOPMGR_RELEASE_SCOPE_SKIP_SELF_TEST:-}" != "1" ] &&
	! bash scripts/release-gate-scope-check_test.sh >/dev/null; then
	echo "release-scope: command-scope regression tests failed." >&2
	fail=1
fi

# Concrete release-candidate names are publication claims, not harmless
# examples. Exercise the isolated fixtures before checking the live tree so
# future draft notes cannot silently recreate the false release history.
if ! bash scripts/check-release-reference-truth_test.sh >/dev/null ||
	! bash scripts/check-release-reference-truth.sh >/dev/null; then
	echo "release-scope: unpublished release-candidate reference check failed." >&2
	fail=1
fi

# Test fixtures intentionally contain malformed commands; only active
# maintainer command lines are release-gate candidates. No first-party
# quality gate may use an all-package pattern that also discovers Go packages
# embedded in generated or third-party trees such as frontend/node_modules.
if rg -n --glob '!**/*_test.sh' '^[[:space:]]*(if ! )?((\$\(NATIVE_ENV\)[[:space:]]+"\$\(GO\)"[[:space:]]+--[[:space:]]+|python3[[:space:]]+[^[:space:]]*native-go-env\.py"?[[:space:]]+go[[:space:]]+--[[:space:]]+)?(go|\$\(GO\))[[:space:]]+(test|vet)|staticcheck|gosec|govulncheck)[^;&|]*[[:space:]]\./\.\.\.([[:space:]]|$)' Makefile scripts >"$go_scope_matches"; then
	echo "release-scope: Go quality gates must use explicit first-party package roots instead of ./..." >&2
	cat "$go_scope_matches" >&2
	fail=1
fi

# These are deliberately strict entrypoint contracts, not a general shell
# parser. Reject decoy/duplicate recipes and changed failure handling too.
race_recipe="$(awk '
    /^race:/ { targets++; active=1; next }
    /^[^[:space:]#]/ { active=0 }
    active && /^\t/ && $0 !~ /^\t[[:space:]]*#/ { print }
    END { if (targets != 1) print "invalid race target count" }
' Makefile)"
release_race="$(awk '
    /^# --- 6\. Race detector / { starts++; active=1; next }
    /^# --- 7\. / { ends++; active=0 }
    active && NF && $0 !~ /^[[:space:]]*#/ { print }
    END { if (starts != 1 || ends != 1) print "invalid race section count" }
' scripts/check-release.sh)"
expected_release_race="$(
	cat <<'RACE'
if command -v go >/dev/null 2>&1; then
	if ! python3 scripts/native-go-env.py go -- go test -race -p=1 -count=1 "${GO_PACKAGES[@]}"; then
		echo "Race detector flagged tests. Run 'make race' for details."
		exit 1
	fi
	echo "Race detector clean."
fi
RACE
)"
if [ "$race_recipe" != $'\t$(NATIVE_ENV) "$(GO)" -- $(GO) test -race -p=1 -count=1 -tags "$(GO_TEST_TAGS)" $(GO_PACKAGES)' ] ||
	[ "$release_race" != "$expected_release_race" ] ||
	! rg -qx 'NATIVE_ENV := python3 scripts/native-go-env\.py' Makefile ||
	[ "$(rg -c '^[[:space:]]*((override|export)[[:space:]]+)*NATIVE_ENV[[:space:]]*[:?+]?=' Makefile)" != 1 ] ||
	[ "$(rg -c '^[[:space:]]*((override|export)[[:space:]]+)*GO_PACKAGES[[:space:]]*[:?+]?=' Makefile)" != 1 ] ||
	! rg -qx 'GO_PACKAGES := \. \./internal/\.\.\. \./tools/\.\.\.' Makefile ||
	[ "$(rg -c '^[[:space:]]*(export[[:space:]]+)?GO_PACKAGES=' scripts/check-release.sh)" != 1 ] ||
	! rg -qx 'GO_PACKAGES=\(\. \./internal/\.\.\. \./tools/update-manifest\)' scripts/check-release.sh; then
	echo "release-scope: race entrypoints must preserve uncached, bounded-package tests, complete scope and failure propagation." >&2
	fail=1
fi

if ! rg -q 'frontend-stability-check\.sh' scripts/check-release.sh; then
	echo "release-scope: check-release.sh must run scripts/frontend-stability-check.sh." >&2
	fail=1
fi

if ! rg -q 'frontend-build-budget\.sh' scripts/check-release.sh; then
	echo "release-scope: check-release.sh must run scripts/frontend-build-budget.sh." >&2
	fail=1
fi

if ! rg -q 'check-wails-version\.sh' scripts/check-release.sh; then
	echo "release-scope: check-release.sh must run scripts/check-wails-version.sh." >&2
	fail=1
fi

# SEC-06 (owner decision DEC-ADVISORY-SCAN, 2026-11-14): the online engine
# advisory scan is required before every tag, with no skip mode. Hold both the
# Makefile recipe and the release section to their exact text, and check what
# Make would really run (variable overrides, extra recipe lines, prerequisites)
# and that the target stays phony, so a file of that name cannot satisfy it.
# Then run the target with a stand-in `go` that fails: it must be called with
# exactly the scan's arguments and no GOFLAGS, and its failure must reach
# Make's exit status (this catches .IGNORE, -i, a replaced SHELL and an
# exported GOFLAGS). This guards against accidental or simple weakening. A
# Makefile written to detect this probe (for example, conditional on how GO
# was set) is left to code review. A rewrite of check-release.sh's control
# flow is caught by scripts/release-native-env_test.py, which runs the gate,
# and the tool's own exit status by TestCommandExitStatus.
advisory_recipe="$(awk '
    /^engine-advisories:/ { targets++; active=1; next }
    /^[^[:space:]#]/ { active=0 }
    active && /^\t/ && $0 !~ /^\t[[:space:]]*#/ { print }
    END { if (targets != 1) print "invalid engine-advisories target count" }
' Makefile)"
release_advisories="$(awk '
    /^# --- 2e\. Vendored engine advisories / { starts++; active=1; next }
    /^# --- / { if (active) ends++; active=0 }
    active && NF && $0 !~ /^[[:space:]]*#/ { print }
    END { if (starts != 1 || ends != 1) print "invalid advisory section count" }
' scripts/check-release.sh)"
expected_release_advisories="$(
	cat <<'ADVISORIES'
if ! make engine-advisories; then
	echo "Vendored engine advisory scan failed. Run 'make engine-advisories' for details." >&2
	exit 1
fi
echo "Vendored engine advisories checked."
ADVISORIES
)"
advisory_make() {
	env -u MAKEFLAGS -u MFLAGS -u GNUMAKEFLAGS -u GOFLAGS make --no-print-directory "$@"
}
advisory_dry_run="$(advisory_make -n engine-advisories 2>&1)" ||
	advisory_dry_run="make -n engine-advisories failed: $advisory_dry_run"
advisory_phony="$(advisory_make -p -n engine-advisories 2>/dev/null |
	rg '^\.PHONY:' | tr ' ' '\n' | rg -cx 'engine-advisories' || true)"
cat >"$advisory_stub_dir/go" <<'STUB'
#!/bin/bash
printf '%s\n' "$*" >"$(dirname "$0")/args"
printf '%s\n' "${GOFLAGS-unset}" >"$(dirname "$0")/goflags"
exit 1
STUB
chmod 0755 "$advisory_stub_dir/go"
advisory_run="failure propagated"
if advisory_make engine-advisories GO="$advisory_stub_dir/go" >/dev/null 2>&1; then
	advisory_run="a failing scan let make engine-advisories succeed"
elif [ "$(cat "$advisory_stub_dir/args" 2>/dev/null)" != 'run ./tools/engine-advisories scan' ]; then
	advisory_run="make engine-advisories did not run the scan"
elif [ "$(cat "$advisory_stub_dir/goflags")" != unset ]; then
	advisory_run="make engine-advisories set GOFLAGS"
fi
if [ "$advisory_recipe" != $'\t$(GO) run ./tools/engine-advisories scan' ] ||
	[ "$advisory_dry_run" != 'go run ./tools/engine-advisories scan' ] ||
	[ "$advisory_phony" != 1 ] ||
	[ "$advisory_run" != "failure propagated" ] ||
	[ "$release_advisories" != "$expected_release_advisories" ]; then
	echo "release-scope: check-release.sh must run make engine-advisories, whose recipe is exactly the online scan, and fail when it fails ($advisory_run)." >&2
	fail=1
fi

# Configuration files control CI and packaging before application code runs.
# Guard both the public target and its release invocation so the parser cannot
# remain available but silently fall out of the publication path.
if ! rg -q '^config-check:' Makefile; then
	echo "release-scope: Makefile must define the config-check target." >&2
	fail=1
fi

if ! rg -q '^[[:space:]]*if ! make config-check([[:space:]]|>)' scripts/check-release.sh; then
	echo "release-scope: check-release.sh must run make config-check." >&2
	fail=1
fi

# Installer tools execute after the source preflight on separate native
# runners. Preserve both the public target and its full-gate invocation so
# version drift cannot bypass the local/tag source checks.
if ! rg -q '^installer-tool-pins:' Makefile; then
	echo "release-scope: Makefile must define the installer-tool-pins target." >&2
	fail=1
fi

if ! rg -q '^[[:space:]]*if ! make installer-tool-pins([[:space:]]|>)' scripts/check-release.sh; then
	echo "release-scope: check-release.sh must run make installer-tool-pins." >&2
	fail=1
fi

# Strict PDF/A output cannot depend on ignored files left by a developer's
# previous `make fonts` run. Preserve both the public integrity target and its
# early release invocation.
if ! rg -q '^required-font-assets:' Makefile; then
	echo "release-scope: Makefile must define the required-font-assets target." >&2
	fail=1
fi

if ! rg -q '^[[:space:]]*if ! make required-font-assets([[:space:]]|>)' scripts/check-release.sh; then
	echo "release-scope: check-release.sh must run make required-font-assets." >&2
	fail=1
fi

# Windows packaging must not fall back to an auto-generated default NSIS
# entrypoint or silently ship the analytics stub.
if ! rg -q '^windows-installer-scaffold:' Makefile; then
	echo "release-scope: Makefile must define the windows-installer-scaffold target." >&2
	fail=1
fi

if ! rg -q '^[[:space:]]*if ! make windows-installer-scaffold([[:space:]]|>)' scripts/check-release.sh; then
	echo "release-scope: check-release.sh must run make windows-installer-scaffold." >&2
	fail=1
fi

# The PAdES shell regressions cover generated artifacts, external-validator
# parsing, shared-directory locking, and trusted-source result classification.
# Guard all three entry points so a future refactor cannot leave the target
# available locally while silently removing it from release or pre-merge CI.
if ! rg -q '^pades-harness-tests:' Makefile; then
	echo "release-scope: Makefile must define the pades-harness-tests target." >&2
	fail=1
fi

if ! rg -q '^[[:space:]]*if ! make pades-harness-tests([[:space:]]|>)' scripts/check-release.sh; then
	echo "release-scope: check-release.sh must run make pades-harness-tests." >&2
	fail=1
fi

if ! rg -q '^[[:space:]]*run: make pades-harness-tests[[:space:]]*$' .github/workflows/ci.yml; then
	echo "release-scope: CI must run make pades-harness-tests." >&2
	fail=1
fi

# A version tag starts installer publication directly, so it needs its own
# fail-closed preflight rather than relying on a previous branch workflow.
if ! rg -q '^tag-preflight:' Makefile; then
	echo "release-scope: Makefile must define the tag-preflight target." >&2
	fail=1
fi

if ! rg -q '^  preflight:$' .github/workflows/release.yml; then
	echo "release-scope: Release workflow must define the preflight job." >&2
	fail=1
fi

if ! rg -Fq 'run: GOPMGR_RELEASE_TAG="$GITHUB_REF_NAME" make tag-preflight' .github/workflows/release.yml; then
	echo "release-scope: Release workflow must run the tag-aware preflight target." >&2
	fail=1
fi

# The hosted Ubuntu image is not the dependency contract. Keep ripgrep
# explicit because this script and packaging guards execute before application
# compilation and otherwise emit misleading missing-literal errors.
if ! grep -Eq 'sudo apt-get install -y .*ripgrep' .github/workflows/release.yml ||
	! grep -Fq 'command -v rg >/dev/null' .github/workflows/release.yml; then
	echo "release-scope: Release preflight must install and discover ripgrep before source gates." >&2
	fail=1
fi

# shellcheck disable=SC2016 # Match literal source text; expansion would change the guard.
if ! grep -Fq 'pipx environment --value PIPX_BIN_DIR >> "$GITHUB_PATH"' .github/workflows/release.yml ||
	grep -Fq 'python3 -m site --user-base' .github/workflows/release.yml; then
	echo "release-scope: Release preflight must add pipx's configured binary directory, not Python's user-base bin." >&2
	fail=1
fi

if ! awk '
	$0 == "  verify:" { in_verify = 1; next }
	in_verify && /^  [A-Za-z0-9_-]+:/ { in_verify = 0 }
	in_verify && /sudo apt-get install -y/ && /ripgrep/ { installed = 1 }
	in_verify && /command -v rg >\/dev\/null/ { discovered = 1 }
	END { exit !(installed && discovered) }
' .github/workflows/ci.yml; then
	echo "release-scope: CI verify job must install and discover ripgrep before make verify." >&2
	fail=1
fi

if ! awk '
	/node-version:/ && $0 !~ /"26"/ { bad = 1 }
	END { exit bad }
' .github/workflows/ci.yml .github/workflows/release.yml; then
	echo "release-scope: GitHub workflows must run frontend jobs on Node.js 26." >&2
	fail=1
fi

if ! grep -Fq -- "window.localStorage" frontend/src/lib/theme.ts ||
	! grep -Fq -- "frontend browser storage must use window.localStorage" scripts/frontend-stability-check.sh ||
	! grep -Fq -- "--experimental-webstorage" scripts/frontend-stability-check.sh ||
	! grep -Fq -- "execArgv: ['--no-experimental-webstorage']" frontend/vitest.config.ts; then
	echo "release-scope: frontend storage must avoid Node.js 26's process-wide localStorage." >&2
	fail=1
fi

if ! awk '
	$0 == "  build:" { in_build = 1; next }
	in_build && /^  [A-Za-z0-9_-]+:/ { in_build = 0 }
	in_build && $0 == "    needs: preflight" { found = 1 }
	END { exit !found }
' .github/workflows/release.yml; then
	echo "release-scope: Release package matrix must depend on the preflight job." >&2
	fail=1
fi

# Native packages must embed the same reviewed font bytes on every platform.
# Optional CDN downloads made the catalog depend on transient URL success and
# previously hid the clean-checkout PDF/A failure.
if rg -q '(fetch-fonts\.sh|make fonts)' .github/workflows; then
	echo "release-scope: CI/release packages must use the tracked font baseline, not optional downloads." >&2
	fail=1
fi

# DEC-WINDOWS (owner decision, 2026-11-14): every release's notes start
# with the notice that the Windows installer is an unverified preview, and
# no Windows support is advertised until a real Windows host qualifies it.
# The flag must be an argument of the one `gh release create` command (its
# lines up to dist/*), not merely present somewhere in the workflow.
release_create="$(awk '
    /gh release create / { active=1; starts++ }
    active { print }
    active && /dist\/\*/ { active=0 }
    END { if (starts != 1) print "invalid gh release create count" }
' .github/workflows/release.yml)"
if ! printf '%s\n' "$release_create" | rg -q -- '^[[:space:]]+--notes-file docs/release-notes/platform-notice\.md \\$' ||
	printf '%s\n' "$release_create" | rg -q 'invalid gh release create count' ||
	! rg -Fq '**Windows: unverified preview.**' docs/release-notes/platform-notice.md ||
	! rg -Fq 'GoPMgr does not support Windows yet.' docs/release-notes/platform-notice.md; then
	echo "release-scope: release notes must start with docs/release-notes/platform-notice.md, which labels the Windows installer an unverified preview." >&2
	fail=1
fi

# 2026-11-11: v1.1.0-alpha.2 and earlier do not check the system.db reader
# level. The same notes file must say that going back is unsupported and
# untested. The sentence has to be rendered, not only present in an HTML comment.
downgrade_sentence='**Do not go back to v1.1.0-alpha.2.** That build, and any earlier one, does not check the account database reader level. It still opens the account data. It does not understand disabled accounts, administrator access, or the super administrator. After a later build has opened that data, going back is unsupported and untested.'
downgrade_body="$(python3 -c '
import re, pathlib
text = pathlib.Path("docs/release-notes/platform-notice.md").read_text()
text = re.sub(r"<!--.*?-->", "", text, flags=re.S)
text = re.sub(r"\s+", " ", text)
print(text, end="")
')"
if ! printf '%s' "$downgrade_body" | rg -Fq -- "$downgrade_sentence"; then
	echo "release-scope: release notes must say that going back to v1.1.0-alpha.2 is unsupported and untested." >&2
	fail=1
fi

# The macOS CGO build can fill the hosted runner with disposable Go caches
# before hdiutil stages the app. Preserve the post-build reclamation contract;
# it is runner-only and must not be moved into the developer packaging script.
if ! rg -Fq 'name: Reclaim macOS packaging space' .github/workflows/release.yml ||
	! rg -Fq 'go clean -cache -modcache' .github/workflows/release.yml ||
	! rg -Fq 'npm cache clean --force' .github/workflows/release.yml; then
	echo "release-scope: macOS release packaging must reclaim hosted build caches before hdiutil." >&2
	fail=1
fi

# The package build takes its update ldflags from one script. The workflow
# must not name the manifest URL or public key, or a later edit can embed
# them while still calling the script.
if ! bash scripts/release-update-ldflags_test.sh >/dev/null; then
	echo "release-scope: release build must take update ldflags from release-update-ldflags.sh" >&2
	fail=1
fi
# shellcheck disable=SC2016 # Match literal source text; expansion would change the guard.
ldflags_line='          echo "GOPMGR_RELEASE_LDFLAGS=$(bash scripts/release-update-ldflags.sh "$GITHUB_REF_NAME" "${{ matrix.platform }}" "$GOPMGR_UPDATE_PUBLIC_KEY" "$GITHUB_REPOSITORY")" >> "$GITHUB_ENV"'
ldflags_writes="$(grep -Fc 'GOPMGR_RELEASE_LDFLAGS=' .github/workflows/release.yml || true)"
if [ "$ldflags_writes" -ne 1 ] ||
	! grep -Fq "$ldflags_line" .github/workflows/release.yml ||
	grep -Fq 'ManifestURL' .github/workflows/release.yml ||
	grep -Fq 'UpdateChannelPublicKey' .github/workflows/release.yml; then
	echo "release-scope: release build must take update ldflags from release-update-ldflags.sh" >&2
	fail=1
fi

# GitHub does not infer its prerelease flag from a SemVer suffix. Exercise the
# classification helper and a mutated workflow fixture before trusting the
# live publish job, otherwise an alpha or RC tag could be marked as GA.
if ! bash scripts/check-release-publication-mode_test.sh >/dev/null ||
	! bash scripts/check-release-publication-mode.sh >/dev/null; then
	echo "release-scope: GitHub release publication-mode check failed." >&2
	fail=1
fi

if [ -f scripts/check-help-guide-current.sh ]; then
	if ! bash scripts/check-help-guide-current.sh >/dev/null; then
		echo "release-scope: Help Guide is missing recent release corrections. Run 'make help-guide-current' for details." >&2
		fail=1
	fi
else
	echo "release-scope: scripts/check-help-guide-current.sh is missing." >&2
	fail=1
fi

if ! printf '%s\n' "$readme_text" | rg -q 'FileVault.*BitLocker.*LUKS|BitLocker.*FileVault.*LUKS|LUKS.*FileVault.*BitLocker'; then
	echo "release-scope: README.md must document OS-level disk encryption as whole-device protection." >&2
	fail=1
fi

if ! rg -q 'github.com/mutecomm/go-sqlcipher/v4' go.mod; then
	echo "release-scope: go.mod must include github.com/mutecomm/go-sqlcipher/v4 for native encrypted project databases." >&2
	fail=1
fi

if printf '%s\n' "$readme_text" | rg -q 'SQLCipher[^.]{0,160}deferred|deferred[^.]{0,160}SQLCipher|native database encryption[^.]{0,160}deferred|native encryption[^.]{0,160}deferred'; then
	echo "release-scope: README.md still says SQLCipher/native database encryption is deferred." >&2
	rg -n 'SQLCipher|deferred|native database encryption|native encryption' README.md >"$go_scope_matches" || true
	cat "$go_scope_matches" >&2
	fail=1
fi

if ! printf '%s\n' "$readme_text" | rg -q 'SQLCipher.*encrypted.*\.gopmgr|\.gopmgr.*SQLCipher.*encrypted'; then
	echo "release-scope: README.md must document SQLCipher-encrypted per-user .gopmgr project databases." >&2
	fail=1
fi

if ! printf '%s\n' "$readme_text $agent_text" | rg -q 'DSS.*PAdES-BASELINE-T|PAdES-BASELINE-T.*DSS'; then
	echo "release-scope: README.md/docs/DEVELOPER_HANDBOOK.md must document the current DSS PAdES-BASELINE-T fixture result." >&2
	fail=1
fi

if rg -n 'Acrobat/DSS coverage|DSS validation coverage when available|DSS remains skipped|DSS CLI tooling is not installed' README.md docs/DEVELOPER_HANDBOOK.md >"$go_scope_matches"; then
	echo "release-scope: README.md/docs/DEVELOPER_HANDBOOK.md contain stale DSS validation status." >&2
	cat "$go_scope_matches" >&2
	fail=1
fi

if awk '/^package-(linux|windows|darwin):/{in_target=1; next} /^[A-Za-z0-9_-]+:/{in_target=0} in_target && /(\$\(WAILS\)|wails) build/' Makefile | rg -n '(\$\(WAILS\)|wails) build' >"$go_scope_matches"; then
	echo "release-scope: package targets must use the deterministic package script, not Wails CLI packaging." >&2
	cat "$go_scope_matches" >&2
	fail=1
fi

if command -v go >/dev/null 2>&1; then
	if go list . ./internal/... | rg -n '/frontend/|/node_modules/' >"$go_list_scope"; then
		echo "release-scope: scoped Go package list unexpectedly includes frontend or node_modules packages." >&2
		cat "$go_list_scope" >&2
		fail=1
	fi
fi

# .gitignore blanket-ignores *.p12/*.pfx ("NEVER commit private keys") with
# one narrow negation for internal/crypto's test-only PKCS#12 fixtures. Any
# tracked .p12/.pfx outside that exact allowlisted shape means either the
# negation pattern widened unnoticed or a real certificate slipped past the
# gitignore entirely -- both are exactly what the blanket rule exists to
# prevent, so this is a hard fail, not a warning.
#
# The list is captured rather than piped into `grep -q`: under pipefail, grep
# exiting at the first match made the loop die of SIGPIPE, so the check passed
# whenever several such files were tracked (SC2337). The assignment also stops
# the script if git ls-files fails, instead of reading as "none found".
p12_outside_allowlist() {
	local f
	while IFS= read -r -d '' f; do
		case "$f" in
		internal/crypto/testdata/testonly-*.p12) ;;
		*) printf '%s\n' "$f" ;;
		esac
	done
}
p12_outside="$(git ls-files -z -- '*.p12' '*.pfx' | p12_outside_allowlist)"
if [ -n "$p12_outside" ]; then
	echo "release-scope: a tracked .p12/.pfx file is outside the allowlisted internal/crypto/testdata/testonly-*.p12 fixtures." >&2
	git ls-files -- '*.p12' '*.pfx' >&2
	fail=1
fi

exit "$fail"
