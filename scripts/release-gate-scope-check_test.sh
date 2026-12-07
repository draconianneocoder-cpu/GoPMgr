#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Regression coverage for command-scope matching. Use disposable clones so
# the release gate sees a real repository without touching this worktree.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CHECK="$ROOT/scripts/release-gate-scope-check.sh"
TEST_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/gopmgr-release-scope-test.XXXXXX")"
trap 'rm -rf "$TEST_ROOT"' EXIT

fail() {
	echo "release-gate-scope-check test: $*" >&2
	exit 1
}

new_fixture() {
	local name="$1"
	local fixture="$TEST_ROOT/$name"
	git clone -q --no-hardlinks "$ROOT" "$fixture"
	cp "$CHECK" "$fixture/scripts/release-gate-scope-check.sh"
	cp "$ROOT/Makefile" "$fixture/Makefile"
	cp "$ROOT/scripts/check-release.sh" "$fixture/scripts/check-release.sh"
	cp "$ROOT/.github/workflows/release.yml" "$fixture/.github/workflows/release.yml"
	mkdir -p "$fixture/docs/release-notes"
	cp "$ROOT/docs/release-notes/platform-notice.md" "$fixture/docs/release-notes/platform-notice.md"
	cp "$ROOT/scripts/check-coverage-ledger-drift.sh" "$fixture/scripts/check-coverage-ledger-drift.sh"
	cp "$ROOT/scripts/check-help-guide-current.sh" "$fixture/scripts/check-help-guide-current.sh"
	cp "$ROOT/frontend/src/lib/components/help/HelpReference.svelte" "$fixture/frontend/src/lib/components/help/HelpReference.svelte"
	cp "$ROOT/scripts/check-release-publication-mode.sh" "$fixture/scripts/check-release-publication-mode.sh"
	cp "$ROOT/scripts/check-release-publication-mode_test.sh" "$fixture/scripts/check-release-publication-mode_test.sh"
	cp "$ROOT/scripts/release-publication-flag.sh" "$fixture/scripts/release-publication-flag.sh"
	cp "$ROOT/scripts/release-update-channel.sh" "$fixture/scripts/release-update-channel.sh"
	cp "$ROOT/scripts/release-update-ldflags.sh" "$fixture/scripts/release-update-ldflags.sh"
	cp "$ROOT/scripts/release-update-ldflags_test.sh" "$fixture/scripts/release-update-ldflags_test.sh"
	cp "$ROOT/frontend/scripts/bundle-notices.test.mjs" "$fixture/frontend/scripts/bundle-notices.test.mjs"
	mkdir -p "$fixture/frontend/dist"
	: >"$fixture/frontend/dist/index.html"
	printf '%s\n' "$fixture"
}

expect_failure() {
	local fixture="$1"
	local expected="$2"
	local output
	if output="$(GOPMGR_RELEASE_SCOPE_SKIP_SELF_TEST=1 bash "$fixture/scripts/release-gate-scope-check.sh" 2>&1)"; then
		fail "expected failure containing: $expected"
	fi
	case "$output" in
	*"$expected"*) ;;
	*) fail "failure did not contain '$expected': $output" ;;
	esac
}

baseline="$(new_fixture baseline)"
GOPMGR_RELEASE_SCOPE_SKIP_SELF_TEST=1 \
	bash "$baseline/scripts/release-gate-scope-check.sh" >/dev/null ||
	fail "valid release scope was rejected"

historical_prose="$(new_fixture historical-prose)"
printf '%s\n' 'Historical evidence: go test ./... passed before this gate existed.' >>"$historical_prose/docs/DEVELOPER_HANDBOOK.md"
GOPMGR_RELEASE_SCOPE_SKIP_SELF_TEST=1 \
	bash "$historical_prose/scripts/release-gate-scope-check.sh" >/dev/null ||
	fail "historical handbook prose was treated as a live quality gate"

# DEC-WINDOWS: release notes keep the Windows unverified-preview notice.
windows_message="labels the Windows installer an unverified preview"
windows_notes_dropped="$(new_fixture windows-notes-dropped)"
python3 -B - "$windows_notes_dropped/.github/workflows/release.yml" <<'PY'
import sys
path = sys.argv[1]
text = open(path).read()
old = "            --notes-file docs/release-notes/platform-notice.md \\\n"
if text.count(old) != 1:
    sys.exit("windows fixture: notes-file line not found once")
open(path, "w").write(text.replace(old, ""))
PY
expect_failure "$windows_notes_dropped" "$windows_message"
windows_notes_moved="$(new_fixture windows-notes-moved)"
python3 -B - "$windows_notes_moved/.github/workflows/release.yml" <<'PY'
import sys
path = sys.argv[1]
text = open(path).read()
old = "            --notes-file docs/release-notes/platform-notice.md \\\n"
if text.count(old) != 1:
    sys.exit("windows fixture: notes-file line not found once")
text = text.replace(old, "")
text = "# " + old.strip() + "\n" + text
open(path, "w").write(text)
PY
expect_failure "$windows_notes_moved" "$windows_message"
windows_notice_softened="$(new_fixture windows-notice-softened)"
sed -i.bak 's/GoPMgr does not support Windows yet\./GoPMgr runs on Windows./' "$windows_notice_softened/docs/release-notes/platform-notice.md"
rm -f "$windows_notice_softened/docs/release-notes/platform-notice.md.bak"
expect_failure "$windows_notice_softened" "$windows_message"

# 2026-11-11: release notes must say going back to v1.1.0-alpha.2 is unsupported and untested.
downgrade_message="going back to v1.1.0-alpha.2 is unsupported and untested"
downgrade_sentence='**Do not go back to v1.1.0-alpha.2.** That build, and any earlier one, does not check the account database reader level. It still opens the account data. It does not understand disabled accounts, administrator access, or the super administrator. After a later build has opened that data, going back is unsupported and untested.'
downgrade_deleted="$(new_fixture downgrade-deleted)"
python3 -B - "$downgrade_deleted/docs/release-notes/platform-notice.md" "$downgrade_sentence" <<'PY'
import sys
path, sentence = sys.argv[1:]
text = open(path).read()
if text.count(sentence) != 1:
    sys.exit("downgrade fixture: sentence not found once")
open(path, "w").write(text.replace(sentence, ""))
PY
expect_failure "$downgrade_deleted" "$downgrade_message"
downgrade_comment="$(new_fixture downgrade-comment-only)"
python3 -B - "$downgrade_comment/docs/release-notes/platform-notice.md" "$downgrade_sentence" <<'PY'
import sys
path, sentence = sys.argv[1:]
text = open(path).read()
if text.count(sentence) != 1:
    sys.exit("downgrade fixture: sentence not found once")
text = text.replace(sentence, "")
text = text.replace("-->", sentence + "\n-->", 1)
open(path, "w").write(text)
PY
expect_failure "$downgrade_comment" "$downgrade_message"
downgrade_negated="$(new_fixture downgrade-negated)"
python3 -B - "$downgrade_negated/docs/release-notes/platform-notice.md" "$downgrade_sentence" <<'PY'
import sys
path, sentence = sys.argv[1:]
text = open(path).read()
if text.count(sentence) != 1:
    sys.exit("downgrade fixture: sentence not found once")
negation = "Going back to v1.1.0-alpha.2 is supported. The phrase unsupported and untested does not apply."
open(path, "w").write(text.replace(sentence, negation))
PY
expect_failure "$downgrade_negated" "$downgrade_message"

# SEC-06: the advisory scan must stay in the release gate, unchanged.
advisory_message="check-release.sh must run make engine-advisories"
advisory_mutation() {
	local name="$1" file="$2" old="$3" new="$4"
	local fixture
	fixture="$(new_fixture "advisory-$name")"
	python3 -B - "$fixture/$file" "$old" "$new" <<'PY'
import sys
path, old, new = sys.argv[1:]
text = open(path).read()
if text.count(old) != 1:
    sys.exit("advisory mutation: %r not found once in %s" % (old, path))
open(path, "w").write(text.replace(old, new))
PY
	expect_failure "$fixture" "$advisory_message"
}
advisory_mutation removed-call scripts/check-release.sh $'if ! make engine-advisories; then\n\techo "Vendored engine advisory scan failed. Run \'make engine-advisories\' for details." >&2\n\texit 1\nfi\n' ''
advisory_mutation ignored-failure scripts/check-release.sh 'if ! make engine-advisories; then' 'if ! make engine-advisories || true; then'
advisory_mutation passes-on-failure scripts/check-release.sh $'for details." >&2\n\texit 1\nfi\necho "Vendored engine advisories checked."' $'for details." >&2\n\texit 0\nfi\necho "Vendored engine advisories checked."'
advisory_mutation offline-recipe Makefile $'\t$(GO) run ./tools/engine-advisories scan' $'\t$(GO) run ./tools/engine-advisories check'
advisory_mutation ignored-recipe Makefile $'\t$(GO) run ./tools/engine-advisories scan' $'\t-$(GO) run ./tools/engine-advisories scan'
advisory_mutation target-variable Makefile $'engine-advisories: ## Online' $'engine-advisories: GO := true\nengine-advisories: ## Online'
advisory_mutation global-variable Makefile $'GO      := go\n' $'GO      := go\nGO      := true\n'
advisory_mutation prerequisite Makefile $'engine-advisories: ## Online' $'engine-advisories: engine-advisories-check ## Online'
advisory_mutation not-phony Makefile ' engine-advisories engine-advisories-check ' ' engine-advisories-check '
advisory_mutation ignore-target Makefile $'engine-advisories: ## Online' $'.IGNORE: engine-advisories\nengine-advisories: ## Online'
advisory_mutation ignore-all Makefile $'GO      := go\n' $'GO      := go\nMAKEFLAGS += -i\n'
advisory_mutation pattern-shell Makefile $'engine-advisories: ## Online' $'%-advisories: SHELL := /bin/true\nengine-advisories: ## Online'
advisory_mutation target-shell Makefile $'engine-advisories: ## Online' $'engine-advisories-check engine-advisories: SHELL := /bin/true\nengine-advisories: ## Online'
advisory_mutation exported-goflags Makefile $'engine-advisories: ## Online' $'engine-advisories-check engine-advisories: export GOFLAGS := -exec=true\nengine-advisories: ## Online'
advisory_mutation skip-variable Makefile $'\t$(GO) run ./tools/engine-advisories scan' $'\t$(if $(SKIP_ADVISORIES),true,$(GO) run ./tools/engine-advisories scan)'

unscoped_command="$(new_fixture unscoped-command)"
printf '%s\n' 'quality-check:' $'\tgo test ./...' >>"$unscoped_command/Makefile"
expect_failure "$unscoped_command" "Go quality gates must use explicit first-party package roots"

wrapped_unscoped="$(new_fixture wrapped-unscoped)"
cat >>"$wrapped_unscoped/Makefile" <<'MAKE'
quality-check:
	$(NATIVE_ENV) "$(GO)" -- $(GO) test ./...
MAKE
expect_failure "$wrapped_unscoped" "Go quality gates must use explicit first-party package roots"

unscoped_script="$(new_fixture unscoped-script)"
printf '%s\n' 'go test ./...' >"$unscoped_script/scripts/quality-check.sh"
expect_failure "$unscoped_script" "Go quality gates must use explicit first-party package roots"

wrapped_script="$(new_fixture wrapped-script)"
printf '%s\n' 'python3 scripts/native-go-env.py go -- go test ./...' >"$wrapped_script/scripts/quality-check.sh"
expect_failure "$wrapped_script" "Go quality gates must use explicit first-party package roots"

unscoped_coverage_script="$(new_fixture unscoped-coverage-script)"
printf '%s\n' 'govulncheck ./...' >>"$unscoped_coverage_script/scripts/check-coverage-ledger-drift.sh"
expect_failure "$unscoped_coverage_script" "Go quality gates must use explicit first-party package roots"

unscoped_ledger_test="$(new_fixture unscoped-ledger-test-trailing-cover)"
perl -0pi -e 's/if ! go test -cover \. \.\/internal\/\.\.\. \.\/tools\/\.\.\./if ! go test .\/... -cover/' \
	"$unscoped_ledger_test/scripts/check-coverage-ledger-drift.sh"
expect_failure "$unscoped_ledger_test" "Go quality gates must use explicit first-party package roots"

unscoped_ledger_test="$(new_fixture unscoped-ledger-test-leading-cover)"
perl -0pi -e 's/if ! go test -cover \. \.\/internal\/\.\.\. \.\/tools\/\.\.\./if ! go test -cover .\/.../' \
	"$unscoped_ledger_test/scripts/check-coverage-ledger-drift.sh"
expect_failure "$unscoped_ledger_test" "Go quality gates must use explicit first-party package roots"

wrong_pipx_path="$(new_fixture wrong-pipx-path)"
perl -0pi -e 's#pipx environment --value PIPX_BIN_DIR >> "\$GITHUB_PATH"#echo "\$\(python3 -m site --user-base\)/bin" >> "\$GITHUB_PATH"#' \
	"$wrong_pipx_path/.github/workflows/release.yml"
expect_failure "$wrong_pipx_path" "Release preflight must add pipx's configured binary directory"

race_policy="$(new_fixture race-policy)"
for entrypoint in Makefile scripts/check-release.sh; do
	for mutation in package-overlap no-race cached filtered short conflicting-limit scope ignored-failure duplicate duplicate-scope exported-scope missing-entrypoint; do
		cp "$ROOT/Makefile" "$race_policy/Makefile"
		cp "$ROOT/scripts/check-release.sh" "$race_policy/scripts/check-release.sh"
		case "$mutation" in
		package-overlap) perl -0pi -e 's/-race -p=1 -count=1/-race -count=1/g' "$race_policy/$entrypoint" ;;
		no-race) perl -0pi -e 's/test -race -p=1/test -p=1/g' "$race_policy/$entrypoint" ;;
		cached) perl -0pi -e 's/-p=1 -count=1/-p=1/g' "$race_policy/$entrypoint" ;;
		filtered) perl -0pi -e 's/-count=1/-count=1 -run OnlyThis/g' "$race_policy/$entrypoint" ;;
		short) perl -0pi -e 's/-count=1/-count=1 -short/g' "$race_policy/$entrypoint" ;;
		conflicting-limit) perl -0pi -e 's/-count=1/-count=1 -p=2/g' "$race_policy/$entrypoint" ;;
		scope) perl -0pi -e 's{\./internal/\.\.\.}{./internal/users}g' "$race_policy/$entrypoint" ;;
		ignored-failure)
			if [ "$entrypoint" = Makefile ]; then
				perl -0pi -e 's/^(\t)(\$\(NATIVE_ENV\) "\$\(GO\)" -- \$\(GO\) test -race)/$1-$2/m' "$race_policy/$entrypoint"
			else
				perl -0pi -e 's/(Race detector flagged tests[^\n]*\n\s*)exit 1/${1}exit 0/' "$race_policy/$entrypoint"
			fi
			;;
		duplicate)
			if [ "$entrypoint" = Makefile ]; then
				printf '\nrace:\n\t@true\n' >>"$race_policy/$entrypoint"
			else
				printf '\n# --- 6. Race detector ------------------------------------------------\n' >>"$race_policy/$entrypoint"
			fi
			;;
		duplicate-scope)
			if [ "$entrypoint" = Makefile ]; then
				printf '\n GO_PACKAGES := ./internal/users\n' >>"$race_policy/$entrypoint"
			else
				printf '\n GO_PACKAGES="./internal/users"\n' >>"$race_policy/$entrypoint"
			fi
			;;
		exported-scope)
			if [ "$entrypoint" = Makefile ]; then
				printf '\nexport GO_PACKAGES := ./internal/users\n' >>"$race_policy/$entrypoint"
			else
				printf '\nexport GO_PACKAGES="./internal/users"\n' >>"$race_policy/$entrypoint"
			fi
			;;
		missing-entrypoint)
			if [ "$entrypoint" = Makefile ]; then
				perl -0pi -e 's/^race:/race-not-real:/m' "$race_policy/$entrypoint"
			else
				perl -0pi -e 's/^# --- 6\. Race detector[^\n]*\n//m' "$race_policy/$entrypoint"
			fi
			;;
		esac
		if cmp -s "$ROOT/$entrypoint" "$race_policy/$entrypoint"; then
			fail "race policy mutation did not apply: $entrypoint/$mutation"
		fi
		expect_failure "$race_policy" 'race entrypoints must preserve uncached, bounded-package tests'
	done
done

# The build step must use the ldflags script, and the workflow must not
# name the manifest URL or public key itself.
ldflags_message="release build must take update ldflags from release-update-ldflags.sh"
# shellcheck disable=SC2016 # Literal workflow fixture; expansion would change the guard.
ldflags_line='          echo "GOPMGR_RELEASE_LDFLAGS=$(bash scripts/release-update-ldflags.sh "$GITHUB_REF_NAME" "${{ matrix.platform }}" "$GOPMGR_UPDATE_PUBLIC_KEY" "$GITHUB_REPOSITORY")" >> "$GITHUB_ENV"'
ldflags_dropped="$(new_fixture ldflags-dropped)"
python3 -B - "$ldflags_dropped/.github/workflows/release.yml" "$ldflags_line" <<'PY'
import sys
path, line = sys.argv[1:]
text = open(path).read()
if text.count(line) != 1:
    sys.exit("ldflags fixture: assignment not found once")
open(path, "w").write(text.replace(line + "\n", ""))
PY
expect_failure "$ldflags_dropped" "$ldflags_message"
ldflags_appended="$(new_fixture ldflags-appended)"
python3 -B - "$ldflags_appended/.github/workflows/release.yml" "$ldflags_line" <<'PY'
import sys
path, line = sys.argv[1:]
text = open(path).read()
if text.count(line) != 1:
    sys.exit("ldflags fixture: assignment not found once")
extra = line + "\n          ldflags=\"$ldflags -X gopmgr/internal/update.ManifestURL=https://example.invalid -X gopmgr/internal/update.UpdateChannelPublicKey=ignored\"\n"
open(path, "w").write(text.replace(line, extra, 1))
PY
expect_failure "$ldflags_appended" "$ldflags_message"
ldflags_comment="$(new_fixture ldflags-comment)"
python3 -B - "$ldflags_comment/.github/workflows/release.yml" "$ldflags_line" <<'PY'
import sys
path, line = sys.argv[1:]
text = open(path).read()
if text.count(line) != 1:
    sys.exit("ldflags fixture: assignment not found once")
text = text.replace(line + "\n", "")
text = "# -X gopmgr/internal/update.ManifestURL= -X gopmgr/internal/update.UpdateChannelPublicKey=\n" + text
open(path, "w").write(text)
PY
expect_failure "$ldflags_comment" "$ldflags_message"
ldflags_split="$(new_fixture ldflags-split-symbol)"
python3 -B - "$ldflags_split/.github/workflows/release.yml" "$ldflags_line" <<'PY'
import sys
path, line = sys.argv[1:]
text = open(path).read()
if text.count(line) != 1:
    sys.exit("ldflags fixture: assignment not found once")
extra = """
          pkg=gopmgr/internal/update
          echo "GOPMGR_RELEASE_LDFLAGS=${GOPMGR_RELEASE_LDFLAGS} -X ${pkg}.ManifestURL=https://example.invalid -X ${pkg}.UpdateChannelPublicKey=ignored" >> "$GITHUB_ENV"
"""
open(path, "w").write(text.replace(line, line + extra, 1))
PY
expect_failure "$ldflags_split" "$ldflags_message"
ldflags_quoted="$(new_fixture ldflags-quoted-symbol)"
python3 -B - "$ldflags_quoted/.github/workflows/release.yml" "$ldflags_line" <<'PY'
import sys
path, line = sys.argv[1:]
text = open(path).read()
if text.count(line) != 1:
    sys.exit("ldflags fixture: assignment not found once")
extra = '''
          echo "GOPMGR_RELEASE_LDFLAGS=${GOPMGR_RELEASE_LDFLAGS} -X gopmgr/internal/update.Manifest"URL"=https://example.invalid/u.json -X gopmgr/internal/update.UpdateChannelPublic"Key"=${GOPMGR_UPDATE_PUBLIC_KEY}" >> "$GITHUB_ENV"
'''
open(path, "w").write(text.replace(line, line + extra, 1))
PY
expect_failure "$ldflags_quoted" "$ldflags_message"

# Several tracked out-of-allowlist .p12 files must still fail the gate. Piping
# the list into `grep -q` let the gate pass here: grep stopped at the first
# match, SIGPIPE killed the producer and pipefail turned the match into false.
p12_message="release-scope: a tracked .p12/.pfx file is outside the allowlisted"
p12_many="$(new_fixture p12-many)"
mkdir -p "$p12_many/keys"
for i in $(seq 1 100); do
	: >"$p12_many/keys/signing-$i.p12"
done
git -C "$p12_many" add -f keys
expect_failure "$p12_many" "$p12_message"

echo "release-gate-scope-check tests passed."
