<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Style

GoPMgr favors conservative, explicit, locally testable code. Match the
existing package patterns and keep edits scoped to the behavior being
changed.

## Repository Conventions

- Every tracked file needs SPDX metadata or a `REUSE.toml` annotation.
- Go files use `gofmt`; shell scripts use `set -eu` when practical.
- Keep public release claims tied to gates that actually verify them.
- Avoid unrelated refactors in feature or fix commits.
- Prefer explicit file and hunk staging in a dirty worktree.

## Go

- Keep domain logic in `internal/...` packages and Wails orchestration in
  `internal/desktop` (the bound `App`). The root `main.go` only embeds the
  frontend and calls `desktop.Main`; the main package stays at the repo
  root, which the reviewed `build/*/Taskfile.yml` steps build (`go build .`).
- Return contextual errors with `%w` where callers can use wrapping.
- Keep database writes transactional when multiple records or files must
  change together.
- Use existing DB helpers, repair patterns, and migration style before
  adding new abstractions.
- Do not bypass `internal/sqlitedriver` for SQLite handles. It centralizes
  the SQLCipher-capable driver.
- Prefer deterministic order in exported data and tests.

## Frontend

- Use Svelte 5 and TypeScript patterns already present in `frontend/src`.
- Keep desktop workflows dense, clear, and operational. Avoid
  marketing-page composition for app screens.
- Call the backend through `frontend/src/lib/desktop-api.ts`, which exports
  the generated bindings in `frontend/bindings/` and turns a Go error into a
  `BackendError` that reads as its message, so `${e}` needs no prefix trimming. Regenerate them when an
  exported App method or its doc comment changes; never hand-edit them or
  restore the old `window.go` declarations.
- Put Svelte runes only in Svelte-aware files: `.svelte`, `.svelte.ts`,
  or `.svelte.js`.
- Validate important UI changes with runtime smoke or browser testing, not
  only type checks.
- Do not `bind:checked` a checkbox or `bind:value` a `<select>` to a stored
  field that may be missing. Svelte writes the input's state (unchecked, or
  the first option) into a missing field on mount, so an editor saves a
  chart the user did not change. Show the effective default one way
  (`checked={x ?? false}`, `value={x || 'low'}`) and write in `onchange`.
- Give Chart.js a `$state.snapshot` of reactive data; it writes into its
  data arrays, which Svelte state proxies refuse.
- Put interface text in `frontend/src/lib/i18n/messages/en.ts` and show it
  with `t('key')`, never as literal text in markup; full sentences with
  `{placeholders}`, never joined fragments. `hardcoded-text.test.ts` fails
  when a component gains literal text. Format dates and numbers with
  `formatDate`, `formatTime`, and `formatNumber` from `i18n.svelte.ts`.
- Keydown handlers that act on Enter ignore events whose `isComposing` is
  true, so confirming a Japanese or Korean input-method conversion never
  submits or saves.

## Documentation

- Keep docs factual and current with code. If a feature is only designed,
  say so. If it is gated, name the gate.
- Prefer commands that exist in `Makefile` or scripts.
- Do not duplicate long generated outputs. Summarize evidence and point to
  the command.
- Root project docs use `GFDL-1.3-or-later` SPDX metadata.

## Security-Sensitive Code

- Treat authentication, recovery, encryption, signing, database repair,
  and export validation as security-sensitive.
- Add regression tests before changing key wrapping, recovery-code reset,
  SQLCipher open/migration logic, PDF signing, or release gates.
- Zero sensitive in-memory material where the surrounding code already
  does so, and avoid logging secrets, raw keys, passwords, recovery codes,
  certificate private keys, or SQLCipher key material.
