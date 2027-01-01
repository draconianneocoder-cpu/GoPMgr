<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Error Handling

How GoPMgr represents, wraps, surfaces, and tests errors across the Go
backend and the Svelte frontend. See [STYLE.md](STYLE.md) for general code
style and [TESTING.md](TESTING.md) for verification gates.

## Go: sentinel errors

Every package that has recoverable, callable-specific failure modes
declares typed sentinel errors with `errors.New`, scoped by package-name
prefix, e.g.:

```go
var ErrNoProject = errors.New("db: no project initialised in this file")
var ErrBadDEK = errors.New("crypto: DEK must be exactly 32 bytes")
var ErrCycle = errors.New("dag: graph contains a cycle")
```

Callers check them with `errors.Is`, never with string comparison on
`err.Error()`. Sentinels currently exist in `internal/agile`, `internal/auth`,
`internal/charts/{dag,flow}`, `internal/crypto`, `internal/db` (one per
entity: `ErrNoChart`, `ErrNoDocument`, `ErrNoBaseline`, `ErrNoScenario`, ...),
`internal/documents`, `internal/update`, `internal/users`, `internal/analytics`
(`ErrRecordTooLarge`, `ErrParquetMemory`, `ErrRollupOverflow`),
`internal/charts` (`ErrEngineNotImplemented`), and
`internal/desktop/app_projects.go` (`ErrProjectRequiresEncryptionMigration`,
`ErrRecoveryCodesRequireReissue`). For a current list, run
`go doc -short ./internal/<pkg>` and look for `var Err…`.

**Wrapped sentinels must still match `errors.Is`.** When a sentinel crosses
a package boundary, wrap it with `%w`, not `%v`:

```go
return fmt.Errorf("open project: %w", db.ErrNoProject)
```

A regression test should assert the wrapped case specifically (see
`TestIsEngineNotImpl` in `internal/charts/pdfrender` for the pattern) —
a string-based check would pass against both correct and broken code and
prove nothing.

## Go: error wrapping for context

Standard path: `fmt.Errorf("context: %w", err)`. Every returned error should
read as a sentence fragment describing the failed operation, lower-case,
no trailing punctuation, per Go convention.

## Go: structured reports for self-heal / diagnostics

Recoverable paths that the UI needs to introspect (not just display) use
`internal/debug.Wrap(err, "CONTEXT_TAG")`, which captures a timestamp,
call-site `file:line`, and a stack trace into an `ErrorReport`, then
`.ToError()` converts it back into a plain `error` for normal plumbing.
`context` is a short upper-case tag (`BACKUP_SNAPSHOT_FAILED`,
`CERT_BUNDLING_FAILED`, ...). Every `Wrap` call with a non-nil error logs one
line, with the tag and call site, to the persistent log file, so a self-heal
failure is diagnosable from `logs/` without reproducing it.

The structured report does not reach the UI: Wails passes the plain error
message, and no frontend code matches a tag. Its one user-facing route is
`debug.Capture`, which keeps recent reports in memory for
`App.GenerateBugReport` (`internal/desktop/app_projects.go`). The
`ErrorReport` struct has `json` tags, but no App method returns one.

Use `debug.Wrap` for: database repair/snapshot paths, anything the user
might need to send a log excerpt about. Use plain `fmt.Errorf` wrapping for
everything else — most of the codebase.

## Go: fail-soft vs fail-hard

Stakeholder saves are fail-hard across both the write and project-scoped
readback: they share one transaction, readback failure rolls back, and success
is returned only after commit. Errors wrap the failing operation while retaining
the original cause. See [stakeholder save evidence](testing/editor-save-atomicity.md#stakeholder-save-atomicity)
for rollback, retry and exact-money checks and commit-error limits.

Resource-calendar saves use the same write/readback/commit contract. Their
database writer rejects cross-project ID collisions with `ErrNoResourceCalendar`
without updating the foreign row; ordinary saves cannot transfer ownership.
See [calendar save evidence](testing/editor-save-atomicity.md#resource-calendar-save-atomicity) for
JSON decoding, rollback, retry, compatibility and commit-error limits.

GoPMgr distinguishes operations where a failure should degrade gracefully
from operations where it must abort:

- **Fail-soft** (degrade and continue): a chart in a combined report.
  If one chart fails to render, `documents.BuildCombinedReport` draws a
  placeholder in its place rather than failing the whole report.
- **Fail-hard** (abort and surface): anything touching the encryption
  migration path (`MigratePlaintextToEncrypted`), path confinement
  (`projectPathFor`), or account/session state. These reject early and
  return a typed error rather than attempting a partial operation. PDF/A
  tagging is fail-hard too since 2026-12-08: a PDF that cannot be made
  PDF/A-2u fails its export, signed or not, because every GoPMgr PDF claims
  to be archival.

When adding a new operation, default to fail-hard; only make a path
fail-soft when a partial/degraded result is genuinely more useful to the
user than an error, and say so in a comment (see `documents.BuildCombinedReport`
for an example).

## Go: user-facing error string convention (ST1005 exception)

`.golangci.yml` disables `staticcheck`'s `ST1005` (Go convention: error
strings should not be capitalized) for exactly the error strings meant to
reach the UI verbatim, e.g. `ErrRecoveryCodesRequireReissue`
(`"Create new recovery codes before encrypting this database. ..."`).
These are a **contract** — some are matched by frontend code (for example
`CreateAccount.svelte` on "administrator privileges", `Login.svelte` on
"account is disabled" and "Set your own password", `AdminPanel.svelte` on "the account was
deleted", `RecoveryReset.svelte` on "older version of GoPMgr", and
`ProjectRepairPanel.svelte` on "the project was closed", and `chart-conflict.svelte.ts` on "changed in another
window" and "db: chart not found", REL-04, and `stale-save.svelte.ts` on "changed in another window", "deleted in another
window" and three "not found" texts, PROJ-10), so don't reword an existing user-facing error string without
grepping the frontend for a literal match first. A chart save refused as stale or as deleted opens the
reload-or-overwrite prompt instead of an editor's `Save failed: …` status. For every other record, return
`db.RecordChanged` or `db.RecordDeleted`; the form passes the error to its `StaleSave`, which shows `StaleSaveNotice`.

## Go: what NOT to do

- No `panic`/`recover` as control flow. `panic` is reserved for programmer
  errors (nil dereference, index out of range) that `go vet`/tests should
  catch before release, not for expected failure modes.
- No swallowing errors with a bare `_ = err` outside of `defer`-cleanup
  contexts (`defer file.Close()` is the one broadly accepted exception;
  `errcheck`'s `_test.go` exclusion covers test cleanup similarly).
- No comparing errors with `==` or matching on `err.Error()` substrings;
  always `errors.Is`/`errors.As` against a sentinel.

## Frontend (Svelte): async error handling

Every Wails call happens inside `try/catch` in an `onMount(async () => ...)`
or an event handler; there is no global unhandled-rejection handler this
relies on. Two patterns, chosen by whether the failure is expected:

- **User-visible failure** — catch, then call the shared `showToast(message,
  'error')` helper so the user sees what happened. Used for anything the
  user directly triggered (save, delete, create, export).
- **Expected/optional-feature absence** — catch and silently fall back
  (e.g. an older backend binary without a newer Wails method bound):
  ```ts
  try {
    agileEnabled = await desktopApi.AgileEnabled();
  } catch {
    // Older binary without the Agile bindings — feature stays hidden.
    agileEnabled = false;
  }
  ```
  Always leave a comment explaining *why* the catch is silent — a bare
  `catch {}` with no comment is a code-review flag, not a pattern to copy.

User-facing errors accumulated during a form/editor session are held in
`let error = $state('')` and rendered inline, per the Svelte conventions in
[DEVELOPER_HANDBOOK.md](DEVELOPER_HANDBOOK.md) §10.3.

For guarded sprint saves, the registered callback also forwards that same
message by throwing an `Error` when the boolean save result is `false`.
The autosave coordinator catches it and the foreground Save/Discard/Cancel
dialog displays it. Manual saves retain their inline handling. A refusal
without a specific message keeps the coordinator's generic fallback; neither
failure path advances the saved baseline or permits navigation. See
[sprint guard error evidence](testing/editor-guard-errors.md#sprint-save-errors-in-the-foreground-guard).

The work-item editor uses the same forwarding contract for guarded saves.
Its callback first refuses absent or busy drafts, so a pending deletion cannot
re-report an earlier save error. Manual saves still return a boolean and render
their error inline. See [work-item guard evidence](testing/editor-guard-errors.md#work-item-errors-in-the-exit-guard).

Stakeholder saves use the same adapter: absent or busy drafts refuse without
forwarding a retained message; an attempted save that returns `false` forwards
its existing nonempty validation or backend error. Exact-money safeguards and
manual boolean save handling are unchanged. See
[stakeholder guard evidence](testing/editor-guard-errors.md#stakeholder-errors-in-the-exit-guard).

## Testing error paths

- Sentinel errors get a table-driven test asserting the wrapped case
  (`fmt.Errorf("...: %w", sentinel)` still satisfies `errors.Is`), not just
  the bare sentinel — see §"Go: sentinel errors" above.
- `internal/exportsafe` and similar defensive helpers have a unit test per
  dangerous input class, not just the happy path.
- Confinement/validation errors (`projectPathFor`, `encryptedDSN`'s `?`/`#`
  rejection) get an explicit regression test asserting the rejection, not
  just a manual check — see `project_path_confinement_test.go` and
  `TestEncryptedDSNRejectsAmbiguousPath`.

## See also

- [SECURITY.md](SECURITY.md) — secrets must never appear in an error string
  or log line (DEKs, passwords, recovery codes, SQLCipher keys).
- [code-map/app-api.json](../code-map/app-api.json) — every Wails `App` method
  with its return signature, most of which end in `error`. Generated by
  `make code-map` and kept current by `make verify`.
