#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later

set -eu
cd "$(dirname "$0")/.."

fail=0

# Two compilers check the same sources. typescript-eslint and svelte-check's
# default mode still need the TypeScript 6 API; TypeScript 7 support in
# svelte-check is experimental, so it runs beside that check, not instead of it.
for compiler in ts6 ts7; do
	if ! (cd frontend && npm run "check:$compiler"); then
		echo "frontend-stability: svelte-check ($compiler) must be clean, including warnings." >&2
		fail=1
	fi
done

if ! (cd frontend && npm run test:bug-report-regressions); then
	echo "frontend-stability: bug report regression checks must pass." >&2
	fail=1
fi

# Node 26 exposes a process-wide Web Storage implementation that can shadow
# jsdom's per-test localStorage. Enable the Node behavior even on older
# developer runtimes; Vitest must explicitly disable it for worker processes.
if ! (
	cd frontend
	NODE_OPTIONS="${NODE_OPTIONS:+$NODE_OPTIONS }--experimental-webstorage" npm test
); then
	echo "frontend-stability: component/unit tests (vitest) must pass." >&2
	fail=1
fi

if rg -n --glob '!*.test.ts' --glob '!*.spec.ts' \
	"(^|[^.A-Za-z0-9_$])localStorage(\\.|\\[)" frontend/src >/dev/null; then
	echo "frontend-stability: frontend browser storage must use window.localStorage, not Node's process global." >&2
	rg -n --glob '!*.test.ts' --glob '!*.spec.ts' \
		"(^|[^.A-Za-z0-9_$])localStorage(\\.|\\[)" frontend/src >&2
	fail=1
fi

if rg -n "^import \\* as XLSX from ['\"]xlsx['\"];" frontend/src/lib/components/sigma >/dev/null; then
	echo "frontend-stability: Sigma views must lazy-load xlsx instead of statically importing it." >&2
	rg -n "^import \\* as XLSX from ['\"]xlsx['\"];" frontend/src/lib/components/sigma >&2
	fail=1
fi

if rg -n "on:[a-zA-Z][a-zA-Z0-9_-]*=" frontend/src/lib/components/sigma >/dev/null; then
	echo "frontend-stability: Sigma components must use Svelte 5 callback props/event attributes, not deprecated on: directives." >&2
	rg -n "on:[a-zA-Z][a-zA-Z0-9_-]*=" frontend/src/lib/components/sigma >&2
	fail=1
fi

if rg -n "createEventDispatcher" frontend/src/lib/components/sigma >/dev/null; then
	echo "frontend-stability: Sigma components must use Svelte 5 callback props instead of createEventDispatcher." >&2
	rg -n "createEventDispatcher" frontend/src/lib/components/sigma >&2
	fail=1
fi

for action in openFiveWhys addCause; do
	if rg -n "onclick=.*$action" frontend/src/lib/components/sigma/SigmaFishbone.svelte >/dev/null &&
		! rg -n "onkeydown=.*$action" frontend/src/lib/components/sigma/SigmaFishbone.svelte >/dev/null; then
		echo "frontend-stability: clickable Sigma SVG action '$action' must share a keyboard activation handler." >&2
		fail=1
	fi
	if rg -n "onclick=.*$action" frontend/src/lib/components/sigma/SigmaFishbone.svelte >/dev/null &&
		! rg -n "role=\"button\"" frontend/src/lib/components/sigma/SigmaFishbone.svelte >/dev/null; then
		echo "frontend-stability: clickable Sigma SVG action '$action' must expose button semantics." >&2
		fail=1
	fi
done

if rg -n "onclick=\\{\\(\\) => (openFiveWhys|addCause)" frontend/src/lib/components/sigma/SigmaFishbone.svelte >/dev/null &&
	! rg -n "activateSvgAction" frontend/src/lib/components/sigma/SigmaFishbone.svelte >/dev/null; then
	echo "frontend-stability: clickable Sigma SVG text must share keyboard activation handlers." >&2
	rg -n "onclick=\\{\\(\\) => (openFiveWhys|addCause)" frontend/src/lib/components/sigma/SigmaFishbone.svelte >&2
	fail=1
fi

exit "$fail"
