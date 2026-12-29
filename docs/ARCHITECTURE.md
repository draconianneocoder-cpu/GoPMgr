<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Architecture

GoPMgr is a local-first project controls desktop application for
technical, engineering, IT, construction, and administrative teams. The
application is intentionally offline-capable: project data, generated
documents, certificates, exports, and user account metadata live on the
local machine.

For what is implemented, open or unverified today, see
[STATUS.md](STATUS.md).

## Runtime Shape

- Backend: Go, exposed to the desktop UI through Wails v3 (3.2.0).
- Frontend: Svelte 5 and TypeScript, bundled by Vite.
- Persistence: SQLite-compatible databases, with SQLCipher support for
  encrypted per-project `.gopmgr` files.
- Documents: Go PDF/DOCX/ODT/XLSX/iCal renderers. PDF renderers draw
  through `internal/pdfdoc`; PDF/A-2u and PAdES support are implemented in
  Go (`internal/pdfmeta`, `internal/signing`; see
  [ADR-006](design/ADR-006-pdfa-2u-archival-format.md)).
- Build: `make build` runs `scripts/wails-build.sh`, which drives the
  reviewed Wails v3 Taskfiles with the task-local `wails3` CLI pinned to
  3.2.0. The frontend is built into `frontend/dist` and embedded by the root
  `main.go` through `go:embed`; the backend is compiled with CGO.

## Data Layout

On first run GoPMgr creates a private application data root selected for the
current platform. The application records the resolved location in its startup
diagnostics. A configured XDG data location overrides the default where
supported:

```text
<data-root>/
  system.db
  large-task.lock    (empty; do not delete it while GoPMgr is open)
  <username>/
    projects/
    certs/
    exports/
```

Supported legacy data roots are copied into the current root on first launch
after an upgrade (`users.MigrateLegacyRoot`). The migration is non-destructive.

`system.db` stores local users, Argon2id password hashes, recovery-code
metadata, and wrapped data-encryption keys. Per-project `.gopmgr`
databases store the actual project records, charts, documents,
stakeholders, agile data, timeline data, and audit material.

The main project database model is deliberately compact. Chart and
document records use discriminator columns and JSON payloads so new
kinds can be added through registries without multiplying table
families.

The Wails-facing App layer treats the project returned by `GetProject` as the
open-project boundary. Chart, schedule-baseline, document, stakeholder, and
resource-calendar operations that accept bare record IDs verify their
`project_id` before use; combined-report
resolution applies the same rule to selected documents and linked charts.
These checks remain necessary even though the intended file model contains one
project row, because malformed or legacy same-file multi-project state must not
cross project boundaries.

Resource-calendar saves also enforce ownership in the database writer: an
existing calendar ID cannot move projects or update a foreign project's row.
The guarded write and project-scoped readback share one transaction, with success
returned only after commit. This save operation is not a calendar-transfer API.

## Important Packages

- `main.go` (repo root): embeds `frontend/dist` and calls `desktop.Main`.
  It stays at the root because the Wails build expects the main package
  there and `go:embed` cannot reach a parent directory; it holds nothing
  else.
- `internal/desktop`: the Wails-bound `App` (window, menu, lifecycle) and
  the CLI/headless modes. Its `app_*.go` files group the frontend API by
  domain: account/session flow, project lifecycle, documents, charts, cost
  control, export, administration. They authorize, translate wire formats
  and delegate to the other `internal/` packages. `code-map/app-api.json`
  lists every exported method.
- `internal/users`: Local account store, Argon2id authentication,
  recovery codes, and wrapped DEK handling.
- `internal/db`: Project database schema, migrations, CRUD, backup,
  repair, audit, and SQLCipher migration helpers.
- `internal/sqlitedriver`: Central SQLite/SQLCipher driver registration.
- `internal/crypto`: AES-GCM utilities, key wrapping, X.509/RSA signing,
  and detached CMS helpers for PAdES.
- `internal/rfc3161`: fail-closed RFC 3161 timestamp-authority client for
  the signing pipeline.
- `internal/signing`: GnuPG detached-signature and PAdES PDF-signing
  workflows; composes `internal/crypto` and `internal/rfc3161` into
  PAdES-T exports.
- `internal/pdfmeta`: PDF incremental updates for XMP, output intents,
  and PAdES signature embedding.
- `internal/documents`: Document registry, default content, combined
  reports, and bespoke PDF renderers.
- `internal/charts`: Chart taxonomy, layout engines, and vector PDF
  renderers.
- `internal/kernel`: CPM scheduling, dependencies, constraints,
  baselines, EVM, resource calculations, and Monte Carlo schedule-risk
  simulation.
- `internal/calendar`: country-keyed holiday, workday, and timezone
  lookups, consumed by CPM date anchoring and iCal export.
- `internal/money`: exact monetary arithmetic in integer minor units
  (`math/big.Rat` for rate x quantity and `math/big.Int` for aggregates),
  with explicit range errors on checked arithmetic and aggregates; legacy
  conversion helpers retain their documented sign-preserving saturation.
- `internal/analytics`: in-memory portfolio rollups with exact minor-unit
  totals, and bounded CSV/TSV/TXT/JSON/NDJSON/Parquet data import, in Go
  (DuckDB was retired on 2026-11-02).
- `internal/export`: PDF, PDF/A, DOCX, ODT, XLSX, iCal, MSPDI, and Monte
  Carlo risk-report export paths.
- `internal/reporting`: application-level combined-report preflight, PDF
  assembly, and provenance-manifest output over an already-open project DB.
- `internal/exportsafe`: neutralizes user-controlled values written to
  CSV/TSV exports against spreadsheet formula injection.
- `internal/templates`: Launchpad seeding rules, an embedded table in JDM layout evaluated in Go.
- `internal/agile` and `internal/sigma`: Agile/software development and
  process excellence feature packs.
- `frontend/src`: Svelte application shell, global CSS, session store,
  Wails bridge types, and route/UI logic.

## Security Architecture

Authentication uses Argon2id PHC strings. The current encryption-at-rest
design keeps `system.db` plaintext enough to support login bootstrap,
but stores only password hashes, recovery metadata, and wrapped DEKs.
Project databases can be SQLCipher-encrypted with a per-user DEK. The
DEK is wrapped by the login password and by each valid recovery code so
password recovery can preserve encrypted projects.

`internal/sqlitedriver` compiles the SQLCipher-capable driver from the
runtime-only source copy under `third_party/go-sqlcipher`: the go-sqlcipher
v4.4.2 Go bindings with the SQLCipher 4.22.0 engine (SQLite 3.55.0; upgraded
2026-11-10, refreshed to 4.22.0 on 2026-12-23). The upgrade did not alter keys, schemas, journal mode, database
format, or existing Go driver signatures. A page that fails to decrypt puts
its connection into a permanent error state, so repair rebuilds on a fresh
connection. `VACUUM INTO` copies an index without comparing it with its table,
so repair then rebuilds the copy's indexes. Failed COMMITs attempt
rollback. A failed driver-transaction ROLLBACK uses the same cleanup rule: connections
whose transaction remains active are refused and evicted, while already-rolled-back
connections stay usable. See the [COMMIT](testing/sqlcipher-cleanup-corrections.md#failed-commit-cleanup-evidence)
and [ROLLBACK](testing/sqlcipher-cleanup-corrections.md#explicit-rollback-cleanup-evidence) evidence.

The account writer owns manual `BEGIN IMMEDIATE` transactions separately.
Failed raw rollback disposes its connection before pool release and preserves
the operation error alongside cleanup diagnostics. See
[account cleanup evidence](testing/account-transaction-cleanup.md).

Project encryption migration uses `sqlcipher_export` into a temporary
encrypted sibling, verifies the destination, keeps the plaintext
source as `<project>.pre-encryption.bak` until the user deletes it from
Project Settings, and publishes the encrypted database only after
integrity checks pass.

## Frontend Architecture

The frontend is a desktop application UI, not a marketing site. It
should remain dense, utilitarian, and optimized for repeated project
management work. The frontend calls the backend through generated Wails v3
bindings (`frontend/bindings/gopmgr/internal/desktop`), exported by
`frontend/src/lib/desktop-api.ts`, which turns a Go method's `RuntimeError`
into a `BackendError` whose text is the method's message. Regenerate the bindings whenever a bound
`App` method is added or changed; there is no hand-written declaration file
to keep aligned. `desktop-dtos.ts` normalizes nullable collections for the
editor views, and `desktop-runtime.ts` adapts runtime events.

Svelte runes belong in `.svelte`, `.svelte.ts`, or `.svelte.js` files.
The runtime smoke gate exists because some Svelte load-time failures are
not caught by TypeScript or Vite build alone.

## Release Architecture

`scripts/check-release.sh` is the release gate. It verifies configuration,
installer tool pins, required font assets, the Windows installer scaffold,
version consistency, REUSE/SPDX compliance (the `reuse` CLI is required;
the gate fails if it is missing), vendored engine advisories (online), frontend budget and
stability, frontend runtime smoke, memory-safety checks, Go race tests,
production build, encrypted-database create/open/migrate/backup behavior,
the Linux GTK 4/WebKitGTK 6.0 runtime target, release-claim scope, strict
PDF/A-2u validation, and local PAdES validation.

Generated embed output under `frontend/dist` (repo root) is build output
embedded by the root `main.go`. `make build` regenerates it as needed.

## Proposed directions

Two 2026-10-28 designs are recorded here as proposals. The maintainer
approved each direction in principle. Implementation has not started. The
test plans have not been run.

Tiered hardware security keys would add optional FIDO2 USB sign-in for local
users, and a separate administrator-enforced FIPS 140-3 key requirement. The
capability belongs to the trusted host. Accepted
[ADR-001](design/ADR-001-database-encryption-at-rest.md),
[ADR-004](design/ADR-004-administrator-access-to-user-data.md), and
[ADR-005](design/ADR-005-super-administrator-and-succession.md) remain the
authority for current storage, escrow, and succession. See the
[proposed ADR](design/ADR-TBD-TIERED-SECURITY-KEY-POLICY-v4.md).

A provider-neutral integration framework would add an opt-in connection layer
for external work-management systems. SQLCipher remains the authoritative
store. The Go calculation kernel remains the calculation authority. ADR-011
gates remain in force. DuckDB was retired on 2026-11-02.
C-00 stays design review. C-01 and later packages are not authorized. See the
[proposed ADR](design/ADR-TBD-provider-neutral-integration-framework.md).
