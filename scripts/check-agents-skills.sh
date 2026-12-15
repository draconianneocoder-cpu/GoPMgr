#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Each skill under .agents/skills is a copy of the same-named skill under
# .claude/skills, kept so agents that read .agents/skills find it. A symlink
# would avoid the copy, but the website and ShellCheck inventories refuse
# tracked symlinks. Fail unless every copy tracks the same files as its
# source with the same bytes, and holds only regular files.

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

fail=0
problem() {
	echo "agents-skills: $*" >&2
	fail=1
}

# Tracked paths under a directory, relative to it, one per line, sorted.
tracked() {
	git ls-files -z -- "$1" | tr '\0' '\n' | sed "s|^$1/||" | LC_ALL=C sort
}

copies=0
for copy in .agents/skills/*; do
	[ -e "$copy" ] || [ -L "$copy" ] || continue
	copies=$((copies + 1))
	name="${copy#.agents/skills/}"
	source=".claude/skills/$name"
	if [ -L "$copy" ] || [ ! -d "$copy" ]; then
		problem "$copy is not a directory; copy $source into it"
		continue
	fi
	if [ -L "$source" ] || [ ! -d "$source" ]; then
		problem "$copy has no source directory $source"
		continue
	fi
	copy_files="$(tracked "$copy")"
	source_files="$(tracked "$source")"
	if [ "$copy_files" != "$source_files" ]; then
		problem "$copy and $source track different files:"
		diff <(printf '%s\n' "$source_files") <(printf '%s\n' "$copy_files") | sed -n 's/^</  only in source:/p; s/^>/  only in copy:/p' >&2 || true
		continue
	fi
	while IFS= read -r file; do
		[ -n "$file" ] || continue
		if [ -L "$copy/$file" ] || [ ! -f "$copy/$file" ]; then
			problem "$copy/$file is not a regular file"
		elif ! cmp -s "$source/$file" "$copy/$file"; then
			problem "$copy/$file differs from $source/$file; copy it again"
		fi
	done <<<"$copy_files"
done

if [ "$copies" -eq 0 ]; then
	problem "no skills under .agents/skills; remove this check with the last copy"
fi
exit "$fail"
