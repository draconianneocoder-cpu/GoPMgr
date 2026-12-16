#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
#
# .agents/skills is the one place agent skills are written; agents that
# follow the shared .agents convention read it there. Claude Code discovers
# project skills only under .claude/skills, so each skill is mirrored there
# by scripts/sync-agents-skills.sh. A symlink would avoid the mirror, but the
# website and ShellCheck inventories refuse tracked symlinks.
#
# Fail unless every skill under .agents/skills is a real directory whose
# mirror tracks the same files with the same bytes, as regular files, and
# every skill under .claude/skills has its source under .agents/skills.

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

SOURCE_ROOT=.agents/skills
MIRROR_ROOT=.claude/skills
FIX="run 'make agents-skills-sync'"

fail=0
problem() {
	echo "agents-skills: $*" >&2
	fail=1
}

# Tracked paths under a directory, relative to it, one per line, sorted.
tracked() {
	git ls-files -z -- "$1" | tr '\0' '\n' | sed "s|^$1/||" | LC_ALL=C sort
}

skills=0
for source in "$SOURCE_ROOT"/*; do
	[ -e "$source" ] || [ -L "$source" ] || continue
	skills=$((skills + 1))
	name="${source#"$SOURCE_ROOT"/}"
	mirror="$MIRROR_ROOT/$name"
	if [ -L "$source" ] || [ ! -d "$source" ]; then
		problem "$source is not a directory; skills are written there as real files"
		continue
	fi
	if [ -L "$mirror" ] || [ ! -d "$mirror" ]; then
		problem "$source has no mirror directory $mirror; $FIX"
		continue
	fi
	source_files="$(tracked "$source")"
	mirror_files="$(tracked "$mirror")"
	if [ "$source_files" != "$mirror_files" ]; then
		problem "$source and $mirror track different files; $FIX and stage the result:"
		diff <(printf '%s\n' "$source_files") <(printf '%s\n' "$mirror_files") | sed -n 's/^</  only in source:/p; s/^>/  only in mirror:/p' >&2 || true
		continue
	fi
	while IFS= read -r file; do
		[ -n "$file" ] || continue
		if [ -L "$source/$file" ] || [ ! -f "$source/$file" ]; then
			problem "$source/$file is not a regular file"
		elif [ -L "$mirror/$file" ] || [ ! -f "$mirror/$file" ]; then
			problem "$mirror/$file is not a regular file; $FIX"
		elif ! cmp -s "$source/$file" "$mirror/$file"; then
			problem "$mirror/$file differs from $source/$file; edit the source and $FIX"
		fi
	done <<<"$source_files"
done

for mirror in "$MIRROR_ROOT"/*; do
	[ -e "$mirror" ] || [ -L "$mirror" ] || continue
	name="${mirror#"$MIRROR_ROOT"/}"
	if [ ! -e "$SOURCE_ROOT/$name" ] && [ ! -L "$SOURCE_ROOT/$name" ]; then
		problem "$mirror has no source $SOURCE_ROOT/$name; move the skill there and $FIX"
	fi
done

if [ "$skills" -eq 0 ]; then
	problem "no skills under $SOURCE_ROOT; remove this check with the last skill"
fi
exit "$fail"
