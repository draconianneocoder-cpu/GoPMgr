#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Fail when a tracked Go module that replaces the root module with this
# checkout, such as a spike, no longer resolves its packages. Raising a
# version in the root go.mod can leave such a module's own go.mod and go.sum
# behind, and nothing else in the repository builds it.
#
# This resolves packages and their tests; it does not compile them. It writes
# nothing, and needs only modules that the root's `go mod download` fetches
# when the module versions agree.

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
export GOWORK=off GOFLAGS=-mod=readonly

# Print the directory of each tracked module that replaces the root module.
linked_modules() {
	git ls-files -z -- '*go.mod' | python3 -c '
import json, os, subprocess, sys

def read(path):
    return json.loads(subprocess.check_output(["go", "mod", "edit", "-json", path]))

root = read("go.mod")["Module"]["Path"]
for path in sys.stdin.read().split("\0"):
    if os.path.basename(path) != "go.mod":
        continue
    if any(r["Old"]["Path"] == root for r in read(path).get("Replace") or []):
        print(os.path.dirname(path))
'
}

modules="$(linked_modules)"
if [ -z "$modules" ]; then
	echo "linked-modules: no tracked module replaces the root module; remove this check if that is intended" >&2
	exit 1
fi

fail=0
while IFS= read -r dir; do
	# go list reads only the files for one system, so ask for each supported one.
	for goos in darwin linux windows; do
		if ! output="$(cd "$dir" && CGO_ENABLED=1 GOOS="$goos" go list -deps -test ./... 2>&1)"; then
			echo "linked-modules: $dir does not resolve for $goos:" >&2
			printf '%s\n' "$output" | grep -E '^go: |: ' >&2 || printf '%s\n' "$output" >&2
			echo "linked-modules: run 'GOWORK=off go mod tidy' in $dir and commit the result" >&2
			fail=1
			break
		fi
	done
done <<<"$modules"
[ "$fail" -eq 0 ] || exit 1

echo "linked-modules: $(printf '%s\n' "$modules" | wc -l | tr -d ' ') linked module(s) resolve for macOS, Linux and Windows"
