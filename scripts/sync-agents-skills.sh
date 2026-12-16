#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Regenerate .claude/skills from .agents/skills, the one place agent skills
# are written. Each mirrored skill directory is replaced by a fresh copy of
# its source. A skill found only under .claude/skills is never deleted: the
# script names it and fails, so it can be moved to .agents/skills first.
# scripts/check-agents-skills.sh verifies the result.

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

SOURCE_ROOT=.agents/skills
MIRROR_ROOT=.claude/skills

fail=0
synced=0
mkdir -p "$MIRROR_ROOT"
for source in "$SOURCE_ROOT"/*; do
	[ -e "$source" ] || [ -L "$source" ] || continue
	name="${source#"$SOURCE_ROOT"/}"
	if [ -L "$source" ] || [ ! -d "$source" ]; then
		echo "agents-skills-sync: $source is not a directory; not mirrored" >&2
		fail=1
		continue
	fi
	rm -rf "${MIRROR_ROOT:?}/$name"
	cp -R "$source" "$MIRROR_ROOT/$name"
	synced=$((synced + 1))
done

for mirror in "$MIRROR_ROOT"/*; do
	[ -e "$mirror" ] || [ -L "$mirror" ] || continue
	name="${mirror#"$MIRROR_ROOT"/}"
	if [ ! -e "$SOURCE_ROOT/$name" ] && [ ! -L "$SOURCE_ROOT/$name" ]; then
		echo "agents-skills-sync: $mirror has no source; move it to $SOURCE_ROOT/$name and run this again (left unchanged)" >&2
		fail=1
	fi
done

echo "agents-skills-sync: mirrored $synced skill(s) from $SOURCE_ROOT to $MIRROR_ROOT."
exit "$fail"
