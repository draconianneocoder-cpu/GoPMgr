<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# GoPMgr Developer Handbook

**Architecture, development, testing, maintenance, security, and release
manual for GoPMgr developers and maintainers**

## Preface

### Purpose

GoPMgr is a local-first desktop application for project controls. It
combines a Go backend, a Wails v3 desktop shell, and a Svelte
5/TypeScript frontend. The application supports planning, scheduling,
earned-value management, resource analysis, charts, documents, local
encrypted project storage, open-format exports, PDF/A-2u output, and
optional PAdES signing.

This handbook explains how to work on that system safely.

It is written for:

- developers making backend or frontend changes;
- maintainers reviewing architecture and compatibility;
- contributors adding project-control features;
- developers working on database, encryption, export, or signing code;
- release maintainers;
- automated coding agents operating in the repository.

The handbook is deliberately more instructional than `STYLE.md`,
`TESTING.md`, or `AGENTS.md`. Those documents define focused rules. This
document explains how those rules fit together during real development
work.

### Source-of-truth hierarchy

When documentation conflicts, use the most direct executable evidence
available.

A practical hierarchy is:

1. current source code and schema;
2. tests that exercise the relevant behavior;
3. release/build scripts and CI gates;
4. accepted ADRs and architecture documents;
5. focused repository policies such as `SECURITY.md`,
    `ERROR_HANDLING.md`, `STYLE.md`, `TESTING.md`, and
    `DEPENDENCIES.md`;
6. this handbook;
7. historical notes, issues, and Git history.

Do not preserve a handbook statement merely because it is written here.
Correct the handbook when implementation or an accepted architectural
decision changes.

### How to use this handbook

For a new contributor, read Parts I and II before making architectural
changes. For routine work, use the task-oriented chapters in Parts III
and IV. For release-sensitive work, read Parts V and VI before
implementation rather than waiting until release validation fails.

The appendices provide command, invariant, and checklist references for
day-to-day work.

<a id="chapter-list"></a>

## Table of contents

- [Preface](#preface)
- [Part I — Getting Started](#part-i--getting-started)
  - [1. GoPMgr for Developers](#1-gopmgr-for-developers)
  - [2. Development Environment](#2-development-environment)
  - [3. Repository Tour](#3-repository-tour)
- [Part II — Architecture and System Boundaries](#part-ii--architecture-and-system-boundaries)
  - [4. Application Boundaries](#4-application-boundaries)
  - [5. Application State and Lifecycle](#5-application-state-and-lifecycle)
  - [6. Data Architecture](#6-data-architecture)
  - [7. Compatibility Contracts](#7-compatibility-contracts)
- [Part III — Implementing Changes](#part-iii--implementing-changes)
  - [8. Go Backend Development](#8-go-backend-development)
  - [9. Error Handling](#9-error-handling)
  - [10. Svelte Frontend Development](#10-svelte-frontend-development)
  - [11. Persistence and Migration Development](#11-persistence-and-migration-development)
  - [12. Adding or Changing a Feature](#12-adding-or-changing-a-feature)
- [Part IV — Engineering Assurance](#part-iv--engineering-assurance)
  - [13. Testing Strategy](#13-testing-strategy)
  - [14. Repository Verification](#14-repository-verification)
  - [15. Debugging and Troubleshooting](#15-debugging-and-troubleshooting)
  - [16. Concurrency and Resource Ownership](#16-concurrency-and-resource-ownership)
  - [17. Security Engineering](#17-security-engineering)
- [Part V — Documents, Export, and Signing](#part-v--documents-export-and-signing)
  - [18. Export Development](#18-export-development)
  - [19. PDF/A-2u](#19-pdfa-2u)
  - [20. PAdES Signing](#20-pades-signing)
- [Part VI — Maintenance and Release Engineering](#part-vi--maintenance-and-release-engineering)
  - [21. Dependency Maintenance](#21-dependency-maintenance)
  - [22. Documentation and ADRs](#22-documentation-and-adrs)
  - [23. Release Engineering](#23-release-engineering)
  - [24. Vulnerability Management](#24-vulnerability-management)
  - [25. Agent-Assisted Development](#25-agent-assisted-development)
- [Part VII — Contributor Workflow](#part-vii--contributor-workflow)
  - [26. Planning a Change](#26-planning-a-change)
  - [27. Implementing a Change](#27-implementing-a-change)
  - [28. Reviewing a Change](#28-reviewing-a-change)
  - [29. Validation Before Handoff](#29-validation-before-handoff)
- [Appendix A — Command Reference](#appendix-a--command-reference)
- [Appendix B — System Invariants](#appendix-b--system-invariants)
- [Appendix C — Development Checklists](#appendix-c--development-checklists)
- [Backend change](#backend-change)
- [Frontend change](#frontend-change)
- [Persistence change](#persistence-change)
- [Security-sensitive change](#security-sensitive-change)
- [PDF/signing change](#pdfsigning-change)
- [Release-sensitive change](#release-sensitive-change)
- [Appendix D — Troubleshooting Matrix](#appendix-d--troubleshooting-matrix)
- [Appendix E — Glossary](#appendix-e--glossary)
- [Appendix F — Related Repository Documentation](#appendix-f--related-repository-documentation)
- [Appendix G — Subject Index](#appendix-g--subject-index)

Use contents for reading order, [the subject index](#appendix-g--subject-index)
for alphabetical lookup and [the glossary](#appendix-e--glossary) for meanings and
distinctions.

------------------------------------------------------------------------

# Part I — Getting Started

## 1. GoPMgr for Developers

### 1.1 Runtime shape

GoPMgr has four primary runtime concerns:

1. **Desktop/UI boundary** — Wails exposes Go application methods to
    the Svelte frontend.
2. **Application and domain logic** — `internal/desktop/app_*.go` files
    coordinate UI-facing operations while reusable domain logic lives
    under `internal/`.
3. **Local persistence** — `system.db` stores account/bootstrap
    information; per-project `.gopmgr` databases store project data and
    may be encrypted with SQLCipher.
4. **Document and export pipelines** — Go packages generate project
    reports and open-format exports, including PDF/A-2u and optional
    PAdES-signed PDF output.

The application is intentionally offline-capable. Project data,
generated documents, certificates, exports, and local account metadata
live on the user's machine rather than requiring a hosted service.

### 1.2 Major technologies

The current repository uses:

- Go 1.27.5 or later;
- Wails v3.2.0;
- Svelte 5;
- TypeScript 6 and 7 ([why both](DEPENDENCIES.md#typescript-7-beside-typescript-6-2026-12-21));
- Vite 8;
- Node.js 26 in CI/release workflows;
- SQLite-compatible storage with SQLCipher support;
- CGO;
- Apache Arrow for Go, for Parquet import.

Version declarations in `go.mod`, `frontend/package.json`, release
workflows, and version-check scripts are authoritative.

### 1.3 Architectural principle

GoPMgr favors conservative, explicit, locally testable code.

A change should normally make the execution path easier — not
harder — to trace from:

``` text
Svelte interaction
    ↓
Wails-bound App method
    ↓
application orchestration
    ↓
focused internal package
    ↓
database / filesystem / renderer / exporter
    ↓
validated result
    ↓
frontend state or user-visible result
```

Do not add an abstraction merely because it is common in another
architecture. Add one when it solves a demonstrated GoPMgr problem and
leaves ownership clearer.

------------------------------------------------------------------------

## 2. Development Environment

### 2.1 Required baseline

A normal development checkout requires:

- Go 1.27.5 or later;
- **Wails v3.2.0** (the exact CLI version, not "latest");
- Node.js and npm;
- Python 3 for the build wrapper and metadata query helper;
- a C compiler and CGO-capable Go toolchain;
- platform dependencies required by Wails.

Install the matching Wails CLI:

``` sh
mkdir -p .tmp/wails-v3/bin
GOBIN="$PWD/.tmp/wails-v3/bin" go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
```

Do not use an arbitrary newer Wails CLI. The repository intentionally
verifies that runtime, CLI, and documentation pins remain synchronized.

Optional auxiliary lint tools use the explicit, task-local
[ADR-013 provisioning procedure](engineering/adr-013-provisioning.md), which
requires Python 3.11+. It does not provision runtime toolchains or change the
Make build/test contract.

### 2.2 Initial checkout setup

From the repository root:

``` sh
make tidy
make dev
```

`make tidy` runs `go mod tidy` and `npm --prefix frontend install`
together; it is the repository-sanctioned onboarding step rather than
running those commands separately.

For an existing development checkout, do not run dependency-mutating
commands automatically. Inspect `git status --short` first and
understand whether dependency metadata is expected to change.

### 2.3 Development mode

Use:

``` sh
make dev
```

or invoke the pinned CLI directly:

``` sh
.tmp/wails-v3/bin/wails3 dev -config build/config.yml
```

for Wails development mode with the Go backend and Svelte frontend.

### 2.4 Production build

Use:

``` sh
make build
```

The production build calls `scripts/wails-build.sh` and reviewed v3
Taskfiles. It generates bindings before building the frontend, embeds
`frontend/dist` through root `main.go`, and compiles with the `production`
tag and CGO. The wrapper reads product metadata from `build/config.yml`
(`info.version`) and preserves `GOPMGR_RELEASE_LDFLAGS` for release identity
and update-channel public-key injection. Run it on the native target OS:

```sh
GOOS=darwin GOARCH=arm64 bash scripts/wails-build.sh
```

Linux uses GTK 4 and WebKitGTK 6.0 (`libgtk-4-dev` and
`libwebkitgtk-6.0-dev` on Debian/Ubuntu), with no legacy backend tag.
The pinned npm `@wailsio/runtime` is 3.2.0. Source/build evidence is separate
from package or release qualification: macOS 27 and Ubuntu 26.04 execution
remain mandatory release gates (macOS 27 is the macOS minimum since 2026-12-08,
qualified on a Mac mini running it; Ubuntu 26.04 is the Linux minimum since
2026-11-09), and Windows
NSIS remains unqualified.

### 2.5 A first verification pass

After setup, a useful baseline is:

``` sh
make verify
```

`make verify` is the regular local repository gate. It is intentionally
broader than a single test command. It checks repository configuration
and packaging contracts, Wails/toolchain consistency, Go tests, code-map
currency, frontend stability, frontend build budgets, coverage-ledger
currency, and additional regression guards.

A successful `make verify` is not equivalent to the full release gate.

------------------------------------------------------------------------

## 3. Repository Tour

### 3.1 Top-level structure

``` text
main.go                 Embeds frontend/dist and calls desktop.Main (nothing else)
internal/desktop/       Wails-bound App, window/menu/lifecycle, CLI/headless modes
internal/               Domain and infrastructure packages
frontend/               Svelte 5 + TypeScript desktop UI
docs/                   User, design, release, and supporting documentation
scripts/                Shell validation, packaging, release, and repository checks
tools/                  Go development tools (code-map, config-check, sbom, notices, ...)
code-map/               Generated/checked architectural and API maps
build/                  Platform packaging inputs and build configuration
```

### 3.2 Application package (`internal/desktop`)

The main Go package stays at the repository root because the Wails build
expects it there and `go:embed` cannot reach `frontend/dist` from a
subdirectory. It contains only `main.go`, which embeds the frontend and
calls `desktop.Main`. Everything else moved to `internal/desktop` on
2026-11-03.

`internal/desktop/app_*.go` files form the Wails-facing application
layer. Every exported `App` method is frontend API
(`desktopApi.<Method>` through generated bindings), listed in `code-map/app-api.json`;
keep helpers unexported or package-level. These files may:

- validate bridge input;
- obtain the current authenticated user or project state;
- coordinate one or more focused internal packages;
- translate internal results into bridge-safe values;
- return user-facing or structured errors.

They should not become a second domain layer.

When an operation is reusable outside one Wails method, complex enough
to require its own tests, or naturally belongs to a domain, prefer a
focused package under `internal/`.

### 3.3 Important internal packages

`internal/` holds 38 top-level directories. `internal/desktop` is described
above; `internal/sigma` counts once here although it holds five subpackages
(see its note below). The tables group the rest by concern; regenerate this
list from `ls internal/` and `code-map/package-dependencies.json` if it drifts.

**Accounts, security, and persistence**

| Package | Responsibility |
| --- | --- |
| `internal/users` | Local multi-user accounts, per-user data directories, recovery-code metadata, wrapped DEKs |
| `internal/auth` | Argon2id password hashing and constant-time verification |
| `internal/db` | Project schema, migrations, CRUD, backup, repair, audit, SQLCipher migration helpers |
| `internal/sqlitedriver` | Central SQLite/SQLCipher driver registration |
| `internal/crypto` | AES-256-GCM utilities, key wrapping, X.509/RSA signing, detached CMS helpers |
| `internal/rfc3161` | Fail-closed RFC 3161 timestamp-authority client for the signing pipeline |
| `internal/signing` | GnuPG detached-signature and PAdES PDF-signing workflows |
| `internal/debug` | Structured diagnostic reports for repair/self-heal paths (`debug.Wrap`) |

**Documents, charts, and export**

| Package | Responsibility |
| --- | --- |
| `internal/pdfmeta` | Byte-level PDF metadata: XMP packet construction, incremental updates, PAdES embedding |
| `internal/pdfdoc` | The drawing surface for GoPMgr's PDF renderers: wraps go-pdf/fpdf so every string reaches it in a form the embedded fonts can draw |
| `internal/documents` | Document taxonomy (25 kinds), schemas, templates, validation, bespoke PDF/DOCX/ODT renderers |
| `internal/charts` | Taxonomy and dispatch for 22 chart/diagram types, layout engines, vector PDF renderers |
| `internal/export` | Converts internal data models to PDF/A, DOCX, ODT, XLSX, CSV, iCal, MSPDI, risk-report output |
| `internal/exportfs` | Publishes user-requested exports without silently replacing an existing artifact; shared file-safety policy for primary PDFs and generated sidecars |
| `internal/filelock` | A lock on a file that one process at a time can hold and that the system gives back when the process ends. Open copies of GoPMgr take turns with large tasks through it (`internal/desktop/heavy_queue.go`) |
| `internal/privatefs` | Creates files and folders that only the user can open. Use it for anything outside the data folder: Windows ignores the modes `0600` and `0700` |
| `internal/reporting` | Combined-report preflight, assembly, provenance output |
| `internal/exportsafe` | Spreadsheet-formula-injection neutralization (CWE-1236) for CSV/TSV |
| `internal/fonts` | Embedded TrueType font management for generated PDFs |
| `internal/admin` | Administrative Pack: document control, secure archiving, signature-event logging |

**Scheduling, cost, and analytics**

| Package | Responsibility |
| --- | --- |
| `internal/kernel` | CPM, dependencies, constraints, baselines, EVM, resources, Monte Carlo schedule risk |
| `internal/schedaudit` | Schedule-quality audit (PS-02): missing logic, cycles, leads and lags, hard and violated constraints, float and progress checks |
| `internal/wbs` | The proposed unified scope model; not registered as a chart kind and does not change existing project data |
| `internal/calendar` | Thin wrapper over `rickar/cal/v2` for holiday lookups and working-day math |
| `internal/money` | Exact monetary arithmetic (integer minor units plus `math/big.Rat`) |
| `internal/budget` | Cost-rollup engine spanning vendor contract values and agile work-item cost |
| `internal/catalog` | A signed-in user's reusable suppliers and items, kept separate from `system.db` and from individual (portable, self-contained) project files |
| `internal/deletionlog` | A signed-in user's encrypted, append-only record of deleted projects; a project's own audit chain is deleted with it |
| `internal/timeline` | Assembles dated project entities into one chronological stream (Timeline view, iCal export) |
| `internal/analytics` | Portfolio rollup with exact minor-unit totals, and bounded data-file import (Go-native since DuckDB's retirement on 2026-11-02) |

**Feature packs and platform**

| Package | Responsibility |
| --- | --- |
| `internal/templates` | Project Launchpad seeding of starter artifacts from a rule table in JDM (JSON Decision Model) layout, evaluated in Go |
| `internal/agile` | Software-Dev Pack: Kanban boards, sprints, work items, DORA metrics |
| `internal/sigma` | Namespace directory (not itself a package) for the Six Sigma/DMAIC feature pack — see `sigma/domain`, `sigma/service`, `sigma/stats`, `sigma/tollgate`, `sigma/charts` |
| `internal/applog` | Process-level diagnostic logging and fatal-startup handling for the Wails GUI |
| `internal/cli` | GNU-style command-line flag parsing for the headless/CLI entry points |
| `internal/printing` | Sends a short plain-text page (the administrator-key recovery code) to a printer through CUPS `lp` or PowerShell |
| `internal/sysmem` | Reads the computer's physical memory, or a lower limit that Linux sets for GoPMgr, for the memory limit of large tasks (`internal/desktop/heavy_memory.go`) and the MSPDI import-capacity measurement. On Windows a small C function asks, because `unsafe.Pointer` is not allowed |
| `internal/interop` | Namespace directory for the ADR-010 G1 worker-interop packages (`contract`, `ipc`, `job`, `registry`, `supervisor`); no worker is bundled yet |
| `internal/update` | Fetches the signed release manifest over HTTPS and checks for a newer version (Ed25519-pinned); on request, downloads and SHA-256-verifies the matching artifact and hands it to the OS's own installer UX |

`internal/sigma` has no `package sigma` declaration at its root — treat
it as a directory of five independent subpackages, not a single import.

Before adding a package, inspect the nearest existing package. Prefer
extending an established domain boundary over introducing a parallel
abstraction.

### 3.4 Frontend structure

GoPMgr's frontend is a single-page application: there is no client-side
router or `routes/`/`pages/` directory. Screens are composed from
components and shown/hidden by application state.

``` text
frontend/src/
  App.svelte, app.css, main.ts   Application shell and global styles
  domain-types.d.ts             Frontend editor/view types (no Window.go bridge)
  lib/
    components/                  Svelte UI components, grouped by domain
      admin/ agile/ auth/ charts/ documents/ help/ project/ sigma/
    *.svelte.ts                  Svelte 5 rune-based state modules
                                  (session.svelte.ts, autosave.svelte.ts,
                                  toast.svelte.ts, heavy-work.svelte.ts,
                                  page-failure.svelte.ts)
    desktop-api.ts               Generated App namespace; Go errors as BackendError
    desktop-runtime.ts           Events.On envelope/unsubscribe adapter
    desktop-dtos.ts              Explicit DTO-to-editor normalization
    *.ts                         Pure TypeScript helpers (native-close.ts,
                                  rebase-editable-changes.ts, theme.ts,
                                  methodologies.ts)
    *.test.ts                    Colocated Vitest unit tests
```

The frontend is a desktop work application. It should remain dense,
clear, and optimized for repeated project-management work rather than
adopting marketing-site composition patterns.

------------------------------------------------------------------------

# Part II — Architecture and System Boundaries

## 4. Application Boundaries

### 4.1 Wails methods are adapters

A Wails-bound method should normally do four things:

1. validate bridge input;
2. obtain required application/session/project state;
3. call focused application/domain behavior;
4. return a bridge-safe result or error.

A warning sign is a Wails method that contains substantial scheduling
logic, SQL, cryptographic logic, PDF internals, or reusable report
assembly.

### 4.2 Keep domain logic below the bridge

The Svelte frontend should not become authoritative for:

- project invariants;
- encryption decisions;
- project path authorization;
- database consistency;
- financial calculations;
- schedule calculations;
- audit integrity;
- signature validity.

The frontend may perform usability validation, but the backend must
enforce security and persistence invariants.

### 4.3 Generated service bindings and editor views

The pinned Wails v3.2.0 CLI generates
`frontend/bindings/gopmgr/internal/desktop/index.ts` and `app.ts` from the
actual Go service. `frontend/src/lib/desktop-api.ts` exports
the generated `App` namespace as `desktopApi`, rethrowing a Go method's
`RuntimeError` as a `BackendError` whose text is the method's message;
production callers import that module. `window.go` and the old hand-maintained `wails-window.d.ts`
bridge were removed in the 2026-11-03 migration.

Generate actual bindings before typecheck, tests or build. The build task
uses `-ts -i -names -time-type string` and the production build context.
Never replace missing generated modules with fake bindings or success-only
mocks. Review every method in `code-map/app-api.json` when the
backend API changes, then regenerate and verify callers against actual types.

`domain-types.d.ts` describes editor/view models; it is not the transport
contract. `desktop-dtos.ts` explicitly maps nullable wire collections to empty
editable arrays/maps and validates generated enums for outgoing payloads.
Raw generated calls retain backend `null` versus `[]`, exact money strings,
and timestamp strings. Saving an edited model can serialize its normalized
empty collections as arrays; do not infer that every backend list returns
an array.

`desktop-runtime.ts` adapts `Events.On` through `event.data` and returns the
real unsubscribe function. Register the native-close listener before sending
`EnableNativeCloseGuard`; await completion and recovery calls before changing
interaction locks. `make wails-version` checks tool/document pins, while
actual generated DTO checks and native round trips verify the wire contract.

------------------------------------------------------------------------

## 5. Application State and Lifecycle

### 5.1 State ownership

Application state protects the active user and active project database.

Methods that read or mutate project state must use the established
application helpers and locking patterns.

### 5.2 Locking rule

Hold locks only for the scope that actually requires protected access.

Do not:

- hold application locks while performing avoidable long-running work;
- expose partially initialized state;
- swap project state before the replacement is known to be valid;
- bypass established state helpers with ad hoc global state.

### 5.3 Project switching

Project switching is a lifecycle boundary.

Any asynchronous work started for Project A must be unable to overwrite
state belonging to Project B after the active project changes.

This matters especially for:

- editor saves;
- frontend timers;
- subscriptions;
- background calculations;
- delayed Wails responses.

Prefer explicit ownership and cancellation over "latest result probably
wins."

### 5.4 Background work

Do not introduce goroutines, timers, listeners, or frontend
subscriptions merely to make a call appear asynchronous.

When background work is necessary, make these properties explicit:

- owner;
- start condition;
- cancellation path;
- error path;
- cleanup;
- shutdown behavior;
- behavior when the active project changes.

------------------------------------------------------------------------

## 6. Data Architecture

### 6.1 Application data layout

GoPMgr resolves a private platform-specific application data root. A
configured XDG data location overrides the default where supported.

Conceptually:

``` text
<data-root>/
  system.db
  large-task.lock    (empty; do not delete it while GoPMgr is open)
  <username>/
    projects/
    certs/
    exports/
```

Supported legacy data roots are copied into the current location during
first launch after an applicable upgrade. The migration is intended to
be non-destructive.

### 6.2 `system.db`

`system.db` is the bootstrap/account database.

It stores local account information including:

- Argon2id password hashes;
- recovery-code metadata;
- wrapped data-encryption keys.

It deliberately remains openable before login. Do not put normal project
content in it.

### 6.3 `.gopmgr` project databases

Per-project `.gopmgr` files hold project data, including project-control
records, charts, documents, stakeholders, agile data, timeline data, and
audit material.

`.pmforge` is the legacy extension for the same file format, used by
projects created before the 2026-08-04 rename. GoPMgr still opens
`.pmforge` files directly — code that resolves or validates a project
path must accept both extensions rather than assuming `.gopmgr`.

These files are compatibility contracts.

A change to their schema, encryption behavior, migration path, backup
behavior, or interpretation must be treated as persistence work — not as
an ordinary internal refactor.

### 6.4 SQLite/SQLCipher driver ownership

`internal/sqlitedriver` owns SQLite/SQLCipher driver registration.

Do not register a second SQLite implementation casually. A driver change
can affect:

- encryption;
- database opening;
- migration;
- CGO;
- binary linkage;
- packaging;
- tests;
- backup/repair behavior.

### 6.5 Compact extensibility

Chart and document records use discriminator columns and JSON payloads
so new kinds can be registered without creating a new table family for
every type.

When adding a new kind, use the established registry and
payload-validation patterns.

------------------------------------------------------------------------

## 7. Compatibility Contracts

Treat the following as compatibility-sensitive unless source and tests
prove otherwise:

- existing `.gopmgr` files, and legacy `.pmforge` files still opened
    directly;
- `system.db` account/bootstrap metadata;
- migrations;
- backup formats;
- recovery metadata;
- exported wire/file formats;
- Wails bridge names used by the frontend;
- user-facing error strings that frontend code matches literally;
- signed-document byte structure;
- public release claims.

### 7.1 Migration rule

A migration must be additive where possible or provide an explicit,
tested recovery path.

Do not prove migration correctness only by:

1. writing data with the new implementation;
2. reading it with the same new implementation.

Use pre-change or representative fixtures where the compatibility
question requires them.

### 7.2 Determinism

Prefer deterministic ordering in:

- exported records;
- generated manifests;
- tests;
- serialized evidence;
- reproducible validation output.

Determinism makes regressions easier to identify and reduces false
diffs.

------------------------------------------------------------------------

# Part III — Implementing Changes

## 8. Go Backend Development

### 8.1 Package design

Prefer narrow, domain-oriented packages.

Avoid generic dumping grounds such as:

``` text
internal/common
internal/util
internal/helpers
```

unless an existing narrow pattern clearly justifies the package.

A package should make ownership clearer. If moving code into a helper
forces readers to jump files without reducing conceptual complexity,
keeping the logic local may be better.

### 8.2 Control flow

Use guard clauses for errors and edge cases. Keep the successful path
shallow.

Prefer:

``` go
if err != nil {
    return fmt.Errorf("load project: %w", err)
}

// normal path
```

over deeply nested conditionals.

### 8.3 Error position and wrapping

Return `error` as the final return value.

Wrap errors with operation context:

``` go
return fmt.Errorf("open project: %w", err)
```

Use `%w` when callers need to preserve error identity.

### 8.4 Imports and formatting

Group Go imports as:

1. standard library;
2. third-party;
3. first-party.

Run `gofmt` or the repository's accepted import formatter after edits.

### 8.5 JSON contracts

Use `snake_case` JSON tags on Wails-bound structs because existing
TypeScript code expects those wire names.

Treat wire-name changes as compatibility work.

### 8.6 Database writes

When multiple records or files must change as one operation, use
established transactional patterns.

Do not create partial persistence states merely to simplify code.

### 8.7 Security-sensitive randomness

Use `crypto/rand`.

For recoverable operations such as ID, salt, or recovery-code
generation, follow established error-returning randomness patterns so
entropy failures can propagate rather than terminate the application
unexpectedly.

------------------------------------------------------------------------

## 9. Error Handling

### 9.1 Sentinel errors

Packages with recoverable, caller-specific failure modes use sentinel
errors.

Example pattern:

``` go
var ErrNoProject = errors.New("db: no project initialised in this file")
```

Callers inspect them with:

``` go
errors.Is(err, db.ErrNoProject)
```

or:

``` go
errors.As(err, &target)
```

Never match behavior using `err.Error()` text.

### 9.2 Preserve sentinel identity

Wrapped sentinels must continue to satisfy `errors.Is`:

``` go
return fmt.Errorf("open project: %w", db.ErrNoProject)
```

Tests should verify the wrapped case when error identity is part of the
contract.

### 9.3 Structured diagnostic reports

GoPMgr uses `internal/debug.Wrap` for selected recoverable paths that
need structured diagnostic information, particularly
repair/snapshot/self-heal scenarios.

Use ordinary `fmt.Errorf` wrapping for normal error plumbing.

Do not expand structured diagnostic wrapping indiscriminately;
persistent diagnostic logging has privacy and maintenance consequences.

### 9.4 Fail-hard by default

Security, state, and integrity boundaries generally fail hard.

Examples include:

- encryption migration;
- project path confinement;
- account/session state.

Fail-soft behavior should be intentional and documented only when a
degraded result is more useful than complete failure.

### 9.5 User-facing error contracts

Some capitalized backend error strings intentionally cross the bridge
and may be matched literally by frontend code.

Before rewording an established user-facing error:

``` sh
rg 'exact error text' frontend
```

or otherwise search the frontend for dependencies.

### 9.6 Prohibited error patterns

Do not:

- use `panic`/`recover` for expected control flow;
- silently discard meaningful errors;
- compare errors by strings;
- compare wrapped sentinel errors with plain `==`;
- include passwords, DEKs, recovery codes, SQLCipher keys, or private
    key material in errors.

------------------------------------------------------------------------

## 10. Svelte Frontend Development

### 10.1 Frontend responsibility

The frontend owns interaction and presentation.

It may:

- collect and validate user input for usability;
- maintain editor/view state;
- invoke Wails methods;
- render domain results;
- show errors and recovery hints;
- manage component-local asynchronous work.

It must not replace backend enforcement of persistence or security
invariants.

### 10.2 Svelte 5 rules

Use Svelte 5 and TypeScript patterns already present in `frontend/src`.

Svelte runes belong only in:

- `.svelte`;
- `.svelte.ts`;
- `.svelte.js`.

### 10.3 Wails calls

User-triggered Wails operations should be handled explicitly.

Expected pattern:

``` text
user action
  → frontend validation
  → try Wails call
  → update state on success
  → show user-visible error on failure
```

User-visible failures normally use the shared toast/error presentation
pattern.

Optional feature detection may fail silently only when the absence is
expected and the code contains a comment explaining why.

### 10.4 Stale asynchronous completion

Any asynchronous result must be checked against the state it was created
for.

A save started against an old project or old editor state must not:

- overwrite a newer edit;
- update a newly opened project;
- hide a newer failure;
- falsely report success.

### 10.5 Component cleanup

Timers, subscriptions, listeners, and asynchronous ownership must have
explicit cleanup when:

- a component is destroyed;
- a route changes;
- a project changes;
- the application lifecycle invalidates the work.

### 10.6 Frontend testability

Prefer extracting pure geometry, transformation, and message-building
logic into focused TypeScript modules when that makes behavior directly
testable without duplicating application logic.

Presentational components that do not need the Wails bridge should be
mountable directly in component tests.

------------------------------------------------------------------------

## 11. Persistence and Migration Development

### 11.1 Before changing persistence

Identify:

1. which database is affected;
2. whether existing files must remain readable;
3. whether encrypted files are affected;
4. migration requirements;
5. rollback/recovery behavior;
6. backup implications;
7. fixture requirements;
8. release/package implications.

### 11.2 Project database migrations

Use the established migration style in `internal/db`.

Do not invent a parallel migration mechanism for one feature.

### 11.3 Encryption migration

Plaintext-to-encrypted project migration is security-sensitive.

The established sequence is:

1. reject an already encrypted source;
2. verify the plaintext source;
3. export with `sqlcipher_export` into a temporary encrypted sibling;
4. verify encrypted integrity;
5. keep the plaintext source as `<project>.pre-encryption.bak`, until the
   user deletes it from Project Settings (`db.RemovePlaintextBackup`) or
   deletes the project;
6. publish the encrypted database only after validation;
7. tighten permissions where supported.

Do not "simplify" this sequence without regression evidence and explicit
security review.

### 11.4 Recovery-code relationship

The user's DEK may be wrapped by both the login password and valid
recovery codes.

Before enabling encryption for a user whose recovery state cannot
preserve the same DEK, recovery codes must be reissued according to the
established application flow. Otherwise password recovery could orphan
encrypted projects.

------------------------------------------------------------------------

## 12. Adding or Changing a Feature

### 12.1 Plan the vertical slice

Before implementation, map the feature across these possible layers:

``` text
Requirement
    ↓
Domain owner
    ↓
Persistence impact
    ↓
Application/Wails method
    ↓
Frontend consumer
    ↓
Export/report behavior
    ↓
Tests
    ↓
Documentation / ADR
```

Not every feature needs every layer.

Add only the boundaries required by the behavior.

### 12.2 Questions to answer before coding

- Which existing package owns the domain concept?
- Does the feature alter a persisted contract?
- Does it need a new Wails method?
- What frontend state owns the interaction?
- Does it affect export/report output?
- Does it affect encryption, recovery, audit, signing, or path
    confinement?
- What failure modes need typed errors?
- Which existing test most closely resembles the required coverage?
- Does an ADR or architecture document need updating?

### 12.3 New chart or document kinds

Use the existing registry.

A new kind should normally include:

- registration;
- persisted payload validation;
- focused renderer/exporter behavior;
- round-trip coverage;
- invalid-input coverage.

Mark amount fields `Money` and leave the currency out of their labels.
Renderers print the project's code with `currencyOf(content)` or
`Field.LabelIn`; `TestTemplates_LabelsNameNoCurrency` rejects a label that
names a currency.

Keep bespoke renderers self-contained. Share primitives after
demonstrated reuse, not in anticipation of hypothetical reuse.

### 12.4 Avoid opportunistic refactors

Do not combine an unrelated architecture cleanup with a feature change
merely because the same files are open.

Small, coherent diffs are easier to review and safer to validate.

------------------------------------------------------------------------

# Part IV — Engineering Assurance

## 13. Testing Strategy

### 13.1 Evidence-first testing

Tests exist to protect requirements, invariants, and known risks.

Do not add tests only to increase a percentage. A useful test should
fail when a meaningful behavior regresses.

### 13.2 Guarded native desktop verification on macOS

For manual native Wails verification of a built app, use the repository-owned
launcher instead of starting the bundle directly:

```sh
make build
bash scripts/launch-isolated-native.sh
```

The launcher resolves the invoking account's home directory before starting the
child, creates a retained temporary `HOME`, `XDG_DATA_HOME`, `TMPDIR`, and
`CFFIXED_USER_HOME`, and launches the direct bundle executable under macOS
Seatbelt. Its constant, parameterized profile denies both current and legacy
project-data roots: `Library/Application Support/GoPMgr`, `Library/Application
Support/PMForge`, `Documents/GoPMgr`, and `Documents/PMForge`. It first proves
that a temporary allowed path is writable and a separate disposable denied
probe is neither readable nor writable; existing protected roots are also
checked for denied metadata access before the app is launched.

The command validates the bundle executable and identifier, refuses to run
while a GoPMgr process is already present, and keeps the temporary root after
exit so a create/edit/quit/relaunch test can reuse the same data. It does not
create an administrator or project. It protects the identified project-data
roots only; it is not evidence that macOS/WebKit writes no other ancillary
host preferences or caches, nor is it GUI evidence for a financial workflow.
Quit the child before deleting the printed root. The fake-bundle regression is
part of `make verify` as `make native-isolation-launch-tests`.

### 13.3 Focus first, broaden later

During development, run the narrowest test that exercises the changed
behavior.

Examples:

``` sh
go test -count=1 ./internal/db
go test -count=1 ./internal/users ./internal/crypto
go test -count=1 ./internal/desktop
```

Then broaden verification according to risk.

### 13.4 Backend baseline

``` sh
go test . ./internal/...
```

For the repository-defined package set, prefer the Make target when
appropriate:

``` sh
make test
```

The Makefile intentionally avoids an indiscriminate bare `./...` in
quality gates because generated frontend-related Go packages can expose
unrelated package behavior.

### 13.5 Race detection

Use:

``` sh
go test -race . ./internal/...
```

or:

``` sh
make race
```

for concurrency-sensitive changes and before release claims.

### 13.6 Frontend checks

Relevant commands include:

``` sh
npm --prefix frontend run check
npm --prefix frontend run test
npm --prefix frontend run build
npm --prefix frontend run lint
make frontend-stability
make frontend-build-budget
make frontend-smoke
```

`frontend-smoke` matters because type checking and a Vite build do not
catch every Svelte load-time/runtime failure.

### 13.7 Frontend test pattern

The repository uses:

- Vitest;
- `@testing-library/svelte`;
- jsdom;
- direct component tests;
- pure TypeScript helper tests;
- Vitest mocks of `desktop-api` with explicit fixture methods; missing
  methods must fail rather than default to success.

When fixing a frontend regression, add the narrowest test that
reproduces the original failure class and retain runtime smoke coverage
where applicable.

### 13.8 Filesystem and persistence tests

Use temporary directories.

Do not embed developer-specific local paths into tests.

### 13.9 Deterministic tests

Avoid wall-clock dependence unless the clock is fixed or injected.

Use deterministic fixtures for cryptographic and persistence tests where
security properties do not require fresh randomness.

Tests that replace process-wide state (a package hook, `crypto/rand.Reader`,
an environment variable or the working directory) must stay serial; Go never
runs them alongside parallel tests. In `internal/users`, every other test
calls `t.Parallel()`, and the helpers that replace state call
`requireSerial(t)`, which makes a parallel caller fail at once.

Shared account setups in `internal/users` come from store templates built once
in `TestMain` (`fixture_test.go`); a helper such as `escrowStore` hands each
test its own copy. Never open a template itself: the run fails if a
template's files change. Tests of account creation or recovery-code issuance
should still call the real functions.

### 13.10 Encryption tests

Encryption work should cover the relevant subset of:

- wrong-key rejection;
- keyless rejection;
- integrity verification;
- encrypted file header behavior;
- migration row parity;
- already-encrypted rejection;
- recovery behavior;
- backup behavior.

### 13.11 PDF tests

Do not treat byte containment as sufficient proof for PDF/A or PAdES.

Test structural invariants and use validators where the claim requires
validator evidence.

------------------------------------------------------------------------

## 14. Repository Verification

### 14.1 Regular local gate

``` sh
make verify
```

Use this before handoff for ordinary changes unless the change's risk
requires additional gates.

At the current repository state, `verify` includes checks for
configuration, documentation ledger (`docs-ledger-check`), installer/tool
pins, Windows installer scaffolding, required font assets, clean-test safety,
Wails version consistency, package-version helpers, branding, Go tests,
code-map currency, third-party module/frontend notices and SBOM
(`module-notices-check`, `frontend-notices-check`, `sbom-check`), agent-skills
mirror sync (`agents-skills-check`), linked-module alignment, frontend
stability/build budget, coverage-ledger currency, and selected repository
regressions.

### 14.2 Linting

``` sh
make lint
```

or:

``` sh
make lint-go
make lint-frontend
```

### 14.3 License metadata

Every tracked file requires appropriate SPDX/REUSE coverage.

After adding files or generated assets:

``` sh
make license-check
```

### 14.4 Diff hygiene

Before completion:

``` sh
git diff --check
git diff --cached --check
```

Inspect the actual diff. A green test suite does not prove that
unrelated files were not accidentally changed.

------------------------------------------------------------------------

## 15. Debugging and Troubleshooting

### 15.1 Go tests fail because `frontend/dist` is missing

The root `main.go` embeds `frontend/dist`.

If direct Go tests need the embedded output and it is absent, build the
frontend first:

``` sh
npm --prefix frontend run build
```

or use the repository frontend build target.

### 15.2 Frontend type checks pass but the app fails at load

Run:

``` sh
make frontend-smoke
```

The smoke gate exists specifically because Svelte
rune/module-load/runtime problems can escape static checks and a normal
build.

### 15.3 Race detector reports a failure

Do not silence or skip the test first.

Identify:

- which state is shared;
- who owns it;
- whether the established application lock/helper was bypassed;
- whether asynchronous completion outlived its project/component;
- whether a test itself introduces unsafe shared state.

### 15.4 Encryption migration fails

Do not replace the migration with an in-place shortcut.

Check:

- source integrity;
- whether the source is already encrypted;
- SQLCipher driver path;
- temporary destination;
- destination integrity;
- DEK availability;
- recovery-code state;
- backup/publish phase.

### 15.5 PDF/A validation fails

Run the strict PDF/A gate:

``` sh
make check-pdfa
```

The repository expects veraPDF directly or through the supported Docker
path. If conformance cannot be verified, do not convert that absence
into a passing claim.

### 15.6 PAdES validation fails

Start with:

``` sh
make check-pades
```

Then use:

``` sh
make check-pades-external
make pades-harness-tests
```

as required.

Separate:

- PDF structure;
- CMS/signature structure;
- tamper evidence;
- certificate-chain trust.

A self-signed deterministic test certificate can prove structure and
tamper detection but not public trust.

### 15.7 Vulnerability scan changes without a code change

Live vulnerability databases change.

When a vulnerability check changes state, inspect:

- the advisory;
- reachable symbols;
- affected dependency version;
- whether the vulnerable path is actually called;
- whether a fixed dependency/toolchain release exists.

Do not assume a newly red scan proves a repository regression, and do
not dismiss it merely because no source changed.

------------------------------------------------------------------------

### 15.8 A shell gate fails only on Linux CI

CI's Linux jobs run Ubuntu 26.04, whose default command-line tools are
uutils coreutils rather than GNU or BSD coreutils. Do not assume a tool
behaves the same as on macOS.

Known difference: uutils `mkdir` (0.8.0) can report success to two callers
racing to create the same path; in a direct test both calls succeeded 1921
times out of 2000. A sequential second `mkdir` still fails. Never use
`mkdir` (or any external tool) as a lock. `scripts/pades-lock.sh` takes its
lock with a bash `noclobber` file create, which bash performs itself; use it
or the same pattern. This one difference caused the long-running
`pades-harness-tests` race (backlog row "Fix a recurring CI-only race").

To investigate a Linux-only shell failure, reproduce on an Ubuntu 26.04 host
from a real `git clone` (some gates read git metadata), loop the gate, and
log timestamps and PIDs around the shared resource before changing code.

## 16. Concurrency and Resource Ownership

### 16.1 Prefer synchronous APIs

Synchronous code is easier to reason about when the operation does not
need independent lifetime or concurrency.

### 16.2 Goroutine checklist

Before starting a goroutine, answer:

- Who owns it?
- How does it stop?
- What happens on project change?
- What happens on application shutdown?
- Where do errors go?
- What shared state can it touch?
- How is that state protected?
- How is its behavior tested?

If those answers are unclear, do not start the goroutine yet.

### 16.3 Frontend asynchronous checklist

For delayed frontend work, answer:

- Which component/project/editor instance owns the operation?
- Can the owner disappear before completion?
- Can a newer operation supersede it?
- How is stale completion rejected?
- How is cleanup performed?
- Can failure be accidentally hidden by a later state update?

------------------------------------------------------------------------

## 17. Security Engineering

### 17.1 Security boundary

GoPMgr is local-first. Its primary security boundary is the local
machine and OS account.

The application nevertheless must protect project data from:

- casual local disclosure;
- cross-user project access;
- unsafe path handling;
- accidental secret logging;
- encryption/recovery failures;
- release drift;
- signed-document tampering.

### 17.2 Project path confinement

Every frontend-supplied project path must be confined to the signed-in
user's own project directory before disk access.

Use the established `projectPathFor` path-confinement flow.

Never rely on the frontend to supply a safe path.

### 17.3 Secrets

Never log or commit:

- passwords;
- recovery codes;
- raw DEKs;
- real wrapped-key ciphertexts;
- SQLCipher keys or raw key DSNs;
- private signing keys;
- real local certificates unless explicitly intended and safe;
- real project databases;
- exports containing real user data.

Use temporary directories and deterministic fixtures in tests.

### 17.4 Authentication

Credentials are stored as Argon2id PHC strings.

Login failures should not expose whether the username or password was
the failing element.

### 17.5 Encryption key hierarchy

The intended hierarchy is:

``` text
login password ─┐
                ├─ wraps per-user DEK ─→ SQLCipher project databases
recovery code ──┘
```

The DEK is the project-database encryption key material. It should not
be stored unwrapped as normal persistent metadata.

### 17.6 Audit integrity

Project databases contain a tamper-evident `audit_events` hash chain.

Each event derives its hash from the previous event hash and
canonicalized payload data.

`VerifyAuditChain` checks sequence continuity, prior-hash linkage, and
recomputed hashes.

When Compliance Mode is enabled, project opening verifies the audit
chain and rejects altered projects.

Important limitation: audit integrity detects tampering; it does not
prevent a holder of the DEK from rewriting the database. It complements
encryption and OS-level protection.

------------------------------------------------------------------------

# Part V — Documents, Export, and Signing

## 18. Export Development

### 18.1 Export formats

The repository includes export paths for formats including:

- PDF;
- PDF/A;
- DOCX;
- ODT;
- XLSX;
- iCal;
- MSPDI;
- Monte Carlo risk reports.

Changes to exported formats are compatibility-sensitive when users or
external tools consume them.

### 18.2 Spreadsheet formula injection

User-controlled values written to CSV/TSV must pass through the
established `internal/exportsafe` protection.

When extending delimited exports, add regression tests for dangerous
input classes.

### 18.3 Validate claims, not appearances

A file opening successfully does not prove conformance.

For standards-based output, use the appropriate validator or keep the
limitation explicit.

------------------------------------------------------------------------

## 19. PDF/A-2u

GoPMgr's archival PDFs are PDF/A-2u: ISO 19005-2, level U, which adds a
Unicode mapping for every character to level B's appearance guarantee.
[ADR-006](design/ADR-006-pdfa-2u-archival-format.md) records why part 2
rather than part 3.

### 19.1 Mutation order

PDF/A work must be applied before PAdES signing.

Conceptually:

``` text
render PDF content through *pdfdoc.PDF (text passes through SafeText)
    ↓
pdfmeta.TagPDFA: repair fpdf's fonts, then XMP identifier, then output intent
    ↓
validate appropriate PDF/A invariants
    ↓
apply PAdES signature as final PDF mutation (it keeps the trailer /ID)
```

Renderers take a `*pdfdoc.PDF`, never a bare `*fpdf.Fpdf`;
`internal/pdfdoc/boundary_test.go` enforces it. fpdf cannot encode
characters beyond U+FFFF, so `SafeText` draws each emoji as U+FFFD.
`pdfmeta.RepairFPDFFonts` replaces fpdf's ToUnicode CMaps, which break
ISO 32000-1 9.10.3 above U+00FF, and names each font after its PostScript
name.

### 19.2 Validation

Use:

``` sh
make check-pdfa
```

The gate is strict by default. It validates nine samples against the
PDF/A-2u profile (`SAMPLES` in `scripts/validate-pdfa.sh`): a schedule, a
charter, documents in several scripts with emoji and in Japanese, Korean and
Chinese, a combined report, a Monte Carlo risk report and a PAdES-signed
document. Without Docker it installs veraPDF from a
SHA-256-pinned installer, which needs Java.

If the required validator is unavailable, install it for release
validation rather than weakening the public conformance claim.

------------------------------------------------------------------------

## 20. PAdES Signing

### 20.1 Signing is the final mutation

PAdES signs PDF byte ranges.

Any PDF mutation after signing can invalidate the signature.

Therefore:

``` text
content → PDF/A work → PAdES
```

is an invariant.

### 20.2 Local structural validation

Use:

``` sh
make check-pades
```

for deterministic local PAdES validation.

### 20.3 External validation

Use:

``` sh
make check-pades-external
```

to exercise available external tools such as OpenSSL, qpdf, pdfsig,
veraPDF, or DSS where installed.

### 20.4 Trusted-source validation

Use:

``` sh
make check-pades-trusted
```

for trusted-source evidence classification.

Do not confuse controlled classification tests with proof of real
certificate trust.

### 20.5 Harness regressions

Use:

``` sh
make pades-harness-tests
```

for the deterministic generator and validator-behavior regression
matrix.

------------------------------------------------------------------------

# Part VI — Maintenance and Release Engineering

## 21. Dependency Maintenance

### 21.1 Dependency changes are architectural work

A dependency can affect:

- build reproducibility;
- licensing;
- security;
- native linkage;
- package size;
- release tooling;
- platform compatibility;
- validation.

Do not add one solely to avoid writing a small amount of straightforward
code.

### 21.2 Before adding a dependency

1. Read the existing code path.
2. Check whether the standard library or an existing dependency is
    adequate.
3. Check whether the dependency duplicates an existing abstraction.
4. For security-sensitive code, inspect maintenance, license, native
    requirements, and packaging consequences.
5. Change Go/npm metadata only when the dependency change is
    intentional.
6. Run focused tests and relevant release gates.

### 21.3 Major dependency roles

Current important dependencies include:

- Wails for desktop runtime/bridge;
- go-sqlcipher for SQLite/SQLCipher;
- `golang.org/x/crypto` for cryptographic support;
- PKCS#7/RFC 3161 libraries for signing/timestamp support;
- `go-pdf/fpdf` for PDF generation;
- `godocx` for DOCX;
- `excelize` for XLSX;
- `rickar/cal` for holiday calendars;
- Gonum for numerical/statistical work;
- Apache Arrow for Go, for Parquet import.

Use `go.mod` and `frontend/package.json` for authoritative versions.

------------------------------------------------------------------------

## 22. Documentation and ADRs

### 22.1 Documentation standard

Public documentation must describe current behavior.

Keep both guides' linked contents, alphabetical subject indexes and glossaries
current when headings or terminology change. Contents show reading order; indexes
include subjects and aliases; glossaries define terms and distinguish nearby
concepts. Keep shared user terms aligned with the in-app Help Guide and retain
stable term anchors so incoming links continue to work.

If something is:

- planned — say it is planned;
- experimental — say it is experimental;
- gated — name the gate;
- platform-limited — name the limitation;
- unverified — do not imply it was verified.

### 22.2 Evidence-linked claims

Prefer documentation that names the command or source that verifies a
claim.

Avoid pasting long generated logs into durable documentation. Summarize
the result and point to the reproducing command or artifact.

### 22.3 When to update architecture documentation

Architecture Decision Records live under `docs/design/` as
`ADR-NNN-title.md`, alongside (not separated from) other subsystem design
proposals. The [ADR register](design/README.md#adr-register) lists every
ADR with its own status line, generated from the
[documentation ledger](LEDGER.md).

Update `ARCHITECTURE.md` or add/update an ADR when a change alters a
durable architectural contract, including:

- package boundaries;
- persistence authority;
- major dependency choice;
- encryption model;
- export/signing architecture;
- runtime shape;
- release architecture.

### 22.4 Documentation hygiene

Never include:

- developer-local absolute paths;
- personal account names;
- credentials;
- private handoff/session material;
- unpublished release claims presented as fact.

------------------------------------------------------------------------

## 23. Release Engineering

### 23.1 Release gate

The final repository release gate is:

``` sh
make check-release
```

It currently covers major release contracts including version
consistency, configuration policy, installer/tool pins, REUSE/SPDX,
vendored engine advisories (online), frontend build/stability, release-scope
guards, Linux runtime target, runtime smoke, memory-safety scanning, race
tests, production build, encrypted-database validation, PDF/A validation, and
PAdES regression validation.

Do not describe a release as validated unless the relevant gate actually
ran.

### 23.2 Tag preflight

For publication-tag validation:

``` sh
GOPMGR_RELEASE_TAG=v<version> make tag-preflight
```

Use the actual intended version/tag according to repository release
policy.

The tag preflight validates the publication-tag contract before running
the full release gate. The release workflow uses
`scripts/release-update-channel.sh` in both packaging and publication so a
clean tag maps to `stable`, while `alpha`, `alpha.1`, or another valid SemVer
prerelease maps to its first identifier. Keep this derivation centralized;
duplicated workflow pattern matches previously misclassified valid bare
prerelease tags as stable.

The publication job creates a draft release. Artifact digests, generated notes,
platform claims, and limitations must be reviewed before a maintainer makes the
release public.

### 23.3 Release claims

`make release-scope` exists to prevent public claims — especially
encryption, PDF/A, PAdES, and release-state claims — from drifting away
from supported behavior.

Run it after documentation changes that affect those claims.

### 23.4 Native installers

Platform packaging has platform-specific evidence requirements.

The workflow definitions record Linux, macOS and Windows gates, but this
migration is validated locally. Do not launch hosted CI or tag publication
to obtain qualification evidence. Changes to YAML are configuration work,
not proof those jobs passed.

On 2026-11-03 the frontend check/build and 742 tests passed against real
209-method bindings. Native macOS generated-App bridge checks cover exact
money, SQLCipher persistence/reopen, raw null versus explicit empty lists,
and shutdown cleanup. The 61 migrated components retain their markup/styles;
that source comparison is not screenshot or packaged visual evidence.

Package/install/upgrade qualification remains separate. macOS 27 and Ubuntu
26.04 execution are mandatory release gates; neither the macOS 27
installed-app gate nor the Ubuntu 26.04 installed-package gate has passed. Linux builds and packages target GTK 4 and WebKitGTK 6.0;
minimum-target dependency inspection and execution must qualify the result.
The owned `scripts/package-windows.sh` stages the v3 macros and bootstrapper,
then invokes NSIS around `build/bin/gopmgr.exe`. Source/macro fixtures and
local NSIS 3.13 compilation do not qualify the pinned NSIS 3.12.0 compiler or
native Windows install/upgrade/remove; those remain release gates.

A source/template check is not equivalent to installing and exercising
the resulting package on the target operating system.

Keep that distinction explicit in release notes and validation records.

------------------------------------------------------------------------

## 24. Vulnerability Management

### 24.1 Live advisories

Dependency vulnerability status can change without a source commit
because vulnerability databases are updated independently.

When a new advisory appears:

1. identify the affected module/toolchain;
2. determine whether GoPMgr reaches the vulnerable symbols;
3. check for a fixed version;
4. evaluate upgrade/build/package impact;
5. run relevant tests;
6. document any accepted temporary exposure accurately.

### 24.2 Do not overstate scanner results

"Scanner clean" is evidence from a specific tool at a specific time. It
is not proof that no vulnerability exists.

Likewise, a dependency advisory does not automatically prove the
application reaches the vulnerable code path.

------------------------------------------------------------------------

## 25. Agent-Assisted Development

### 25.1 Repository instructions apply to agents

Automated coding agents must read `AGENTS.md` before substantive work.

### 25.2 Session startup

Before editing:

``` sh
pwd
git status --short
```

Confirm the checkout. Do not assume an old handoff path is still
correct.

Read relevant source before proposing changes.

### 25.3 Dirty worktrees

Assume unrelated user or agent work may exist.

Do not:

- revert changes you did not make;
- stage the whole repository indiscriminately;
- rewrite unrelated files;
- "clean up" another task's work.

Prefer explicit path/hunk staging.

### 25.4 Planning

Plan multi-file work before implementation.

The plan should identify:

- behavior being changed;
- package ownership;
- compatibility risk;
- tests;
- documentation;
- security/release implications.

### 25.5 Completion evidence

Before an agent claims completion, it should report:

- changed files;
- relevant tests/checks actually run;
- failures or unavailable tools;
- unresolved risks;
- any architecture/security/release follow-up.

Never infer a pass for a command that did not run.

------------------------------------------------------------------------

# Part VII — Contributor Workflow

## 26. Planning a Change

Use this sequence for non-trivial work.

### Step 1 — Establish repository state

``` sh
pwd
git status --short
```

### Step 2 — Identify the owning domain

Search for the existing implementation, tests, and nearest package
patterns.

### Step 3 — Identify contracts

Ask whether the change touches:

- database schema;
- project files;
- bridge APIs;
- user-facing error strings;
- export formats;
- encryption/recovery;
- audit;
- signing;
- release claims.

### Step 4 — Identify tests before editing

Find the narrowest existing tests that demonstrate the expected style.

### Step 5 — Plan validation

Choose focused checks first and broader gates based on risk.

------------------------------------------------------------------------

## 27. Implementing a Change

1. Make the smallest coherent change that satisfies the requirement.
2. Follow existing package patterns.
3. Add/update focused regression tests with behavior changes.
4. Preserve error identity and compatibility contracts.
5. Keep frontend/backend ownership explicit.
6. Avoid unrelated refactors.
7. Format changed code.
8. Run focused tests immediately.

------------------------------------------------------------------------

## 28. Reviewing a Change

Review the diff as if the tests did not exist.

Check:

- Is the behavior in the correct package?
- Did the change introduce a second source of truth?
- Are Wails methods still adapters?
- Is project state accessed through established helpers?
- Are paths confined?
- Are secrets excluded from logs/errors?
- Are errors wrapped correctly?
- Can asynchronous work become stale?
- Is persistence migration safe?
- Are exports deterministic?
- Does signed-PDF mutation order remain correct?
- Are comments explaining non-obvious decisions rather than narrating
    syntax?
- Did documentation make a claim stronger than the evidence?

Then review the tests:

- Would they fail for the original defect?
- Do they test behavior rather than implementation trivia?
- Are fixtures deterministic?
- Are important failure paths covered?
- Is validator evidence required?

------------------------------------------------------------------------

## 29. Validation Before Handoff

For a normal change, start with relevant focused tests and then:

``` sh
make verify
git diff --check
git diff --cached --check
```

Add as applicable:

``` sh
make race
make lint
make license-check
make frontend-smoke
make check-encrypted-db
make check-pdfa
make check-pades
make check-pades-external
make release-scope
```

For release-sensitive work:

``` sh
make check-release
```

A command that could not run must be reported as not run, with the
reason.

------------------------------------------------------------------------

# Appendix A — Command Reference

| Command | Purpose |
| --- | --- |
| `make tidy` | `go mod tidy` + `npm --prefix frontend install`; the real onboarding step |
| `make dev` | Run Wails development mode |
| `make build` | Production Wails build with repository build wrapper |
| `make clean` | Remove build output according to the Makefile; generated v3 bindings live in `frontend/bindings/`. Verify cleanup scope before use; do not sweep retained `.tmp` evidence or shared caches |
| `make workspace-hygiene` | Read-only size and ownership classification for `.tmp`; unknown entries and retained evidence are preserved |
| `make cache-maintenance` | Explicitly clear shared Go build/test cache and verify/garbage-collect npm cache; preserves module dependencies and `node_modules` |
| `make fonts`, `make icc` | Download the optional font families / refresh the sRGB ICC profile; not needed for a clean build, because the IBM Plex and Source Sans 3 fonts and the ICC profile are committed |
| `make test` | Go test gate over repository-defined Go packages |
| `make race` | Go race-detector gate |
| `make verify` | Regular local pre-commit/handoff gate (config, installer/tool pins, Go tests, code-map currency, frontend stability/budget, coverage-ledger currency, linked spike modules, and related contract checks — see 14.1) |
| `make lint` | Go + frontend lint (`lint-go` + `lint-frontend`) |
| `make frontend-stability` | Svelte checks and frontend regressions |
| `make frontend-build-budget` | Frontend build and route-split budget enforcement |
| `make frontend-smoke` | Svelte runtime load/render smoke check |
| `make check-encrypted-db` | SQLCipher project DB create/open/migration/backup validation |
| `make check-pdfa` | Strict PDF/A-2u validation, including a signed sample |
| `make check-pades` | Deterministic local PAdES validation |
| `make check-pades-external` | External PAdES validators where available |
| `make check-pades-trusted` | Trusted-source PAdES evidence classification |
| `make pades-harness-tests` | PAdES generator/validator regression harness |
| `make pades-publish-test` | Fault-injected PAdES publication and rollback-safety checks |
| `make license-check` | REUSE/SPDX validation |
| `make memory-scan` | Memory-safety hardening gate |
| `make release-scope` | Protect release/public-claim scope |
| `make check-release` | Full release gate |
| `make tag-preflight` | Publication-tag contract + full release gate |
| `make package-linux`, `make package-darwin`, `make package-macos-installer`, `make package-windows` | Native packaging entrypoints; artifact and installer qualification remain separate (see 23.4) |
| `make wails-version` | Verify installed Wails CLI matches the `go.mod`/docs pin |
| `make code-map` | Regenerate first-party package dependency/API maps |
| `make code-map-current` | Fail if checked-in code map is stale |
| `make coverage-ledger-current` | Fail if `TEST_COVERAGE_LEDGER.md` disagrees with the live test-file set |
| `make coverage-ledger-drift` | Fail if a ledger coverage-percentage heading no longer matches live `go test -cover` output (separate from local `verify`; run it on a Mac before each pull request; a failing-on-error CI assurance job runs it on the pinned macOS ledger baseline after each merge) |
| `make coverage-ratchet` | Check recorded coverage high-water marks (not in `verify`; it runs the full coverage pass) |
| `make coverage-ratchet-update` | Record legitimate improved coverage marks |

Run `make help` for the live Makefile target list (109 targets on
2026-12-23); this table curates the ones a developer needs most often.

------------------------------------------------------------------------

# Appendix B — System Invariants

These are high-value rules that should remain easy to find.

1. The root main package remains compatible with the Wails build
    layout, and holds only the frontend embed and the call into
    `internal/desktop`.
2. Wails-bound methods remain thin adapters/orchestrators rather than a
    replacement domain layer.
3. `internal/sqlitedriver` owns SQLite/SQLCipher driver registration.
4. `system.db` contains bootstrap/account metadata, not normal project
    content.
5. Existing `.gopmgr` files are compatibility contracts.
6. Persistence migrations require a tested compatibility/recovery
    story.
7. Active project/user state uses established locking and state
    helpers.
8. Partially initialized application state must never be published.
9. Stale asynchronous completion must not modify newer project/editor
    state.
10. Background work requires explicit ownership, cancellation, error
    handling, and cleanup.
11. Frontend-supplied project paths are confined to the signed-in user's
    project directory before disk access.
12. Passwords, recovery codes, raw DEKs, SQLCipher keys, and private
    signing keys must not appear in logs or commits.
13. Error identity is preserved with `%w` and inspected with
    `errors.Is`/`errors.As`.
14. User-facing error strings that are frontend contracts are changed
    only after checking consumers.
15. PDF content and PDF/A mutations occur before PAdES signing.
16. PAdES is the final PDF mutation.
17. Validator-dependent claims require validator evidence.
18. Public release claims must remain aligned with repository gates.
19. A check is never reported as passing unless it actually ran.
20. Unrelated worktree changes are not reverted, restaged, or rewritten.

------------------------------------------------------------------------

# Appendix C — Development Checklists

## Backend change

- [ ] Read the owning package and nearest tests.
- [ ] Confirm the behavior belongs in the selected package.
- [ ] Keep Wails adapters small.
- [ ] Preserve sentinel error identity.
- [ ] Use established database/state helpers.
- [ ] Add focused regression coverage.
- [ ] Run `gofmt`.
- [ ] Run focused Go tests.
- [ ] Broaden to `make verify` as appropriate.

## Frontend change

- [ ] Confirm Svelte/TypeScript ownership.
- [ ] Regenerate actual Wails bindings and verify editor DTO conversions.
- [ ] Handle Wails promise failures explicitly.
- [ ] Protect against stale async completion.
- [ ] Clean up timers/listeners/subscriptions.
- [ ] Add component/unit regression coverage where useful.
- [ ] Run frontend check/test.
- [ ] Run `make frontend-smoke` for runtime-sensitive changes.
- [ ] Run `make verify`.

## Persistence change

- [ ] Identify `system.db` vs `.gopmgr` ownership.
- [ ] Define compatibility requirements.
- [ ] Use established migration helpers/patterns.
- [ ] Test pre-change/representative data where required.
- [ ] Test failure and recovery.
- [ ] Include encrypted database behavior if applicable.
- [ ] Run focused DB tests.
- [ ] Run `make check-encrypted-db` when encryption is affected.
- [ ] Run broader gates.

## Security-sensitive change

- [ ] Identify trust boundary.
- [ ] Add regression test before changing critical behavior where
    practical.
- [ ] Confirm no secret logging.
- [ ] Confirm path confinement.
- [ ] Confirm fail-hard behavior where integrity requires it.
- [ ] Review recovery behavior.
- [ ] Run relevant encryption/signing validators.
- [ ] Run race tests if shared state is involved.
- [ ] Run release-sensitive gates.

## PDF/signing change

- [ ] Preserve render → PDF/A → PAdES order.
- [ ] Test structural invariants.
- [ ] Run `make check-pdfa`.
- [ ] Run `make check-pades`.
- [ ] Run external/harness validation when applicable.
- [ ] Re-sign after any signed-PDF mutation.
- [ ] Avoid claiming trust from self-signed structural evidence.

## Release-sensitive change

- [ ] Run focused tests.
- [ ] Run `make verify`.
- [ ] Run `make license-check`.
- [ ] Run `make release-scope`.
- [ ] Run affected specialized validators.
- [ ] Run `make check-release`.
- [ ] Record unavailable platform/tool evidence explicitly.
- [ ] Verify public documentation matches actual evidence.

------------------------------------------------------------------------

# Appendix D — Troubleshooting Matrix

| Symptom | First checks |
| --- | --- |
| Root Go package will not compile after clean checkout | Confirm `frontend/dist` exists; build the frontend |
| Svelte checks pass but runtime mount fails | `make frontend-smoke` |
| Race detector fails | State ownership, project switching, goroutine lifetime, locks |
| Existing project no longer opens | Migration/schema compatibility, encryption key path, fixture regression |
| Encryption migration fails | Source integrity, already-encrypted state, DEK, SQLCipher export, destination integrity |
| User can reference an unexpected project path | `projectPathFor` confinement and regression tests |
| Export opens but standards validation fails | Use a format-specific validator; do not rely on visual inspection |
| PAdES becomes invalid after export processing | Check for mutation after signing |
| Vulnerability gate changes without source changes | Inspect the live advisory and reachable symbols |
| Frontend types disagree with backend behavior | Regenerate actual `frontend/bindings/`, compare the Go method and editor normalization (4.3), and resolve the explicit DTO mismatch |
| `make verify` fails on generated map/ledger | Regenerate only through the repository-owned target; inspect the diff before committing |
| Release documentation claims fail the scope gate | Reduce/correct the claim or supply the required gate-backed evidence |
| Cross-platform installer bug not caught by CI | Regular CI (`ci.yml`) builds and tests on Linux and runs two jobs on `windows-2025`: `windows-preview` (build, engine and worker tests) and `windows-suite` (all Go and frontend tests); its only macOS job (`assurance`) runs the coverage-ledger check on `main` after each merge. macOS/Windows packaging only builds in `release.yml` at tag push (23.4) |
| Shell gate fails only on Linux CI, intermittently | Ubuntu 26.04's uutils coreutils differ from macOS; `mkdir` is not a lock (15.8) |

------------------------------------------------------------------------

# Appendix E — Glossary

These definitions describe development contracts, not feature-completion claims.
[STATUS.md](STATUS.md) controls current implementation/qualification status.
For user-facing domain terms, see the [User Guide glossary](user-guide.md#glossary).

| Term | Meaning and distinction | Compare with | Read more |
| --- | --- | --- | --- |
| <a id="dev-term-adr"></a>**ADR** | Architecture Decision Record. Acceptance gives a decision its stated authority; a proposed ADR or an accepted target is not proof of implementation. | [Implemented](#dev-term-implemented), [Qualified](#dev-term-qualified) | [22. Documentation and ADRs](#22-documentation-and-adrs) |
| <a id="dev-term-api"></a>**API** | A callable contract between components. A Wails service method is one application API; it is not permission to expose arbitrary database writes to workers. | [Wails-bound method](#dev-term-wails-bound-method), [DTO](#dev-term-dto) | [4. Application Boundaries](#4-application-boundaries) |
| <a id="dev-term-audit-chain"></a>**Audit chain** | Tamper-evident event history under its verification contract. Valid hashes do not encrypt records or establish that the underlying business facts are true. | [SQLCipher](#dev-term-sqlcipher), [Qualified](#dev-term-qualified) | [17. Security Engineering](#17-security-engineering) |
| <a id="dev-term-baseline"></a>**Baseline** | A recorded comparison reference for a plan or measurement. A schedule baseline is distinct from a code commit or test-environment baseline; name which one is meant. | [Snapshot](#dev-term-snapshot), [Source identity](#dev-term-source-identity) | [7. Compatibility Contracts](#7-compatibility-contracts) |
| <a id="dev-term-cancellation"></a>**Cancellation** | A request to stop work through an owned cancellation path. It does not by itself prove the worker exited, resources were reclaimed or a committed effect was undone. | [Reaping](#dev-term-reaping), [Context](#dev-term-context) | [16. Concurrency and Resource Ownership](#16-concurrency-and-resource-ownership) |
| <a id="dev-term-cgo"></a>**CGO** | The Go facility for calling C code, required for the native SQLCipher database path. Native allocations are not all tracked by the Go garbage collector. | [Goroutine](#dev-term-goroutine), [Memory budget](#dev-term-memory-budget) | [6. Data Architecture](#6-data-architecture) |
| <a id="dev-term-context"></a>**Context** | A Go context carrying cancellation, deadlines and request-scoped values. It is not the mutable application/session state or a database transaction. | [Cancellation](#dev-term-cancellation), [Transaction](#dev-term-transaction) | [5. Application State and Lifecycle](#5-application-state-and-lifecycle) |
| <a id="dev-term-dek"></a>**DEK** | Data-encryption key for user project data, persisted wrapped and unlocked in memory. Distinguish it from account credentials, administrator escrow keys and PDF signing keys. | [SQLCipher](#dev-term-sqlcipher), [PHC string](#dev-term-phc-string) | [17. Security Engineering](#17-security-engineering) |
| <a id="dev-term-dto"></a>**DTO** | Data transfer object at a component boundary. The desktop DTO adapter may normalize wire collections for editor views; raw generated bindings retain their wire distinctions. | [Generated bindings](#dev-term-generated-bindings), [Wails bridge](#dev-term-wails-bridge) | [4. Application Boundaries](#4-application-boundaries) |
| <a id="dev-term-durable-acknowledgement"></a>**Durable acknowledgement** | An acknowledgement made after the storage contract required for persistence succeeds. Result availability, volatile queue acceptance and notification delivery are different states. | [Idempotency](#dev-term-idempotency), [Receipt](#dev-term-receipt) | [11. Persistence and Migration Development](#11-persistence-and-migration-development) |
| <a id="dev-term-evm"></a>**EVM** | Earned Value Management. EV is the budgeted value of completed work; PV is planned value and AC actual cost. The method is distinct from any one metric or stored amount. | [Minor units](#dev-term-minor-units), [Qualified](#dev-term-qualified) | [7. Compatibility Contracts](#7-compatibility-contracts) |
| <a id="dev-term-export"></a>**Export** | A generated representation for another tool or audience. It is not automatically a full project backup or an immutable approved/issued record. | [ReportIR](#dev-term-reportir), [Transaction](#dev-term-transaction) | [18. Export Development](#18-export-development) |
| <a id="dev-term-generated-bindings"></a>**Generated bindings** | Generator-owned TypeScript interfaces/functions for the actual Go service. Generate them before frontend checks; hand-written ambient declarations are not equivalent evidence. | [DTO](#dev-term-dto), [Wails-bound method](#dev-term-wails-bound-method) | [4. Application Boundaries](#4-application-boundaries) |
| <a id="dev-term-gomemlimit"></a>**GOMEMLIMIT** | A soft Go-runtime memory target. It is not a hard process-tree limit and does not cover all native allocations or the webview. | [Memory budget](#dev-term-memory-budget), [CGO](#dev-term-cgo) | [16. Concurrency and Resource Ownership](#16-concurrency-and-resource-ownership) |
| <a id="dev-term-goroutine"></a>**Goroutine** | A concurrent Go execution unit sharing its process memory and failure boundary. It is not a worker process or fatal-OOM containment. | [Worker process](#dev-term-worker-process), [Cancellation](#dev-term-cancellation) | [16. Concurrency and Resource Ownership](#16-concurrency-and-resource-ownership) |
| <a id="dev-term-idempotency"></a>**Idempotency** | A replay contract that prevents repetition from duplicating the defined effect. A request identifier alone does not prove safe retry; ambiguous commits require reconciliation. | [Receipt](#dev-term-receipt), [Durable acknowledgement](#dev-term-durable-acknowledgement) | [11. Persistence and Migration Development](#11-persistence-and-migration-development) |
| <a id="dev-term-implemented"></a>**Implemented** | Behavior present in current code/main according to STATUS.md. It does not mean an architecture was merely accepted, a test passed or an installed platform was qualified. | [ADR](#dev-term-adr), [Qualified](#dev-term-qualified) | [22. Documentation and ADRs](#22-documentation-and-adrs) |
| <a id="dev-term-integration-test"></a>**Integration test** | A test exercising collaborating components and their real boundary. It does not alone prove installed packaging, OS containment or release trust. | [Native qualification](#dev-term-native-qualification), [Unit test](#dev-term-unit-test) | [13. Testing Strategy](#13-testing-strategy) |
| <a id="dev-term-memory-budget"></a>**Memory budget** | An allowance under an aggregate resource policy. Application-wide RAM/pressure-based enforcement is planned, not implemented; logical subsystem accounting is not a separate hard heap. | [GOMEMLIMIT](#dev-term-gomemlimit), [Reservation](#dev-term-reservation) | [16. Concurrency and Resource Ownership](#16-concurrency-and-resource-ownership) |
| <a id="dev-term-minor-units"></a>**Minor units** | An exact monetary representation under the currency contract. It is not interchangeable with binary floating point; retain ADR-009 fractional-JPY compatibility. | [DTO](#dev-term-dto), [EVM](#dev-term-evm) | [7. Compatibility Contracts](#7-compatibility-contracts) |
| <a id="dev-term-module"></a>**Module** | A Go dependency/namespace boundary governed by go.mod/go.sum. The isolated Hugo website module is not part of the desktop application module/build graph. | [Wails bridge](#dev-term-wails-bridge), [Source identity](#dev-term-source-identity) | [3. Repository Tour](#3-repository-tour) |
| <a id="dev-term-native-qualification"></a>**Native qualification** | Recorded evidence from the actual installed application on the named OS/profile. A unit test, browser fixture, cross-build or signed binary alone does not qualify the whole workflow. | [Qualified](#dev-term-qualified), [Integration test](#dev-term-integration-test) | [23. Release Engineering](#23-release-engineering) |
| <a id="dev-term-pades"></a>**PAdES** | PDF Advanced Electronic Signatures. Apply signing as the final PDF mutation, after PDF/A processing; validate trust separately from byte integrity and content correctness. | [PDF/A-2u](#dev-term-pdf-a-2u), [Export](#dev-term-export) | [20. PAdES Signing](#20-pades-signing) |
| <a id="dev-term-pdf-a-2u"></a>**PDF/A-2u** | The archival PDF target used by the export path, including Unicode text mapping. It does not by itself prove accessibility, encryption, signature trust or correct calculations. | [PAdES](#dev-term-pades), [Qualified](#dev-term-qualified) | [19. PDF/A-2u](#19-pdfa-2u) |
| <a id="dev-term-phc-string"></a>**PHC string** | The encoded password-hash representation containing algorithm, parameters, salt and result. It is not the password, an encryption key or a project database. | [DEK](#dev-term-dek), [SQLCipher](#dev-term-sqlcipher) | [17. Security Engineering](#17-security-engineering) |
| <a id="dev-term-qualified"></a>**Qualified** | A capability supported by retained evidence for a stated source/build, platform, profile, workload and contract. Passing an unrelated test or accepting a design is insufficient. | [Implemented](#dev-term-implemented), [Test coverage](#dev-term-test-coverage) | [29. Validation Before Handoff](#29-validation-before-handoff) |
| <a id="dev-term-reaping"></a>**Reaping** | Observing and completing owned process termination/cleanup. Sending a kill signal or requesting cancellation is not proof that capacity can be returned. | [Cancellation](#dev-term-cancellation), [Worker process](#dev-term-worker-process) | [16. Concurrency and Resource Ownership](#16-concurrency-and-resource-ownership) |
| <a id="dev-term-receipt"></a>**Receipt** | A record identifying the outcome of an operation under its persistence contract. New generalized command/issue receipts remain gated; a worker result is not proof of host commit. | [Idempotency](#dev-term-idempotency), [Durable acknowledgement](#dev-term-durable-acknowledgement) | [11. Persistence and Migration Development](#11-persistence-and-migration-development) |
| <a id="dev-term-reportir"></a>**ReportIR** | The proposed typed report intermediate representation compiled from reviewed snapshots for consistent rendering. The target contract is not an implemented universal reporting engine. | [Snapshot](#dev-term-snapshot), [Export](#dev-term-export) | [18. Export Development](#18-export-development) |
| <a id="dev-term-reservation"></a>**Reservation** | An admission accounting credit made before expensive work. It is an estimate-based commitment, not ownership of physical RAM; cancellation alone does not release it. | [Memory budget](#dev-term-memory-budget), [Reaping](#dev-term-reaping) | [16. Concurrency and Resource Ownership](#16-concurrency-and-resource-ownership) |
| <a id="dev-term-reuse"></a>**REUSE** | The repository file-level copyright/licensing convention and its validation. A passing licensing check is not a security audit or a complete SBOM. | [SPDX](#dev-term-spdx), [SBOM](#dev-term-sbom) | [21. Dependency Maintenance](#21-dependency-maintenance) |
| <a id="dev-term-sbom"></a>**SBOM** | Software Bill of Materials describing the components in the stated artifact/scope. It is not a vulnerability clearance, provenance attestation or inferred licensing verdict. | [SPDX](#dev-term-spdx), [REUSE](#dev-term-reuse) | [21. Dependency Maintenance](#21-dependency-maintenance) |
| <a id="dev-term-schema-migration"></a>**Schema migration** | A controlled transformation of persistent structure/data. It differs from merely reading a schema level; new project-format changes retain their owner decisions. | [Transaction](#dev-term-transaction), [Source identity](#dev-term-source-identity) | [11. Persistence and Migration Development](#11-persistence-and-migration-development) |
| <a id="dev-term-snapshot"></a>**Snapshot** | A consistent selected view of records/revisions used by a job or report. A multi-project revision vector is not automatically an atomic cross-file transaction. | [Baseline](#dev-term-baseline), [Transaction](#dev-term-transaction) | [11. Persistence and Migration Development](#11-persistence-and-migration-development) |
| <a id="dev-term-source-identity"></a>**Source identity** | The exact reviewed inputs: commit plus relevant working-tree bytes, dependencies/tool identity and artifact relation. HEAD alone cannot describe an uncommitted build. | [Baseline](#dev-term-baseline), [Qualified](#dev-term-qualified) | [14. Repository Verification](#14-repository-verification) |
| <a id="dev-term-spdx"></a>**SPDX** | A vocabulary/model for licensing and software metadata. A file identifier, a REUSE check and a full SBOM have distinct scopes. | [REUSE](#dev-term-reuse), [SBOM](#dev-term-sbom) | [21. Dependency Maintenance](#21-dependency-maintenance) |
| <a id="dev-term-sqlcipher"></a>**SQLCipher** | The SQLite-compatible encrypted database technology used for encrypted project storage. It does not encrypt every application file, export or live process buffer. | [DEK](#dev-term-dek), [PHC string](#dev-term-phc-string) | [6. Data Architecture](#6-data-architecture) |
| <a id="dev-term-test-coverage"></a>**Test coverage** | A measurement of code exercised under the stated instrumentation/run. It is diagnostic evidence, not proof of critical requirements, fault detection or release readiness. | [Qualified](#dev-term-qualified), [Unit test](#dev-term-unit-test) | [13. Testing Strategy](#13-testing-strategy) |
| <a id="dev-term-transaction"></a>**Transaction** | A database consistency boundary for related operations. It is not a long-lived worker job; do not hold one across a queue wait or remote/external work. | [Snapshot](#dev-term-snapshot), [Durable acknowledgement](#dev-term-durable-acknowledgement) | [11. Persistence and Migration Development](#11-persistence-and-migration-development) |
| <a id="dev-term-unit-test"></a>**Unit test** | A focused test of a behavior or decision. It cannot alone establish actual IPC, installed OS enforcement, package lifecycle or trusted signatures. | [Integration test](#dev-term-integration-test), [Native qualification](#dev-term-native-qualification) | [13. Testing Strategy](#13-testing-strategy) |
| <a id="dev-term-wails-bridge"></a>**Wails bridge** | The Go-to-frontend service/runtime boundary. Generated service calls, DTO normalization and runtime events have separate ownership. | [Generated bindings](#dev-term-generated-bindings), [DTO](#dev-term-dto) | [4. Application Boundaries](#4-application-boundaries) |
| <a id="dev-term-wails-bound-method"></a>**Wails-bound method** | An exported App service method callable through generated frontend bindings. It is an adapter, not automatically a safe public extension command. | [API](#dev-term-api), [Wails bridge](#dev-term-wails-bridge) | [4. Application Boundaries](#4-application-boundaries) |
| <a id="dev-term-worker-process"></a>**Worker process** | An independently executing process supervised under the planned ADR-010 boundary. A separate process can isolate failures but is not, by itself, a qualified OS sandbox. | [Goroutine](#dev-term-goroutine), [Reaping](#dev-term-reaping) | [16. Concurrency and Resource Ownership](#16-concurrency-and-resource-ownership) |

Memory admission/isolation and generalized receipt/ReportIR entries above include
planned controls; see the [resource contract](design/resource-resilience.md) and
[reporting sequence](design/reporting-extension/implementation-plan.md). Existing
approved persistence remains distinct from proposed new schemas.

------------------------------------------------------------------------

# Appendix F — Related Repository Documentation

Start at the [documentation map](README.md), which leads to every document
by reader and task. Every file under `docs/` has an entry in the
[documentation ledger](LEDGER.md); `make docs-ledger-check` enforces its
rules. Read these focused documents when working in the corresponding area:

- `ARCHITECTURE.md` — runtime shape, data layout, important
    packages, frontend/release architecture.
- `STYLE.md` — repository, Go, frontend, documentation, and
    security-sensitive coding conventions.
- `ERROR_HANDLING.md` — sentinel errors, wrapping, diagnostics,
    fail-soft/fail-hard behavior, frontend error handling.
- `TESTING.md` — local, frontend, race, PDF, PAdES, release, and
    test-style guidance.
- `SECURITY.md` — local accounts, encryption, secrets, document
    security, audit integrity, release safety.
- `DEPENDENCIES.md` — toolchain, Go/frontend dependencies, external
    validators/tools, dependency-change rules.
- `AGENTS.md` — repository operating rules for automated engineering
    agents.
- `TEST_COVERAGE_LEDGER.md` — test coverage inventory and assurance
    tracking.
- `code-map/` — architectural/API maps. `make code-map` regenerates
    `package-dependencies.json` (first-party import graph) and
    `app-api.json` (every exported method of the Wails-bound App in
    `internal/desktop`, with its file, line, signature and the internal
    packages it uses), and `make verify` fails when either is stale.
    For a package's exported symbols, run `go doc -short ./internal/<pkg>`.
    `recent-decisions.md` is a hand-maintained index.
- `docs/design/` — ADRs (`ADR-NNN-title.md`) and other
    subsystem-specific design proposals, side by side in one directory.
- `Makefile` — authoritative local command orchestration.
- `scripts/` — executable validation and release policy.

------------------------------------------------------------------------

*This handbook is grounded against the repository state as of the
`internal/` package inventory, frontend structure, ADR set, CI workflows,
and Makefile targets verified during its 2026-12-23 revision. Re-verify
the package table, CI platform matrix, and command reference the next
time any of them changes materially — see the source-of-truth hierarchy
in the Preface.*


# Appendix G — Subject Index

Look up subjects and terms alphabetically. Chapter entries lead to instructions;
definition entries lead to individual glossary rows.

| Subject or term | Lookup |
| --- | --- |
| Adding or Changing a Feature | [Chapter](#12-adding-or-changing-a-feature) |
| ADR | [Definition](#dev-term-adr) |
| Agent-Assisted Development | [Chapter](#25-agent-assisted-development) |
| API | [Definition](#dev-term-api) |
| Application Boundaries | [Chapter](#4-application-boundaries) |
| Application State and Lifecycle | [Chapter](#5-application-state-and-lifecycle) |
| Audit chain | [Definition](#dev-term-audit-chain) |
| Autosave | [Chapter](#5-application-state-and-lifecycle) |
| Backend change | [Chapter](#backend-change) |
| Backups | [Chapter](#11-persistence-and-migration-development) |
| Baseline | [Definition](#dev-term-baseline) |
| Bindings | [Chapter](#4-application-boundaries) |
| Cancellation | [Definition](#dev-term-cancellation) |
| Cancellation and cleanup | [Chapter](#16-concurrency-and-resource-ownership) |
| CGO | [Definition](#dev-term-cgo) |
| Compatibility Contracts | [Chapter](#7-compatibility-contracts) |
| Concurrency and Resource Ownership | [Chapter](#16-concurrency-and-resource-ownership) |
| Context | [Definition](#dev-term-context) |
| Data Architecture | [Chapter](#6-data-architecture) |
| Debugging and Troubleshooting | [Chapter](#15-debugging-and-troubleshooting) |
| DEK | [Definition](#dev-term-dek) |
| Dependency Maintenance | [Chapter](#21-dependency-maintenance) |
| Development Environment | [Chapter](#2-development-environment) |
| Documentation and ADRs | [Chapter](#22-documentation-and-adrs) |
| DTO | [Definition](#dev-term-dto) |
| Durable acknowledgement | [Definition](#dev-term-durable-acknowledgement) |
| Encryption | [Chapter](#17-security-engineering) |
| Error Handling | [Chapter](#9-error-handling) |
| EVM | [Definition](#dev-term-evm) |
| Export | [Definition](#dev-term-export) |
| Export Development | [Chapter](#18-export-development) |
| Frontend change | [Chapter](#frontend-change) |
| Generated bindings | [Definition](#dev-term-generated-bindings) |
| Glossary | [Reference](#appendix-e--glossary) |
| Go Backend Development | [Chapter](#8-go-backend-development) |
| GOMEMLIMIT | [Definition](#dev-term-gomemlimit) |
| GoPMgr for Developers | [Chapter](#1-gopmgr-for-developers) |
| Goroutine | [Definition](#dev-term-goroutine) |
| Idempotency | [Definition](#dev-term-idempotency) |
| Implemented | [Definition](#dev-term-implemented) |
| Implementing a Change | [Chapter](#27-implementing-a-change) |
| Integration test | [Definition](#dev-term-integration-test) |
| Licensing | [Chapter](#21-dependency-maintenance) |
| Memory budget | [Definition](#dev-term-memory-budget) |
| Memory pressure | [Chapter](#16-concurrency-and-resource-ownership) |
| Migrations | [Chapter](#11-persistence-and-migration-development) |
| Minor units | [Definition](#dev-term-minor-units) |
| Module | [Definition](#dev-term-module) |
| Native qualification | [Definition](#dev-term-native-qualification) |
| PAdES | [Definition](#dev-term-pades) |
| PAdES Signing | [Chapter](#20-pades-signing) |
| PDF/A-2u | [Chapter](#19-pdfa-2u) |
| PDF/A-2u | [Definition](#dev-term-pdf-a-2u) |
| PDF/signing change | [Chapter](#pdfsigning-change) |
| Persistence and Migration Development | [Chapter](#11-persistence-and-migration-development) |
| Persistence change | [Chapter](#persistence-change) |
| PHC string | [Definition](#dev-term-phc-string) |
| Planning a Change | [Chapter](#26-planning-a-change) |
| Qualified | [Definition](#dev-term-qualified) |
| Reaping | [Definition](#dev-term-reaping) |
| Receipt | [Definition](#dev-term-receipt) |
| Release Engineering | [Chapter](#23-release-engineering) |
| Release-sensitive change | [Chapter](#release-sensitive-change) |
| ReportIR | [Definition](#dev-term-reportir) |
| Repository Tour | [Chapter](#3-repository-tour) |
| Repository Verification | [Chapter](#14-repository-verification) |
| Reservation | [Definition](#dev-term-reservation) |
| REUSE | [Definition](#dev-term-reuse) |
| Reviewing a Change | [Chapter](#28-reviewing-a-change) |
| SBOM | [Definition](#dev-term-sbom) |
| Schema migration | [Definition](#dev-term-schema-migration) |
| Security Engineering | [Chapter](#17-security-engineering) |
| Security-sensitive change | [Chapter](#security-sensitive-change) |
| Signing | [Chapter](#20-pades-signing) |
| Snapshot | [Definition](#dev-term-snapshot) |
| Source identity | [Definition](#dev-term-source-identity) |
| SPDX | [Definition](#dev-term-spdx) |
| SQLCipher | [Definition](#dev-term-sqlcipher) |
| Svelte Frontend Development | [Chapter](#10-svelte-frontend-development) |
| Test coverage | [Definition](#dev-term-test-coverage) |
| Testing Strategy | [Chapter](#13-testing-strategy) |
| Transaction | [Definition](#dev-term-transaction) |
| Unit test | [Definition](#dev-term-unit-test) |
| Validation Before Handoff | [Chapter](#29-validation-before-handoff) |
| Vulnerability Management | [Chapter](#24-vulnerability-management) |
| Wails bridge | [Definition](#dev-term-wails-bridge) |
| Wails-bound method | [Definition](#dev-term-wails-bound-method) |
| Worker process | [Definition](#dev-term-worker-process) |
