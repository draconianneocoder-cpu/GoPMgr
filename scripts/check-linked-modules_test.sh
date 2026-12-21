#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Runs check-linked-modules.sh, copied into throwaway Git repositories,
# against a linked module that resolves and each way one can stop resolving.
# The fixtures replace every dependency with a local directory, so no case
# uses the network.

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/linked-modules-test.XXXXXX")"
trap 'rm -rf "$work"' EXIT

fail() {
	echo "FAIL: $*" >&2
	exit 1
}

# A root module that needs dep v1.1.0, and a spike linked to it that agrees.
fixture() {
	local repo="$work/$1"
	mkdir -p "$repo/scripts" "$repo/dep" "$repo/spikes/demo"
	cp "$ROOT/scripts/check-linked-modules.sh" "$repo/scripts/"
	printf 'module example.test/dep\n\ngo 1.21\n' >"$repo/dep/go.mod"
	printf 'package dep\n' >"$repo/dep/dep.go"
	cat >"$repo/go.mod" <<-'EOF'
		module example.test/app

		go 1.21

		require example.test/dep v1.1.0

		replace example.test/dep => ./dep
	EOF
	printf 'package app\n\nimport _ "example.test/dep"\n' >"$repo/app.go"
	cat >"$repo/spikes/demo/go.mod" <<-'EOF'
		module example.test/app/spikes/demo

		go 1.21

		require example.test/app v0.0.0

		require example.test/dep v1.1.0 // indirect

		replace (
			example.test/app => ../..
			example.test/dep => ../../dep
		)
	EOF
	printf 'package demo\n\nimport _ "example.test/app"\n' >"$repo/spikes/demo/demo.go"
	git -C "$repo" init -q
	git -C "$repo" add -A
	printf '%s\n' "$repo"
}

# Expect an exit status and a message, so a broken fixture cannot pass for
# the fault it was meant to show.
expect() {
	local want="$1" message="$2" repo="$3" got=0 output
	output="$(bash "$repo/scripts/check-linked-modules.sh" 2>&1)" || got=$?
	if [ "$got" -ne "$want" ] || [[ "$output" != *"$message"* ]]; then
		fail "$(basename "$repo"): want exit $want with '$message', got exit $got: $output"
	fi
}

repo="$(fixture current)"
expect 0 "1 linked module(s) resolve" "$repo"

repo="$(fixture root-moved-ahead)"
(cd "$repo" && go mod edit -require example.test/dep@v1.2.0)
expect 1 "updates to go.mod needed" "$repo"

# Only one system's files import the missing package.
for goos in darwin linux windows; do
	repo="$(fixture "missing-on-$goos")"
	printf 'package demo\n\nimport _ "example.test/absent"\n' >"$repo/spikes/demo/demo_$goos.go"
	expect 1 "does not resolve for $goos" "$repo"
done

repo="$(fixture missing-in-test)"
printf 'package demo\n\nimport _ "example.test/absent"\n' >"$repo/spikes/demo/demo_test.go"
expect 1 "example.test/absent" "$repo"

repo="$(fixture none-linked)"
git -C "$repo" rm -q --cached spikes/demo/go.mod
expect 1 "no tracked module replaces the root module" "$repo"

echo "check-linked-modules: self-test passed"
