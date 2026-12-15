#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Runs check-agents-skills.sh, copied into throwaway Git repositories, against
# a faithful copy and each way a copy can drift from its source.

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CHECK="$ROOT/scripts/check-agents-skills.sh"
work="$(mktemp -d "${TMPDIR:-/tmp}/agents-skills-test.XXXXXX")"
trap 'rm -rf "$work"' EXIT

fail() {
	echo "FAIL: $*" >&2
	exit 1
}

# A repository holding the check and one skill, copied faithfully.
fixture() {
	local repo="$work/$1"
	mkdir -p "$repo/scripts" "$repo/.claude/skills/demo/references"
	cp "$CHECK" "$repo/scripts/"
	printf 'skill\n' >"$repo/.claude/skills/demo/SKILL.md"
	printf 'reference\n' >"$repo/.claude/skills/demo/references/a.md"
	mkdir -p "$repo/.agents/skills"
	cp -R "$repo/.claude/skills/demo" "$repo/.agents/skills/"
	git -C "$repo" init -q
	git -C "$repo" add -A
	printf '%s\n' "$repo"
}

track() {
	git -C "$1" add -A
}

expect() {
	local want="$1" label="$2" repo="$3" got=0
	bash "$repo/scripts/check-agents-skills.sh" >/dev/null 2>&1 || got=$?
	if [ "$want" = pass ] && [ "$got" -ne 0 ]; then
		fail "$label: expected pass, exited $got"
	fi
	if [ "$want" = fail ] && [ "$got" -eq 0 ]; then
		fail "$label: expected failure, passed"
	fi
}

repo="$(fixture faithful)"
expect pass "faithful copy" "$repo"

# The harness must reach the copy: a changed byte has to fail.
repo="$(fixture changed)"
printf 'skilL\n' >"$repo/.agents/skills/demo/SKILL.md"
expect fail "changed byte in the copy" "$repo"

repo="$(fixture source-changed)"
printf 'reference, revised\n' >"$repo/.claude/skills/demo/references/a.md"
expect fail "source changed, copy not" "$repo"

repo="$(fixture extra-in-copy)"
printf 'extra\n' >"$repo/.agents/skills/demo/references/b.md"
track "$repo"
expect fail "extra file in the copy" "$repo"

repo="$(fixture extra-in-source)"
printf 'extra\n' >"$repo/.claude/skills/demo/references/b.md"
track "$repo"
expect fail "file added to the source only" "$repo"

repo="$(fixture missing)"
rm -rf "$repo/.agents/skills/demo/references/a.md"
track "$repo"
expect fail "file missing from the copy" "$repo"

repo="$(fixture no-source)"
rm -rf "$repo/.claude/skills/demo"
track "$repo"
expect fail "copy with no source" "$repo"

repo="$(fixture linked-skill)"
rm -rf "$repo/.agents/skills/demo"
ln -s ../../.claude/skills/demo "$repo/.agents/skills/demo"
track "$repo"
expect fail "copy is a symlink" "$repo"

repo="$(fixture linked-file)"
rm -rf "$repo/.agents/skills/demo/SKILL.md"
ln -s ../../../.claude/skills/demo/SKILL.md "$repo/.agents/skills/demo/SKILL.md"
track "$repo"
expect fail "file in the copy is a symlink" "$repo"

repo="$(fixture empty)"
rm -rf "$repo/.agents/skills/demo"
track "$repo"
expect fail "no copies left" "$repo"

echo "agents-skills: tests passed."
