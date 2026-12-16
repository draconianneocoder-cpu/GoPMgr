#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Runs check-agents-skills.sh and sync-agents-skills.sh, copied into
# throwaway Git repositories, against a faithful mirror, each way the
# .claude/skills mirror can drift from its .agents/skills source, and the
# sync that repairs it.

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CHECK="$ROOT/scripts/check-agents-skills.sh"
SYNC="$ROOT/scripts/sync-agents-skills.sh"
work="$(mktemp -d "${TMPDIR:-/tmp}/agents-skills-test.XXXXXX")"
trap 'rm -rf "$work"' EXIT

fail() {
	echo "FAIL: $*" >&2
	exit 1
}

# A repository holding the scripts and one skill, mirrored faithfully.
fixture() {
	local repo="$work/$1"
	mkdir -p "$repo/scripts" "$repo/.agents/skills/demo/references" "$repo/.claude/skills"
	cp "$CHECK" "$SYNC" "$repo/scripts/"
	printf 'skill\n' >"$repo/.agents/skills/demo/SKILL.md"
	printf 'reference\n' >"$repo/.agents/skills/demo/references/a.md"
	cp -R "$repo/.agents/skills/demo" "$repo/.claude/skills/"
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
expect pass "faithful mirror" "$repo"

# The harness must reach the mirror: a changed byte has to fail.
repo="$(fixture mirror-edited)"
printf 'skilL\n' >"$repo/.claude/skills/demo/SKILL.md"
expect fail "mirror edited directly" "$repo"

repo="$(fixture source-changed)"
printf 'reference, revised\n' >"$repo/.agents/skills/demo/references/a.md"
expect fail "source changed, mirror not" "$repo"

repo="$(fixture extra-in-mirror)"
printf 'extra\n' >"$repo/.claude/skills/demo/references/b.md"
track "$repo"
expect fail "extra file in the mirror" "$repo"

repo="$(fixture extra-in-source)"
printf 'extra\n' >"$repo/.agents/skills/demo/references/b.md"
track "$repo"
expect fail "file added to the source only" "$repo"

repo="$(fixture missing)"
rm -rf "$repo/.claude/skills/demo/references/a.md"
track "$repo"
expect fail "file missing from the mirror" "$repo"

repo="$(fixture no-mirror)"
rm -rf "$repo/.claude/skills/demo"
track "$repo"
expect fail "source with no mirror" "$repo"

repo="$(fixture claude-only)"
mkdir -p "$repo/.claude/skills/solo"
printf 'solo\n' >"$repo/.claude/skills/solo/SKILL.md"
track "$repo"
expect fail "skill only under .claude/skills" "$repo"

repo="$(fixture linked-source)"
mkdir -p "$repo/elsewhere"
mv "$repo/.agents/skills/demo" "$repo/elsewhere/demo"
ln -s ../../elsewhere/demo "$repo/.agents/skills/demo"
track "$repo"
expect fail "source is a symlink" "$repo"

repo="$(fixture linked-mirror)"
rm -rf "$repo/.claude/skills/demo"
ln -s ../../.agents/skills/demo "$repo/.claude/skills/demo"
track "$repo"
expect fail "mirror is a symlink" "$repo"

repo="$(fixture linked-file)"
rm -rf "$repo/.claude/skills/demo/SKILL.md"
ln -s ../../../.agents/skills/demo/SKILL.md "$repo/.claude/skills/demo/SKILL.md"
track "$repo"
expect fail "file in the mirror is a symlink" "$repo"

repo="$(fixture empty)"
rm -rf "$repo/.agents/skills/demo" "$repo/.claude/skills/demo"
track "$repo"
expect fail "no skills left" "$repo"

# The sync repairs an edited source, a removed file and an untracked
# leftover in the mirror, and the check then passes on the staged result.
repo="$(fixture sync-repairs)"
printf 'skill, revised\n' >"$repo/.agents/skills/demo/SKILL.md"
printf 'new\n' >"$repo/.agents/skills/demo/references/c.md"
rm "$repo/.agents/skills/demo/references/a.md"
printf 'stale\n' >"$repo/.claude/skills/demo/references/stale.md"
bash "$repo/scripts/sync-agents-skills.sh" >/dev/null 2>&1 || fail "sync of a valid source failed"
[ ! -e "$repo/.claude/skills/demo/references/a.md" ] || fail "sync kept a file removed from the source"
[ ! -e "$repo/.claude/skills/demo/references/stale.md" ] || fail "sync kept a file the source never had"
track "$repo"
expect pass "check after sync" "$repo"

# The sync never deletes a skill that has no source; it fails instead.
repo="$(fixture sync-keeps-claude-only)"
mkdir -p "$repo/.claude/skills/solo"
printf 'solo\n' >"$repo/.claude/skills/solo/SKILL.md"
got=0
bash "$repo/scripts/sync-agents-skills.sh" >/dev/null 2>&1 || got=$?
[ "$got" -ne 0 ] || fail "sync passed with a skill that has no source"
[ -f "$repo/.claude/skills/solo/SKILL.md" ] || fail "sync deleted a skill that has no source"

echo "agents-skills: tests passed."
