<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# GoPMgr current status

**Last reviewed:** 2026-12-23, against `main` at `8ee6b66f` (PR 414): the
platform and toolchain, website, limits, build-assurance, known-defects, and
owner-decision rows were checked against the code, workflows, and CI run
51230719784. Every file path and test name this file cites exists, and
`make docs-ledger-check` checks its links. Other rows were not re-verified;
each stands on the evidence it cites. The previous review was on 2026-12-16
at `2a8847d` (PR 358). Unmerged work is named below.

This file says what is true now. Where it disagrees with an older document,
this file wins for *status*; the older document still stands as the record of
what was decided or measured on its own date. Design records, ADRs and
evidence files are not rewritten to match it.

Change a row only with something to point at: a merged commit, a decision
record or an evidence file. Adopted on 2026-11-11
([decision](review/evaluation-2026-11-10-response-plan.md)).

## Vocabulary

| Word | Meaning |
| --- | --- |
| Implemented | The code is on `main`. Says nothing about qualification on a platform. |
| Recorded evidence | Tests or measurements are written down with their date and commit. |
| Authorized | The owner approved this bounded slice for implementation. |
| Proposed | A design exists; implementing it is not approved. |
| Open | A known problem with no fix on `main`. |
| Blocked | Cannot start until the named decision or prerequisite exists. |
| Unverified | Implemented, but never run on that platform or against that input. |

## Platform and toolchain

| Item | Status | Pointer |
| --- | --- | --- |
| Go 1.27.5 required | Implemented (2026-12-09) | [DEPENDENCIES.md](DEPENDENCIES.md) |
| Wails 3.1.0, Svelte 5, GTK 4 / WebKitGTK 6.0 on Linux | Implemented 2026-11-09 | [migration evidence](testing/wails-v3-migration-evidence.md) |
| macOS 27 minimum (2026-12-08, was macOS 26) | Implemented: bundles require 27.0.0, the app builds with a 27.0 target, and the updater does not offer a build to an older Mac. Built and run on the qualification host, a Mac mini on macOS 27.2.1 (its window opened; contents not yet inspected) | [decision](review/macos-27-minimum-owner-decision-2026-12-08.md) |
| macOS test floor 27.0 (2026-12-22, was 26.0) | Implemented: the guarded test, race, coverage, release and validator builds target macOS 27.0, the app's own minimum, and refuse any other target. A test fails if the bundle's minimum and this floor differ. Direct `go test` and direct runs of the coverage scripts are still not guarded. The hosted runner is CI-only evidence; there is no local macOS 26 host, and the owner's macOS 27 Mac is the only local macOS test host (2026-12-15) | [support policy](engineering/macos26-support-policy.md) |
| macOS release artifact minimum | Open release gate: the release workflow builds the `.dmg` on `xcode-27`, GitHub's image with macOS 27, since 2026-12-22 (`macos-26` before). No release has run on it yet. Before publishing, the downloaded artifact's bundle must declare 27.0.0, its executable's `LC_BUILD_VERSION` must give minos 27.0, and it must open on the Mac mini | [decision](review/macos-27-minimum-owner-decision-2026-12-08.md) |
| Releases from before the update minimum-OS check | Constraint: once an update key is provisioned, never publish a release built from a commit before the macOS 27 change; its manifest would carry no minimum | [decision](review/macos-27-minimum-owner-decision-2026-12-08.md) |
| Native qualification on macOS 27 and Ubuntu 26.04 | Open: installed-app lifecycle, recovery, dialogs, accessibility not qualified | [ROADMAP.md](ROADMAP.md) current focus 1 to 3 |
| Target operating systems | Decided 2026-12-15: Linux, FreeBSD and macOS 27. FreeBSD is a planned intended target only: not supported, built, tested or qualified, and no artifact is produced. Windows stays an unsupported preview | [2026-12-15 decisions](review/owner-decisions-2026-12-15.md) |
| Windows | Unsupported preview by decision (2026-11-14): the installer is still built; the notes of every release the release workflow creates start with `docs/release-notes/platform-notice.md`, which calls it an unverified preview and says Windows is not supported yet (`make release-scope` fails if it is dropped); INSTALL.md and the in-app help say the same. Since 2026-12-23 CI builds the app and runs the Go and frontend tests on Windows Server ([G1-9](design/adr-010-g1-implementation-plan.md#g1-9-workers-disabled)); no Windows desktop has run it. The signed update manifest still offers the Windows installer as an update, by owner decision of 2026-11-16 | [next-alpha plan](next-alpha-release-plan.md) |
| SQLCipher 4.22.0 / SQLite 3.55.0 engine, go-sqlcipher 4.4.2 Go bindings | Implemented (PR 196; refreshed to 4.21.0 on 2026-12-07 and to 4.22.0 on 2026-12-23) | [4.20 evidence](testing/sqlcipher-4.20-upgrade.md), [4.21 evidence](testing/sqlcipher-4-21-upgrade.md), [4.22 evidence](testing/sqlcipher-4-22-upgrade.md) |
| Engine distrusts file schemas (`trusted_schema` off, defensive mode) | Implemented (PR 199) | `internal/sqlitedriver/hardening_test.go` |
| Analytics: Go-native, Arrow-Go for Parquet | Implemented. DuckDB retired 2026-11-02; DataFusion not adopted 2026-11-09 | [DF0-G report](testing/adr-012-df0-g-report.md) |
| Launchpad rules evaluated in Go; `zen-go` removed | Implemented (PR 199) | `internal/templates` |
| Account data (`system.db`) marked with a reader level; a build refuses data marked by a newer one | Implemented (PR 201). Unverified on Windows; v1.1.0-alpha.2 and earlier ignore the mark. Every release's notes must say that going back is unsupported and untested | `internal/users/schema_gate.go`, [platform notice](release-notes/platform-notice.md) |
| Package versions come from version tags only (`v[0-9]*`) | Implemented (PR 200) | `scripts/package-version-lib.sh` |
| Signing, notarization, live update channel | Open: mechanism built, no keys provisioned | [ROADMAP.md](ROADMAP.md) current focus 4 |

## Guide reference navigation

The [user guide](user-guide.md) and
[developer handbook](DEVELOPER_HANDBOOK.md) provide linked contents,
alphabetical subject indexes and cross-linked glossaries.
The in-app Help Guide shares the user glossary and provides direct definition
lookup. Local frontend tests and browser keyboard checks passed; native
installed-app and screen-reader qualification remain unverified.

## Companion website and repository controls

| Item | Status | Pointer |
| --- | --- | --- |
| Companion website source (`website/`, Hugo 0.171.2 unified edition, Hextra v0.13.0) | Implemented (PR 203, PR 204); owner-approved Hugo security update prepared locally on 2026-11-15; the pin moved to 0.171.2 on 2026-12-07 with the dependency update. Opt-in `website-*` Make targets only; no application or release target depends on it | [website/README.md](../website/README.md) |
| Website publication on GitHub Pages | Authorized 2026-12-04 ([decisions](review/owner-decisions-2026-12-04.md)): `.github/workflows/pages.yml` builds and checks the site on every push to `main` and deploys that artifact with `actions/deploy-pages`. Live since 2026-12-04: the first deployment (run 47407010587, from `985c17f`) succeeded and every page was checked on the served site. The undefined acceptance gates A01–A15/R1–R11 and the manual accessibility checks are waived by the owner for this publication, not passed | [website/README.md](../website/README.md), Publication |
| Website `gh-pages` branch publisher | Implemented locally on 2026-11-15; superseded 2026-12-04 by the Actions deploy and not used. Kept in the tree with its tests | `website/tools/publisher.py` |
| Website pages pin the repository files they cite by commit and hash | Implemented (PR 203). A change to a cited file fails the site build until the page is reviewed and re-pinned. Exception since 2026-12-04: the status page's `docs/STATUS.md` dependency is a dated `snapshot`, checked at its reviewed commit only, and the page links to the current file | `website/quality/source-dependencies.json` |
| Website page policy: scripts, styles and data from the site only, no inline script | Implemented (PR 203). A meta tag, because GitHub Pages cannot send headers: another site can still show these pages in a frame. The checker also rejects automatic meta refresh and duplicate attributes (PR 207) | `website/tools/site.py` |
| Website accessibility | Recorded evidence 2026-11-12: axe 4.14.0 reports no violation on 11 pages, light and dark, at four widths; keyboard use of the skip link, search and menus checked. Unverified: a screen reader, browser zoom at 200% and 400% | PR 204 |
| Website tests in hosted CI | Checker CI implemented (PR 206). Production build implemented (PR 207). All 14 hosted checks passed on its final revision `f27c989` on 2026-11-13 (run 43336827515). A configuration guard preserves the reviewed execution contract. Website check is not required for merging | `.github/workflows/ci.yml` |
| Website build on Linux | Historical verification: Ubuntu 26.04.1 and PR 207 hosted CI at `709a31d`, with Go 1.27.4 and Hugo 0.169.0. Hugo 0.170.0 archive and executable provenance is recorded. Since then, hosted CI builds the production site with the pinned Linux Hugo on Ubuntu 26.04 for every pull request and push to `main` (0.170.0 in run 45513566175, 2026-11-24). Hugo 0.171.2 (2026-12-07): `make website-tests website-ci` passed locally on Ubuntu 26.04.1, and hosted CI has built with it since (run 49918784500 on `main` at `2a8847d`, 2026-12-16) | `website/quality/dependencies.json` |
| `main` protected on GitHub: pull requests only, merge commits only, no force-push or deletion, four required checks | Implemented 2026-11-12 as repository ruleset "Protect main", with no bypass list. A setting, not a file in this repository | GitHub repository settings |
| GitHub Actions limited to pinned or allow-listed actions | Implemented 2026-11-30: only GitHub-owned actions and `golangci/golangci-lint-action` may run; workflows pin each by commit hash ([decisions 2026-11-30](review/owner-decisions-2026-11-30.md)) | GitHub repository settings |
| Vulnerability reports go to GitHub's private form | Implemented (PR 203) | [SECURITY.md](SECURITY.md), Reporting |

## Limits that are easy to confuse

| Limit | Value | Where |
| --- | --- | --- |
| Schedule length | 18,250 **working days** per schedule. At least 50 years on any calendar: about 70 on Monday to Friday, exactly 50 if every day is worked. | `kernel.MaxScheduleDays` |
| MSPDI import file | 64 MiB, and 100,000 tasks by default; assignments follow the task limit at two per task, resources one to one, and links at four per task (owner decisions 2026-12-01). Settings offers manual steps of 50,000 up to 2,500,000 and can also offer choices based on a measurement. Either path requires confirmation of the safety warning above the default. | `maxMSPDIImportSize`, `export.DefaultMSPDITaskLimit`. [Measurement](testing/mspdi-import-limits.md) |
| Tabular import result | 10,000 rows, 1,000,000 cells (rows × columns) and 64 MiB of text as JSON writes it; a file over the cell or text limit is refused, not truncated. Parquet also: a footer of at most 16 MiB that would cost Arrow at most 128 MiB to parse, 12,000 schema elements, 3,000 leaf columns, 10,000 column chunks read and a 1 MiB stored Arrow schema. The 64 MiB and Parquet values await owner confirmation | `analytics.MaxImportRows`, `analytics.MaxImportCells`, `analytics.MaxImportBytes`; Parquet limits in `internal/analytics/parquet.go` |
| WBS v2 aggregate | 10,000 nodes | `internal/wbs` |
| Editable schedule activities | Target 50,000, stress 100,000. **Not qualified.** | [OWN-10 plan](testing/ps04-own10-qualification-plan.md) |

The cell limit stops a small file with many columns or distinct JSON keys
from expanding into a dense result (R-21); the text limit bounds total size,
which the owner decided on 2026-12-15 blocks alpha.3 (H1); the Parquet limits
bound the cost Arrow spends setting up a read, which a forged or unusual
layout could raise to many gigabytes (R-24: bounded by limits checked before
each cost; the footer-parse estimate is measured, not proved). See
R-21, R-24 and H1 in the [change review](review/alpha3-change-review.md).

## Security findings

From the [2026-11-09 audit](engineering/code-health-audit-2026-11-09.md) and
the [2026-11-10 evaluation](review/independent-evaluation-2026-11-10.md).

| ID | Finding | Status |
| --- | --- | --- |
| — | 2020 SQLite core | Fixed, PR 196 |
| — | Unbounded schedule length | Fixed, PR 196 |
| — | CSV formula in task ID | Fixed, PR 196 |
| — | Planted triggers, views, virtual tables in a restored backup | Fixed, PR 196 |
| — | The Sigma table migration turned foreign keys back on ignoring any error, so a pooled project connection could keep running without them | Fixed, PR 209 (2026-11-13). Found by a sweep for discarded errors; the restore is read back and a connection that fails it is discarded. Test fails without the fix |
| — | A database read that stops part-way was accepted as complete: the administrator session's sealed-key and attestation checks, the takeover-protection list, and cost baseline approval, which stored a partial sum | Fixed, PR 208 (2026-11-13). Each fix has a test that fails without it, and the lint job rejects the pattern (`rowserrcheck`). Hosted CI passed on macOS 26 and Ubuntu 26.04; not qualified on a native host |
| — | Certificate path read into backups unchecked | Fixed, PR 198 |
| — | No check that every bound App method refuses a caller who is not signed in; four opened a file dialog before checking (one then read the chosen file before refusing) and one changed a process-wide flag. None returned data | Fixed 2026-12-01: the five refuse first, and `app_session_boundary_test.go` refuses any new method that is not classified. Since the same day `app_admin_boundary_test.go` checks that a signed-in standard user is refused every administrator method (no defect found). Since 2026-12-06 `app_admin_boundary_test.go` also sweeps every administrator method against both an ordinary subordinate administrator and a standby successor holding the administrator key, requiring every method and super-administrator-only branch to be classified; the sweep found `users.Store.SetAdmin` returning `nil` on an unchanged role and probing target existence before `requireSuperTx` (letting `App.AdminSetUserRole` on a standard user with `isAdmin=false` return `nil` and invoke `runPendingRotation` for a subordinate), fixed in `internal/users/store.go` |
| SEC-01 | Engine trusts file schemas | Fixed, PR 199 |
| SEC-02 | Tables a restored backup defines are trusted | Fixed 2026-11-11: restore compares the file's tables, columns, column types, constraints, conflict and collation clauses and indexes with the schema this build creates, read-only, before opening it for writing. Empty project files made by v0.9.0-alpha, v0.9.1-alpha, v1.1.0-alpha.1 and v1.1.0-alpha.2 pass, before and after migration (run once on 2026-11-11; not kept as fixtures). Not covered: fuzzed malformed files (NEW-01), backups of projects with data from old releases, and a constraint the backup has removed, which passes by design ([note](../internal/db/schema_allowlist.go)) |
| SEC-03 | Backups contain the private signing key | Fixed 2026-11-11: excluded unless the user ticks the option for that backup; inclusion is audited. Backups made earlier still contain it |
| SEC-04 | 16 low-severity scan items | Triaged 2026-11-13, all sixteen ([triage](review/sec-04-triage.md)). Four were fixed by earlier work, three small defects are fixed (a named-pipe hang in attachment import, `#` in project names, the plaintext opener's `?` guard), the plaintext-copy notice is corrected, one is refuted and one is SEC-09. Decided 2026-11-14 ([decisions](review/owner-decisions-2026-11-14.md)): an increasing sign-in delay without lock-out, the same Argon2id work for an unknown username as for a wrong password, and clearing copied recovery codes after 60 s (or at quit) if the clipboard still holds them are implemented (the clipboard round trip is unverified on the release hosts), and so is offering a confirmed deletion of the plaintext copy once the encrypted project has opened. Open: two further confirmed findings held privately; fixes chosen 2026-11-30 and tracked in private advisory drafts ([decisions 2026-11-30](review/owner-decisions-2026-11-30.md)); one fix is merged, details held privately until a release carries it |
| — | On Windows, a file or data folder outside the user's profile could be opened, and often changed, by other users of the computer, because Windows ignores the modes `0600` and `0700` | Fixed, PR 429 (2026-12-23): GoPMgr sets an access list for the user, SYSTEM and Administrators ([decision and limits](review/windows-private-files-owner-decision-2026-12-23.md)). Network folders keep their server's access, and FAT and exFAT store none. Tested on Windows Server, not on a desktop edition |
| SEC-05 | Windows build of the engine and its random source | Tested on Windows Server since 2026-12-23: encrypted projects are created, read, backed up, restored and replaced by a repaired copy, all of which need the BCrypt random source to start, and files written by SQLCipher 4.4.2 open. Still unverified: a desktop edition, and the quality of the random numbers beyond what BCrypt promises. The WAL-reset test needs Unix file locks |
| SEC-06 | No advisory check for the vendored C engine | Check implemented, PR 209 (2026-11-13) ([procedure](engineering/engine-advisories.md)). Since 2026-12-07 it also covers the vendored LibTomCrypt (finding N-1, step A3): every compiled LibTomCrypt file is pinned, the offline check fails on an unpinned C source or header in the engine folder, and CVE-2019-17362 is `not_affected` (no DER code is compiled); the live scan passed that day (against SQLCipher 4.20.0, before the 4.21.0 refresh merged; the merged record's own scan passed the same day) and failed with that disposition removed. The offline check also covers Objective-C, SWIG and `.syso` files and refuses a subdirectory; C in a `.go` file's cgo preamble is outside it. Offline: `make test` fails when the engine is not the reviewed one. Online: `make engine-advisories` fails on an NVD advisory without a disposition; passed 2026-11-13 with one `not_affected` (CVE-2026-119586, CLI shell only). Since 2026-11-14 ([decision](review/owner-decisions-2026-11-14.md)) the scan is required in `make check-release`, so in every tag's hosted preflight too, and fails on a review more than 90 UTC days old or dated after today; `make release-scope` fails if it is removed or simply weakened (a Makefile written to evade the check is left to review). Not yet run as part of a real tag. On 2026-12-22 the scan gave a false clean result: NVD had stopped answering its exact-version query with version ranges, which hid CVE-2026-119586 and CVE-2019-17362, both already `not_affected`. It now reads each product's whole NVD list and compares versions itself, and fails on versions it cannot compare, on a stale, redirected or incomplete answer, and when a reviewed advisory is missing or stops applying; the live scan of 2026-12-23 (UTC) names both as reviewed. Since the same day the offline check, and so the scan, also fails unless the record covers exactly SQLite, SQLCipher and LibTomCrypt under their CPE names and the SBOM lists the same; before, a deleted component went unscanned. Later that day NVD narrowed CVE-2026-119586 so that it no longer covers SQLite 3.54.1; its disposition was removed after a new review. Not covered: CVEs NVD has not analysed and so does not list for the product. Five of those were in code GoPMgr compiles (CVE-2026-156328, -156329, -156331, -156333 and -156334); the upgrade to SQLCipher 4.22.0 the same day fixed them ([review](engineering/engine-advisories.md#evidence-2026-12-23-utc-sqlcipher-4220)) |
| SEC-07 | Power-loss and hostile-input qualification of migration and restore | Open; depends on the new format |
| SEC-08 | FIDO2 / FIPS security keys | Proposed, approved in principle 2026-10-28 |
| SEC-09 | minimatch, deepmerge (development only) | Rechecked 2026-12-04. The lockfile resolves minimatch 11.0.10 for GHSA-3924-r96c-gp9w. GitHub withdrew the deepmerge advisory. Both npm audits reported zero findings. Rechecked 2026-12-05: `npm audit` and `npm audit --omit=dev --audit-level=high` again reported zero findings, and the verify job now runs the production command ([recheck](DEPENDENCIES.md#advisory-review-2026-12-05)). [Dependency review](DEPENDENCIES.md#advisory-review-2026-12-04). |
| ESC-01 | A pin for a nonexistent escrow key, present before the first key is made, makes making that key fail. Trigger: `system.db` written outside GoPMgr with foreign keys off. Impact: no administrator escrow, and only a log line said so | **Fixed 2026-12-08** by [owner decision](review/owner-decisions-2026-12-08.md): the refusal is recorded in the account history (`escrow_first_key_test.go`). The key is still not made while the pin is there. Recorded once per account name: the same tampering after a cleared pin and a made key writes no second event. Found by T1 inventory |
| ESC-02 | A named standby with no personal key was skipped when the administrator key was replaced: they lost the key, the replacement reported success and nothing recorded it | **Fixed 2026-12-08** by [owner decision](review/owner-decisions-2026-12-08.md): a replacement that is to keep them is refused and changes nothing (`TestAReplacementKeepingAStandbyWithNoPersonalKeyIsRefused`). Found by T1 inventory |

## Architecture foundations

All from [ADR-011](design/ADR-011-normalized-schedule-store.md) and
[ADR-010](design/ADR-010-plugin-architecture.md). Nothing in this table is
authorized for implementation.

| ID | Item | Status |
| --- | --- | --- |
| ARC-01 | Normalized schedule storage | [ADR-011 Amendment 2](design/ADR-011-normalized-schedule-store.md) ratified 2026-12-18. Schedules still live in chart JSON. Schema work needs separate slice approval |
| ARC-02 | New file format and older-writer protection | Ratified layered protection. Implementation approval and older-writer evidence for the final file and directory names are pending |
| ARC-03 | Compact audit bridge | [Disposable encrypted proof](design/professional-scheduling-modernization-plan.md#11-first-format-implementation-slice) verified. Normal writer integration needs separate approval |
| ARC-04 | Typed, revision-checked commands | Contract is ADR-011 §6 plus Amendment 2. Needs a ratified ARC-02 and an approved ARC-03 implementation. Not started |
| ARC-05 | 50,000 editable activities end to end | Open. Needs ARC-01 to ARC-04 and DEC-HARDWARE. Amendment 2 sets no numeric budget |
| ARC-06 | One authority linking schedule, WBS, assignments, cost, baselines | Proposed |
| ARC-07 | Import lineage and custom fields in normalized data | Proposed |
| ARC-08 | Paged or streamed large results | Proposed |

The ADR-010 [G1-2 typed worker contract](design/adr-010-g1-implementation-plan.md#g1-2-wire-contract)
has Go and Java bindings, a generated-output check, and descriptor and
wire fixtures. Local macOS and Ubuntu checks cover the contract and its
fixtures. [G1-3](design/adr-010-g1-implementation-plan.md#g1-3-unix-listener)
adds a native Linux/macOS Unix listener with kernel peer-PID admission and
scoped cleanup. [G1-4](design/adr-010-g1-implementation-plan.md#g1-4-windows-pipe-listener)
adds the single-instance Windows preview named-pipe listener.
[G1-5](design/adr-010-g1-implementation-plan.md#g1-5-unix-process-ownership)
connects Unix PID admission to worker ownership, provisional bounded
shutdown and [private diagnostic drains](design/adr-010-g1-implementation-plan.md#g1-5-unix-worker-diagnostics).
The [Unix bootstrap sender](design/adr-010-g1-implementation-plan.md#g1-5-unix-worker-bootstrap)
hands off one startup frame on private stdin. The reusable Java reader
validates the frame and expiry before returning connection metadata.
A Java startup adapter carries refusals and expiry to the process exit
boundary in a subprocess fixture. The Unix supervisor retains one
credential for transfer to the session verifier and clears unclaimed
keys on expiry, shutdown or observed process exit. The Unix supervisor
keeps the wire expiry armed through key transfer. Timely READY
confirmation completes startup. Otherwise expiry starts bounded
shutdown, even if the session code already holds the key.
Go and JVM components implement the approved
[host-proof encoding](design/adr-010-g1-implementation-plan.md#g1-host-proof-wire-format).
The JVM can build a READY confirmation after validating the host proof
and negotiated versions. The Go exchange waits for READY on the same
gRPC stream before returning success. A per-launch interceptor checks the
G0 worker proof before entering the Go Connect handler and admits one stream.
The [Unix session runner](design/adr-010-g1-implementation-plan.md#g1-5-unix-grpc-session)
registers Connect on the PID-checked listener, enforces the caller's
handshake deadline and releases the admitted stream after verified READY.
A native Go child verifies the host proof before sending READY. The
fixture also covers missing credentials, a stalled handshake and
cancellation during HTTP/2 setup. A Java fixture also completes the
mutual proof exchange over JDK NIO Unix sockets, acknowledges a
same-stream command after READY and withholds READY for an unsupported
protocol selection. The Go negotiation entry point selects the highest
shared protocol minor and record schema, and rejects disjoint ranges
before HostHello. The session validates the host-assigned job ID and
per-direction sequence before delivering worker payloads. It accepts job
data only after Execute is sent, accepts one terminal result and fails a
dispatched job that ends before a terminal result arrives. A failed launch
or session maps to [one stable error code](design/adr-010-g1-implementation-plan.md#g1-6-failure-codes),
and a worker that fails to start is [replaced once](design/adr-010-g1-implementation-plan.md#g1-6-bounded-retry).
A job can upload its source while it receives records, with
[credit enforced in both directions](design/adr-010-g1-implementation-plan.md#g1-6-flow-control)
(TPT-012; the Windows transport has further required tests, see below). Application
integration, the packaged Java worker and packaged qualification remain
open. G1 offers [no debug logs](review/owner-decisions-2026-12-21.md). On Windows the same supervisor
[launches the worker inside a kill-on-close Job Object](design/adr-010-g1-implementation-plan.md#g1-5-windows-process-ownership)
and uses private pipes for its standard streams. Native tests run on the
Windows Server preview runner only. A worker that cannot launch, exits
early, fails its proof or misses the handshake deadline
[reports a typed startup failure](design/adr-010-g1-implementation-plan.md#g1-5-typed-startup-failures).
The supervisor enforces a [host-supplied limit on simultaneous workers](design/adr-010-g1-implementation-plan.md#g1-5-worker-limit),
and a job at that limit waits for a free worker, then reports that plugins are busy;
its value and the memory and scratch budgets come from G2 measurement.
The supervisor also ends a worker that exceeds its
release's [scratch](design/adr-010-g1-implementation-plan.md#g1-5-scratch-limit)
or [memory limit](design/adr-010-g1-implementation-plan.md#g1-5-memory-limit).
It checks at intervals, which is not containment.
A [worker registry](design/adr-010-g1-implementation-plan.md#g1-7-worker-registry)
decides what a bundled worker may be used for. GoPMgr keeps the limits and the
stage of each release: off, which is the default, inspect only, or import
([decision](review/owner-decisions-2026-12-22.md)). The supervisor
[checks a worker's files](design/adr-010-g1-implementation-plan.md#g1-7-verified-launch)
against the release before every start. A test-only
[Java worker](design/adr-010-g1-implementation-plan.md#g1-8-java-worker-launch)
starts that way, from its own trimmed runtime with fixed arguments. On Windows
it reaches the host through a
[pipe bridge](design/adr-010-g1-implementation-plan.md#g1-8-java-pipe-bridge),
tested on the Windows Server preview runner only. The Windows transport is not
final: [desktop editions and a signed, installed app](design/adr-010-g1-implementation-plan.md#g1-8-java-pipe-bridge)
are among what is open. The Java worker tests also pass
[without a network](design/adr-010-g1-implementation-plan.md#g1-8-offline-runs). No worker is
bundled yet. On 2026-12-23 the app, which has no worker code in it, passed the
full suite and every release check on macOS 27 and Ubuntu 26.04
([G1-9](design/adr-010-g1-implementation-plan.md#g1-9-workers-disabled)). On
Windows Server it passed the Go and frontend tests; the release checks have not
run there.

## Professional scheduling work packages

Priorities are in [ROADMAP.md](ROADMAP.md); detail is in the
[modernization plan](design/professional-scheduling-modernization-plan.md).

| Package | Status |
| --- | --- |
| PS-00 Verified baseline | Partial. DEC-HARDWARE designates the 4-CPU x86-64 Linux development server as minimum and the Apple Silicon development Mac as reference. The 50,000-task kernel overallocation benchmark ran on both ([evidence](testing/ps04-own10-qualification-plan.md#50000-task-kernel-diagnostic)). On 2026-12-16 the maintainer approved S0-v2 as fixture cohort 1 ([decision](review/ps00-s0v2-owner-decision-2026-12-16.md)), and an automated, oracle-checked backend harness (Layer A) ran Gantt layout and schedule audit at T0 and T2 in a development container, then on both designated hosts on 2026-12-16 ([results](testing/ps04-own10-qualification-plan.md#designated-hosts-2026-12-16)). At T2 its p95 was 1.24–1.48 s on HW-MIN and 0.52–0.62 s on HW-REC, with every result matching the oracle. The [provisional ceiling comparison](testing/ps04-own10-qualification-plan.md#provisional-ceiling-comparison-2026-12-18) found all eight Linux workloads and all eight lower-load Mac repeat workloads within their ceilings. The first Mac backend run showed contention and mixed results. A single [warm Mac capture](testing/ps04-own10-qualification-plan.md#reference-mac-first-view-calibration-2026-12-18) scored 248.9 ms. Enforcement, other cohorts, native qualification and memory limits remain open. The MR-0 resource contract and per-slice MEM evidence apply |
| PS-01 Normalized connected model | ADR-011 Amendment 2 is ratified (ARC-01). Implementation needs separate approval. Schedules still live in chart JSON |
| PS-02 Schedule-quality audit | **Slice 1 authorized 2026-11-11.** Part a, the 18 rules in `internal/schedaudit`, and part b, the read-only `App.AuditSchedule` method, implemented 2026-11-13. Part c, the findings panel in the CPM editor and the schedule-audit section of combined reports, implemented 2026-11-18 ([§11](testing/PS-02-schedule-quality-audit-spec.md#11-ps-02c-as-implemented-2026-11-18)). Signed (PAdES and GnuPG) reports include audit sections since 2026-11-18 (`7344f757`), built through the reporting service. SQA-024 (the 50,000-task measurement on the S0 hardware profile) remains open. The PS-00 kernel overallocation diagnostic does not exercise the schedule audit; the PS-00 Layer A harness does, with oracle-checked results in a development container and on HW-MIN and HW-REC ([results](testing/ps04-own10-qualification-plan.md#designated-hosts-2026-12-16)); the provisional Layer A ceilings do not set the SQA-024 acceptance budget, so that requirement stays open. Known limit: charts have no way to designate start and finish tasks, so SQ-01 and SQ-02 report every schedule's open start and end. Later slices proposed |
| PS-03 File inspection and interoperability | Partial: MSPDI quick import and export, including task constraints since 2026-11-18 and levelling delays (LevelingDelay) since 2026-11-23; the LevelingDelay reading has not been checked against a file Microsoft Project saved; on 2026-12-08 the owner accepted published references in its place, siding with MPXJ where Microsoft's example conflicts ([decision](review/levelling-delay-owner-decisions-2026-12-08.md)). The parser has a fuzz target. Import size stays 64 MiB, with 100,000 tasks by default since 2026-12-01 (see the limits table above; [measurement](testing/mspdi-import-limits.md)). G2 inspect-only scope endorsed for review after G1. Implementation needs separate approval |
| PS-04 Large-schedule storage, audit, Gantt | ADR-011 Amendment 2 is ratified. Implementation waits for ARC-01 through ARC-05 and their slice approvals. Overallocation rescan fixed by RES-A-1; since 2026-11-21 demand counts the share of each day used, and since 2026-11-23 overallocation is judged over time within the day with assignment calendars (OR-01 contract changes). This design does not specify Gantt rendering |
| PS-05 Connected scheduling workspace | May rely on Amendment 2 for one active generation, one generation revision, and a chart that is a projection after activation. Not started |
| PS-06 Task and Resource Usage | May rely on the sparse timephased segments in Amendment 2. The kernel computes usage. No views |
| PS-07 Resource and financial planning | Partial. May rely on Amendment 2 for cost-owned rates, a schedule reference, and the rule that a forecast is not an actual. Rate-table columns are not specified |
| PS-08 Advanced scheduling | Partial: all 8 constraint types (MSO, SNLT and FNET since 2026-11-18); Monday-to-Friday country calendars only |
| PS-09 Analysis, comparison, reporting | Partial. Go-native analytics; **no DataFusion stage** |
| PS-10 Advanced local-first capabilities | Proposed |
| Provider-neutral integrations | Proposed, approved in principle 2026-10-28. C-01 onward unauthorized |
| Localization (ADR-008) | Phase 1 in progress: catalog, account screens, work-item editors done |

## Resource resilience

Planning direction integrated 2026-11-14; no runtime behavior changed.

| Item | Status | Pointer |
| --- | --- | --- |
| Global/subsystem memory admission and bounded queues | Not implemented. Required development contract MEM-01–12, stages MR-0–5; numeric profiles remain DEC-HARDWARE/OWN-10 decisions | [contract](design/resource-resilience.md) |
| Existing Monte Carlo path | In-process tasks × iterations allocation with fixed input/worker caps; machine-aware preflight and cancellation are the first proposed MR-1 pilot, not implemented protection | `internal/desktop/app_charts.go`, `internal/kernel/montecarlo.go` |
| Heavy-work worker isolation and safe retry | Accepted ADR-010 foundation and proposed ADR-015 detail; production global supervisor/admission and installed OOM containment not established. MR-1 host protection does not wait for G1 | [work sequence](design/resource-resilience.md#work-sequence-and-delivery-gates) |
| Durability and qualification | Per-slice MEM-T01–12 are NOT RUN. No new queued-job journal, every-keystroke guarantee or cross-platform memory claim; existing format/audit/retention gates remain | [assurance](testing/resource-resilience-assurance.md) |

## Reporting and extension planning

Integrated 2026-11-13 against `ac20cbe711d9c03479cf937d82c5b7da991454d3`.
This is documentary reconciliation; no new product behavior was implemented.

| Item | Status | Pointer |
| --- | --- | --- |
| RILD-01 reporting and lifecycle workstream | Workstream establishment recorded in the supplied plan; detailed ADR-014 and RILD-0–7 implementation slices proposed. Existing reports remain partial foundations, not immutable-issue qualification | [ADR-014](design/ADR-014-reporting-integrity-and-lifecycle.md) |
| Secure extension profiles and controls | ADR-015 proposed, source alias ADR-EXT-001. No Wasm runtime, public SDK, new package trust mechanism or community-native execution adopted | [ADR-015](design/ADR-015-secure-extension-platform.md) |
| Requirement preservation and agent sequencing | Documentation integrated: 120 explicit reporting IDs, eight catalog families, 17 architecture contracts and 31 EXT IDs; future qualification states NOT RUN | [sequence](design/reporting-extension/implementation-plan.md), [assurance](testing/reporting-extension-assurance.md) |

## Build assurance (ADR-013)

| Phase | Status |
| --- | --- |
| P0 to P5 | Implemented; see [ROADMAP.md](ROADMAP.md) |
| P2, P3 baselines | Restored 2026-12-05. `make shellcheck` reported 91 scripts and zero findings then, and 97 on `main` at `8ee6b66f` on 2026-12-23 (CI run 51230719784): the three SC2016 hits added 2026-11-19 are statement-scoped literal exceptions. `make shfmt-check` reports zero (97 scripts in that run): `scripts/release-update-ldflags_test.sh` is formatted. The CI job `shell-workflow` runs those checks with `workflow-lint` and `workflow-security` (step B2). The job is not a required branch-protection check |
| P6 | Partly implemented: checkout guard, licensing, pinned govulncheck, native Make environments |
| P7 to P9 | Proposed |

## Documentation structure

Owner decisions of 2026-11-17 (D1–D8, every recommendation accepted) in the
[reorganization plan](design/docs-reorganization-plan.md#7-owner-decisions).

| Phase | Status |
| --- | --- |
| P1: documentation ledger, checker, folder indexes | Implemented (PR 228): every file under `docs/` has an entry in [`ledger.json`](ledger.json) ([readable view](LEDGER.md)); `make docs-ledger-check` enforces the rules. CI also runs the history check (D8) |
| P2a: unpinned merges | Implemented in PR 229: five testing groups combined into `editor-save-atomicity.md`, `editor-guard-errors.md`, `editor-timestamp-boundary.md`, `sqlcipher-cleanup-corrections.md` and `wbs-foundation-evidence-2026-10.md`; the superseded FX options note is an appendix of `governed-presentation-only-fx.md`. Each record is kept as written: the ledger pins each section, `make docs-ledger-check` keeps checking it, and `make docs-ledger-history` compares it with its source at `9ab5d91` |
| P2b: merges and renames that change the pinned `ROADMAP.md` | Implemented in PR 230: the security-keys (v4) proposal fragments combined into `security-keys-v4-design.md` and the provider-integrations (v2) roadmap and test plan into `provider-integrations-v2-plan.md`, records kept as written and pinned in the ledger; the two critical reviews renamed `security-keys-v4-critical-review.md` and `provider-integrations-v2-critical-review.md`, unchanged; `ROADMAP.md` re-pinned and its `/roadmap/` and `/features/` pages re-reviewed |
| P3: the check joins `make verify` | Implemented in PR 231: `make verify`, which CI's Verify job runs, now runs `make docs-ledger-check`, so a document without a ledger entry, a broken link or a rewritten merged record fails the build |
| D8: the history check in CI | Implemented: CI's Verify job checks out full history and runs `make docs-ledger-history` against a pull request's target branch, or the commit a push started from |

## Known defects

| ID | Defect | Status |
| --- | --- | --- |
| BL-2 | `internal/db` and `internal/agile` generated only 32 random bits for new IDs | Generation repaired with 128 random bits with the existing prefix/hex encoding. Existing IDs stay unchanged. Collision-safe creation implemented 2026-11-18: a create whose generated ID is taken is refused (`ErrGeneratedIDCollision`) and writes nothing, in all ten upsert paths. Full Slice C is incomplete. See [scope, regression evidence and follow-up](testing/id-generation-128-bit.md) |
| KRN-01 | A constraint can be out of force without anyone being told. (a) MSO, SNLT and FNET were scheduled as ASAP. (b) `kernel.ApplyConstraintDates` leaves a date constraint unapplied when its date cannot be read or placed | **(a) Fixed 2026-11-18** by owner decision ("support properly"): the kernel arms and schedules all six date constraints, links still win and violations are flagged; both chart mappers carry them; the editor offers all eight types. This changes scheduling results for charts holding these types; baselines are unchanged; no migration. **(b) Fixed 2026-11-18**: the kernel records why a constraint is not applied (invalid date, out of range, no project start); the CPM node and task panel and the Gantt bar show it (`TestApplyConstraintDatesSaysWhyAConstraintIsNotApplied`, `cpm_anchor_test.go`). **Limits fixed the same day** (owner: "fix all identified still open issues"): latest limits read a non-working or pre-start date as the previous working day, and MSO/MFO there are flagged (owner decision "flag as violated"); part-day tasks show on the day their work starts; levelling keeps delays as a separate levelled start, never edits constraints, and flags dates it breaks (owner decision "separate field"; this also fixed a second levelling run removing pins still needed); MSPDI import and export carry constraints. **Follow-ups fixed 2026-11-21** (owner decisions the same day): Monte Carlo applies constraints and levelled starts as the schedule does and refuses what scheduling refuses; editors warn when the schedule changed since levelling; resource demand counts the share of each day a task uses (OR-01 contract change, see `docs/testing/resource-overallocation-contract.md`); levelling works in part days; SQ-09 names levelling only when the levelled start binds. **Fixed 2026-11-23** (owner decisions the same day, recorded in `docs/testing/resource-overallocation-contract.md` and the commits): detection and levelling judge resource use over time within the day, not by the day's total (D-TIME), and both read an assignment's own calendar (D-CAL, resolving F-09); levelled starts keep the share of the day passed (D-STORE) and are stored only where the saved chart needs them; split tasks keep their split days in every schedule, report and export while the split still fits; MSPDI export and import carry levelling delays as LevelingDelay (D-MSPDI) in tenths of elapsed minutes, as MPXJ reads Microsoft Project's files (owner decision the same day; Microsoft's documentation example shows the display unit instead; not checked against a file Microsoft Project saved); a levelled ALAP task keeps its levelled position (owner decision the same day), though MSPDI does not carry ALAP delays; the stale-levelling note also covers the project start, calendar and capacity. **Fixed 2026-11-24**: Gantt edits no longer discard levelled split segments, and Gantt bars are drawn from the split days the schedule uses; Monte Carlo works each split task through its split days (owner decision "follow the split days"). Details in the user guide, Scheduling Constraints |
| KRN-02 | A project start stored as RFC3339 with a time of day moved date constraints. `kernel.DayOffset` walks from the start instant and compares it with midnight-UTC constraint dates, so unless the start was midnight UTC a SNET, FNLT or MFO date landed a working day early or late, while the task dates shown still began on the stored calendar date. The report-export earned value, which passes the current time, also counted any time after midnight UTC as one more completed day. Reproduced in PS-02b review: start `2026-06-01T23:00:00-05:00` gives an MFO on 2026-06-03 offset 2 instead of 3, float -6 instead of -5; `2026-06-01T00:30:00+02:00` gives -4. Plain `YYYY-MM-DD` starts, which the MSPDI import and Project Settings write, are not affected | **Fixed 2026-11-13** (PR 213): `kernel.DayOffset` now compares calendar dates, each read in its own zone, which fixes every caller at once (the schedule, the chart's CPM view, levelling, the split preview and the status-date offsets). Scheduling results change only for a start stored with a time of day; earned value dated today (report exports, the combined report and the CPM editor's EVM panel) no longer counts the current day as completed after midnight UTC, so planned value, schedule variance and SPI drop by one day's planned work there and now match the portfolio, which already stripped the clock. That start-of-day convention was superseded the same day: a status date now counts through the end of that day, and with none entered it is the previous working day, so default-dated figures are unchanged and entered dates include their own day ([decision](review/evm-status-date-owner-decision.md)). Tests: `TestDayOffsetIgnoresTheStartsTimeOfDay`, `TestDayOffsetReadsTheDateInItsOwnZone`, and `TestAuditScheduleJudgesTheScheduleTheAppReports` over offset starts with hand-computed float |
| KRN-03 | Importing a schedule with levelling delays takes time that grows about with the square of its size. `scheduleProjectTasks` calls `kernel.ApplyConstraintDates`, whose `kernel.DayOffset` walks from the project start to each date a day at a time and asks the calendar, which recomputes the year's holidays, whether each day is a working day. A CPU profile of a 20,000-task import with a levelled start on every tenth task put 92% of its 12.3 s there. Measured on an Apple M4 (32 GB): 10,000 tasks took 2.0 s, 20,000 took 12.2 s. | **Fixed 2026-12-02** (PR 293): `ApplyConstraintDates` converts every date against one table of working days, grown once and searched (`workdayTable.dayOffset`), so the calendar is asked about each day of the span once rather than once per task; `DayOffset` and `latestWorkdayOffset` use the same table, so there is one implementation. Results are unchanged: a property test holds the table to the old walk, kept in the test, on weekend-only, US, Japanese, random-holiday and no-working-day calendars, and the 100,000-working-day range is kept. The other callers (charts, documents, audit, levelling) all go through `ApplyConstraintDates`; `StatusDay` converts one date per request. On the same computer a 20,000-task import now takes 0.9 s (was 12.2 s) and time per task stays about 0.05 ms from 10,000 to 40,000 tasks. The post-KRN-03 measurement on that Mac offered no raise because memory per task grew. KRN-04 addresses that memory growth. |
| KRN-04 | Memory an MSPDI import uses grows faster than its size. Measured on an Apple M4 (32 GB), two runs each, heap peak: 10,000 tasks 41 to 81 MiB, 20,000 tasks 160 to 243 MiB, 40,000 tasks 484 to 763 MiB, so the import-capacity measurement finds memory per task rising more than 20% and recommends no raise. An allocation profile of the synthetic import puts the fastest growth in `kernel.ResourceUsage`, which keeps a slice as long as the whole schedule for every resource (21, 93 and 348 MB allocated at 10,000, 20,000 and 40,000 tasks), and then in `charts.Layout` (111, 275 and 738 MB). The synthetic schedule adds a resource per ten tasks and lengthens as it grows, so real schedules may grow less; that is not measured. | **Detector fix and warning gate merged 2026-12-03** (PR 294). One reusable day buffer replaces the dense matrix in detection. The paired synthetic imports showed lower peak Go heap through 40,000 tasks. The probe can extrapolate higher choices, so both Settings and Go require warning confirmation for every choice above 100,000 tasks. Since PR 297 (2026-12-04) the app returns a retryable busy error when a capacity measurement would overlap a real MSPDI file import in the same app instance. Capacity above 40,000 in these runs and large-schedule editing remain unqualified. [Evidence](testing/mspdi-import-limits.md#krn-04-detector-and-settings-policy). |
| KRN-05 | The resource histogram chart builds a demand and a capacity profile per resource spanning the whole schedule, so its memory grows with resources times schedule length. It draws every resource-day, so its output is that size too. | Open, found 2026-12-02 with KRN-04. Opened by hand from a chart, not on import. Unflagged charts avoid per-point color arrays in the Cartesian renderer, and saved generated histograms with a source marker draw without animation. [Measurement and limits](testing/resource-resilience-assurance.md#krn-05-histogram-point-colors-2026-12-04). [Original baseline](testing/resource-resilience-assurance.md#krn-05-resource-histogram-baseline). |
| SIG-01 | Six Sigma list rows (Control Plan, Solutions, SIPOC, VoC) got the ID `<prefix>-<project>-<index>`. After a saved row above was deleted, a new row took the surviving row's ID; the SIPOC and VoC lists are keyed by ID on screen | **Fixed 2026-11-28.** `assignRowIDs` (`internal/sigma/service`) keeps a row's ID unless an earlier row has it and gives the others the lowest free number. It also runs on read, so lists already stored with a repeated ID read back unique and are fixed on the next save. `ids_test.go` fails on the old code. |
| DASH-01 | The Dashboard's Close project button closes the project before it checks for unsaved drafts, so a draft typed in the Cost Control panel is not kept: the leave prompt appears only after the project is closed | **Fixed 2026-12-07**: the button now closes the project only after the unsaved-changes prompt, as the menu's Close Project does (`Dashboard.test.ts`). Found the same day by the [alpha.3 change review](review/alpha3-change-review.md) (R-1); introduced after alpha.2 (`c5c07310`, 2026-11-24). Stored data was not lost |
| PDFA-01 | A signed document or report was still signed and written, untagged, when PDF/A tagging failed; only a log line recorded it | **Fixed 2026-12-08**: every PDF export fails with an error and writes nothing when the PDF cannot be made PDF/A-2u (`TestRender_FailsWhenTheDocumentCannotBePDFA`, `TestTagPDFA_FailsWithNoReport`). Found 2026-12-07 ([change review](review/alpha3-change-review.md), R-3); fixed by owner decision |
| PDFA-02 | A PDF drawn with an unembedded core font, as a style with no registered face produces, was still tagged PDF/A-2u | **Fixed 2026-12-08**: PDF/A tagging refuses a PDF with a font it does not embed (`TestTagPDFA_RefusesAnUnembeddedFont`). Found while fixing PDFA-01 (review R-11); fixed by owner decision |
| PDFA-03 | A user font without bold or italic faces left those styles in fpdf's unembedded core Helvetica, so its document exports were falsely PDF/A, and failed once PDFA-02 was fixed | **Fixed 2026-12-08**: every style borrows the nearest usable face of the same family (`TestRender_RegularOnlyUserFontStillMakesPDFA`). Found while fixing PDFA-02 (review R-12); fixed by owner decision |
| NOTICE-01 | A new account that reused a deleted account's name was shown the deleted account's administrator-access notices and access history, including the reasons given | **Fixed 2026-12-08**: the notice and the history count only events after the name's latest deletion (`TestAccessNoticesSurviveReopeningAndGoWithTheAccount`). Found the same day by the [alpha.3 change review](review/alpha3-change-review.md) (R-6); fixed in public by owner decision |
| CODES-01 | Recovery codes could be replaced without the account password by calling `IssueRecoveryCodes` from the signed-in window | **Fixed 2026-12-08**: it issues codes only to an account that has none (`TestIssueRecoveryCodesNeverReplacesAnAccountsCodes`). Found the same day by the [alpha.3 change review](review/alpha3-change-review.md) (R-7); fixed in public by owner decision |
| PROJ-01 | Deleting a project removed its whole folder, including the backups Project Settings saves there and any project moved into it | **Fixed 2026-12-08**: deleting removes only the project's database files, and the folder only when nothing but a file manager's own folder files (`.DS_Store`, `Thumbs.db`, `desktop.ini`) is left (`TestDeleteProjectKeepsBackupsAndAnotherProjectInItsFolder`, `TestDeleteProjectLeavesDurableRecord`). Found the same day by the [alpha.3 change review](review/alpha3-change-review.md) (R-8); fixed by owner decision |
| PROJ-02 | A project folder moved into another folder was listed but could not be opened, cloned or deleted; a file of another name in a project folder could be opened though it was never listed | **Fixed 2026-12-08**: opening, cloning and deleting accept exactly what the list shows, with no symbolic link in any folder on the way (`TestListedProjectsAndOnlyThoseOpen`). Found by the [alpha.3 change review](review/alpha3-change-review.md) (R-9); fixed by owner decision |
| PROJ-03 | A project that failed to open closed the project that was open, while the screen kept showing it and later calls failed | **Fixed 2026-12-08**: the new project is opened and checked before the open one is closed (`TestOpenProjectFailureLeavesTheOpenProjectOpen`). Found by the [alpha.3 change review](review/alpha3-change-review.md) (R-10) |
| KRN-06 | Saved split days could hang the app. A chart segment wider than an int holds (about 9.2e18 days) passed the day count once converted to an int and was walked forever, so scheduling, earned value, reports or Monte Carlo froze or ran out of memory; a segment far past the schedule limit gave a finish about 10^15 days out; a NaN start counted no days | **Fixed 2026-12-09**: split days apply only when every segment is a finite whole-day span within the allocation limit and the widths add up to the duration, compared as floats (`TestRebuildSplitDays`). Found by the kernel review of the [alpha.3 change review](review/alpha3-change-review.md) |
| KRN-07 | A levelling delay read from a file between about 153.7 and 210.2 million minutes wrapped `time.Duration` negative and was dropped without being reported as skipped | **Fixed 2026-12-09**: the limit is also capped at what `time.Duration` holds, so such a delay is reported as skipped (`TestApplyLevelingDelays`). Found by the same review |
| KRN-08 | An as-late-as-possible task is moved to its late dates without regard to its links. When a later limit is violated its late start can fall before its predecessor's finish, and an ordinary successor keeps the start it had before the move, so the Gantt chart shows work before its prerequisite with nothing flagged | **Fixed 2026-12-09** by owner decision ("as late as successors allow"): an ALAP task moves as late as its late finish and its successors' scheduled dates allow, never earlier than its links put it, and no other task moves. This is not Microsoft Project's rule, which starts the task at its late start and moves its successors after it, so the two can show different ALAP dates. An ALAP task an ordinary successor holds back keeps that successor's float, so it is no longer always critical: critical colouring, Monte Carlo criticality and levelling's critical-first order change for it, and the high-float audit rule can name it. Levelling starts an ALAP task from its new position. `TestALAPMovesAsLateAsItsSuccessorsAllow` (hand-worked cases) and `TestALAPPlacementOnRandomNetworks` (every link holds, each ALAP task is as late as it can be, other tasks unchanged, checked with the link rule only); the frozen reference pass follows the new rule. Found by the same review; the old move predated alpha.2 |
| KRN-09 | A constraint date before the project start is converted by walking the calendar again for each task, so the KRN-03 slowdown returns for imports with old constraint dates (about 3.65 million workday checks for 1,000 tasks with a ten-year-old date) | **Fixed 2026-12-09.** The shared table now also keeps the working days before the start, grown back only as far as the earliest date converted, so each day is asked about once. `TestApplyConstraintDatesAsksEachDayOnce` now includes a ten-year-old date (each further task asked 31.9 times before the fix, at most 4 after); `TestDayOffsetKeepsItsRange` holds the 100,000-working-day limit before the start. The dates computed are unchanged, checked against the day-by-day walk |
| KRN-10 | Two scheduling steps take time that grows with the square of the task count: the topological sort re-sorts its ready list after each task (2.1 s for 40,000 successors of one task), and levelling rescans every waiting task for each one it places (1.9 s for 8,000 chained tasks) | **Fixed 2026-12-09.** Both now keep their ready tasks in a heap, ordered exactly as before; on the review host the 40,000-successor sort takes 31 ms and the 8,000-task chain 9.8 ms, and the existing 10,000-task levelling benchmarks fell from about 1.6 s to 93 ms and 194 ms. 4,000 random networks schedule and level byte-identically before and after. Both predated alpha.2. Not measured against an approved budget |
| EVM-01 | The schedule editor coloured SPI and CPI by value alone, so a defined index of 0 (planned work with nothing earned) showed in neutral grey instead of red | **Fixed 2026-12-09**: the colour follows `spi_defined` and `cpi_defined`; an index with no denominator stays neutral (`CPMEditor.test.ts`). Found by the same review |
| PROJ-04 | Restoring a backup failed on a drive without a no-replace rename (ExFAT and FAT on macOS, NFS and sshfs on Linux), and a restore or a newly encrypted project could be lost to a power loss just after it finished, as no folder was synced | **Fixed 2026-12-08**: restore falls back to a hard link, then to a checked rename in its own new folder, and syncs the folders it creates (`TestPublishRestoredFileDoesNotReplaceExistingEntries`, `TestRestoreArchivalBundleFailsWhenItCannotBeMadeDurable`). Linux fallbacks untested on a real volume; power-loss qualification remains SEC-07. Review R-4; fixed by owner decision |
| EXP-01 | Every export to a drive without hard links, such as an ExFAT or FAT USB drive, failed | **Fixed 2026-12-08**: such exports are written with an exclusive create, which never replaces a file (`TestCopyToNewFileNeverReplacesAnEntry`). Verified on macOS ExFAT and FAT. On Linux (vfat answers EPERM) and Windows (FAT32 answers ERROR_NOT_SUPPORTED, exFAT ERROR_INVALID_FUNCTION) the fallback is taken by the documented error codes but has not been run on such a drive. Review R-13; fixed by owner decision |
| PROJ-05 | macOS AppleDouble companions ("._" files) beside a legacy flat project or a user font were listed as a project or a font family | **Fixed 2026-12-08**: listing, opening and the user-font scan skip them (`TestEnumerateProjectsSupportsBothLayouts`, `TestProjectPathForAcceptsCurrentAndLegacyExtension`, `TestAvailable_SortsBundledBeforeUserThenByName`). Review R-14 |
| CI-01 | The CI tool install (`make tools-install`) made GitHub API requests without a token and failed when the runner's shared address had used up GitHub's unauthenticated limit (PR 336, 2026-12-09) | **Fixed 2026-12-09** by owner decision ([record](review/owner-decisions-2026-12-09.md)): the install steps pass the workflow's read-only token to mise through one variable. `provision_test.py` holds the wrapper to it, and `make config-check` holds `ci.yml` to it |
| REL-13 | When two saves in one project overlapped, one often failed with "database is locked" (50% to 72% of 300 pairs for each kind of save). A signed combined report could also miss its audit entry, because that failure was only logged | **Fixed 2026-12-22**: project transactions take the write lock when they begin, so a save waits up to five seconds for its turn (`TestSaveWaitsForAnotherConnectionsWrite`). Recovery-code changes had the same fault (REL-14). [Report](testing/reliability-2026-12-22.md). A signed combined report or single document is now released only after its audit entry is written and synced to the disk, where a later checkpoint cannot lose it either ([combined reports](review/owner-decisions-2026-12-22.md), [single documents](review/signed-documents-and-workers-owner-decisions-2026-12-22.md), `TestAppendAuditEventIsSyncedAndRestoresTheConnection`, `TestSignedCombinedReportIsNotReleasedWithoutItsAuditEntry`, `TestSignedDocumentIsNotReleasedWithoutItsAuditEntry`). A real power loss is not tested (SEC-07) |
| REL-19 | On macOS a power loss could take back the deletion log's "requested" entry after the project was removed. The log synced each commit with a plain `fsync`, which leaves the data in the drive's own cache | **Fixed 2026-12-22**: every connection of the log now runs with `synchronous=FULL` and `fullfsync=1`, reads both back and is refused if either is missing, so the deletion stops (`TestDeletionLogSyncsEveryCommit`, `TestDeletionLogRefusesAConnectionThatSyncsLess`). On macOS each commit then asks the drive to empty its cache (`F_FULLFSYNC`) before the project is removed; other systems ignore `fullfsync` and rely on `synchronous=FULL`. The tests prove the settings, not what the drive does: on a volume that refuses `F_FULLFSYNC`, SQLite falls back to a plain `fsync` without an error. A real power loss is not tested (SEC-07) |
| REL-20 | After a refused scenario promotion, or a scenario save that failed on a database error while it turned off the previously active scenario, the transaction stayed open with the project's write lock. Every later save then failed with "database is locked" until the project was opened again. The promotion case needs a project file with inconsistent scenario data. Found when the Go tests first ran on Windows, which refuses to delete a file that is still open | **Fixed 2026-12-23**: every transaction in `internal/db` that a scenario, baseline or document change opens now always ends in a rollback, which does nothing after a commit (`TestPromoteScenarioChartToBaseline_RejectsCrossProjectSourceChart`, `TestSaveScenario_FailureWhileDeactivatingReleasesTheProject`) |
| REL-21 | The Six Sigma statistics could use numbers that were not entered. A comma at the end of the dataset added a zero, which can turn a capable process into an incapable one (Cpk 1.22 became 0.07 in one example). An unreadable Pareto count was dropped before the lists were compared, so later counts could move to other categories. A file import read the start of a longer text, such as 2026 from "2026-12-23" or 1 from "1,5". When a calculation failed, the Cp and Cpk of the previous dataset stayed beside the new mean. A category name entered twice stopped the Pareto chart from drawing | **Fixed 2026-12-23**: a blank adds nothing, an entry that is not a finite number is named and nothing is calculated, each count stays with its category, an import counts the cells it leaves out, and earlier results are removed before a new calculation (`SigmaProjectView.test.ts`). GoPMgr does not store these results; any copied elsewhere from a dataset that ended in a comma should be calculated again |
| REL-22 | The DORA dashboard, the stakeholder list, the supplier catalog and the chart picker could show the answer to an earlier choice. If the user changed the time window, category or search while a request was running, the answer that arrived last won, whichever it was. When the new choice failed to load, the dashboard and the stakeholder list kept the earlier figures or rows under it | **Fixed 2026-12-23**: only the newest request may change the list, the error or the loading state, a failed load shows its error without earlier data, and each view loads once when it opens (`DORADashboard.test.ts`, `StakeholderManager.test.ts`, `ProcurementCatalog.test.ts`, `ChartPicker.test.ts`) |
| REL-23 | On the Kanban board, a refresh that failed after a card was moved, saved or deleted showed nothing, so the board could be out of date without a sign. The board and the backlog also reported every failure to open an item as "That work item no longer exists", even when the database was only locked, and said that the list had been refreshed when it had not. A card moved while an earlier refresh arrived could jump back on the screen, although the move was stored | **Fixed 2026-12-23**: a failed refresh says that the board may be out of date, only a deleted item is reported as deleted, and a stored move always shows (`KanbanBoard.test.ts`, `Backlog.test.ts`, `TestDeletedWorkItemIsReportedAsNotFound`) |
| REL-24 | Deleting a chart, document or work item wrote its audit log row first and ignored a failure to write it. A delete could go ahead without a row, and a delete that was refused or found nothing could leave one | **Fixed 2026-12-23**: each delete and its row are stored in one transaction. A delete that cannot be logged is refused with an error (`TestDeletesAndTheirAuditRowsAreStoredTogether`) |
| REL-25 | Cloning a project that was not open ignored a failure to copy its `-wal` file, which can hold the latest saved data after a crash. The clone was reported as made, without that data. A failed clone also left its folder behind | **Fixed 2026-12-23**: a project file that cannot be copied stops the clone with an error, and its folder is removed (`TestCloneFailsWhenAProjectFileCannotBeCopied`) |
| REL-26 | Damaged data was read as empty. A Six Sigma section that could not be read changed the readiness score, was left out of the exported report without a word, or, for the charter, crashed the phase change. In a project without a CPM chart, damaged task links in the old task table were dropped, which shortens the schedule. The standard deviation of one value was not a number | **Fixed 2026-12-23**: each of these is now an error that names the section or task, and statistics need two values (`TestSigmaDamagedSectionIsReported`, `TestOldTaskTablePrecedents`, `TestOneValueIsRefused`) |
| REL-27 | A Gantt chart with more tasks than fit on the page was cut off in the PDF without a word, and so were long chart legends. Axis values above about 9.2 × 10^18 printed as another number or as "-". A long task name could be cut inside an accented letter | **Fixed 2026-12-23**: the PDF says how many rows or legend entries it leaves out, very large values print in short form, and names are cut between letters (`gantt_test.go`, `stats_test.go` in `internal/charts/pdfrender`). A Gantt chart still takes one page: printing the remaining tasks on further pages is open |
| REL-28 | An update request followed a redirect to plain HTTP. Printing kept any amount of a print command's output in memory, and could wait past its 30-second limit for a process left behind. A Windows printer that saves to a file was offered for the recovery code if it had been renamed | **Fixed 2026-12-23**: update requests stay on HTTPS and stop after 10 redirects; print output and waiting are limited; a Windows printer's driver is checked as well as its name (`internal/update/install_test.go`, `internal/printing/printing_test.go`). Opening a folder or installer on macOS now gives up after 30 seconds. The signature and checksum of an update were always checked. Printing itself has still not been run on Windows, where the print queue does not show the job title |
| REL-29 | The release gate skipped a check without a word if its script was missing, and reported a missing Go as a race. It also hid why the encrypted database check failed | **Fixed 2026-12-23**: every check is required, a missing Go stops the gate first, and the database check's output is shown (`scripts/release-native-env_test.py`). In the memory-safety scan, staticcheck, gosec and govulncheck stay optional and are reported as skipped; CI runs a pinned govulncheck |
| REL-30 | Three script tests were run by no gate, and the tests of the veraPDF installer stopped at a failed download, so they checked nothing. A stopped PDF check left scratch files behind, and the PDF/A gate hid why a sample could not be generated. Windows and publishing jobs used runner labels that move | **Fixed 2026-12-23**: `make verify` runs the three tests, the installer tests must reach the installer, scratch files are removed, Go's errors are shown, and the runner labels are fixed (`windows-2025`, `ubuntu-26.04`). The Windows package reads its version through `wails-build-config.py`. The new labels have not yet run in a release |
| REL-31 | On Windows, cancelling a file dialog showed an error, because Wails reports a cancel there as a failure. On every system, a failed import or restore showed nothing if the error, such as a file name in it, contained "cancelled" | **Fixed 2026-12-23**: a cancel counts as no file chosen on every system, and only the exact cancel message is left out (`wails_runtime_test.go`, `Dashboard.test.ts`, `ProjectPicker.test.ts`). The Windows dialogs have not been tried by hand |
| REL-32 | A project without a time zone could not be saved if its stored country was "UK" or had no calendar of its own, because the default time zone was refused. The app itself offers only listed countries, so this needs a file written elsewhere. A mistyped year listed holidays for thousands of years. If the holidays could not be listed, a saved move on the timeline was reported as failed. The auto-save timer never stopped | **Fixed 2026-12-23**: the default time zone is always accepted, a holiday range over 200 years is refused with a message, the timeline reports holidays on their own, and the timer runs only while auto-save is on and an editor is open (`calendar_test.go`, `TimelineView.test.ts`, `autosave.test.ts`) |
| REL-33 | If a Six Sigma section (SIPOC, customer needs, solutions, control plan or Fishbone) could not be loaded, a blank form was shown, and saving it replaced the stored data. A charter that could not be loaded also left the Fishbone blank. Saving the customer needs discarded charter text that was not saved yet | **Fixed 2026-12-23**: a section that cannot be loaded shows why, with Retry, and offers nothing to edit or save, also while it is still loading. Each part loads on its own, and saving the customer needs leaves the charter alone (`SigmaSectionLoad.test.ts`, `SigmaProjectView.test.ts`) |
| REL-34 | No Six Sigma project could leave the Define phase, and few could have left Analyze. Define needs 6 of 7 checks, and the charter form had no field for two of them, the sponsor and the scope, so the best score was 71%. Analyze needs three whys for one cause, but the dialog split them only at a "→" character, so typed lines counted as one why | **Fixed 2026-12-23**: the charter form has Sponsor, In Scope and Out of Scope, the Six Sigma report also prints Out of Scope and no longer drops a charter that has no problem statement, and each line in the 5 Whys dialog is one why (`SigmaProjectView.test.ts`, `SigmaFishbone.test.ts`, `sigma_report_test.go`) |
| REL-35 | A chart or document whose stored data could not be read opened as a blank form, and the next save, timed or typed, replaced what was left. The WBS editor wrote the blank chart as soon as it opened. A document that could not be loaded said "Loading..." for good | **Fixed 2026-12-24** ([owner decision](review/audit-owner-decisions-2026-12-24.md#2-damaged-charts-and-documents)): every chart editor and the document editor says that the data is damaged, and offers nothing to edit, save or export. After levelling, a chart that cannot be read keeps its editor frozen. Damage inside a list entry is not detected (`damaged-chart.test.ts`, `stored-object.test.ts`, `CharterEditor.test.ts`, `GanttEditor.test.ts`, `CPMEditor.test.ts`) |
| REL-36 | Leaving a Six Sigma project, closing the window or advancing its phase dropped unsaved text without asking. Advancing also checked the stored text, not the text on screen | **Fixed 2026-12-24** ([owner decision](review/audit-owner-decisions-2026-12-24.md#4-unsaved-six-sigma-text)): the charter, SIPOC, customer needs, solutions, control plan and Fishbone (with text typed in its open dialogs) use the app's unsaved-changes prompt, and advancing asks first. Text typed during a save stays unsaved, and nothing can be typed while the phase advances. There is no timed save. Measure and Pareto entries are never stored, so they are not covered (`SigmaSectionLoad.test.ts`, `SigmaProjectView.test.ts`, `SigmaFishbone.test.ts`) |
| REL-37 | The SIPOC readiness check asks for an element in each category but counted elements, so five suppliers passed it, and the phase card said "Completed" | **Fixed 2026-12-24** ([owner decision](review/audit-owner-decisions-2026-12-24.md#3-sipoc-readiness)): both need an element in every category, so a project that passed before can fail now. A row with no description still counts (`readiness_test.go`, `status_test.go`) |
| REL-39 | A Six Sigma tool was marked completed while Advance Phase still listed parts of it as missing: the Project Charter with only a problem statement, the Solution Matrix with one selected solution, and the Control Plan with one owner. Voice of Customer and 5 Whys always said "Not started". Saving the Fishbone, solutions or control plan did not update the status | **Fixed 2026-12-24**: the status comes from the tollgate's own checks and updates after each of these saves (`status_test.go`, `SigmaProjectView.test.ts`). The Pareto Chart, the Measure tools, the Pilot Plan and the SOP Builder still always say "Not started": nothing about them is stored |
| PROJ-06 | Check and repair failed when an index disagreed with its table, as after a lost disk write, and a backup of such a project is refused, so it could be neither repaired nor backed up. SQLite's `VACUUM INTO` copies an index as it is, so the rebuilt copy failed the check before the swap | **Fixed 2026-12-23**: the repair rebuilds every index of the copy from its table before the copy is checked (`TestRepairRebuildsAnIndexThatDisagreesWithItsTable`, plain and encrypted). When an index still lists a record its table lacks, the screen and the log name the table and advise comparing with a backup. The first version of the fix, merged the same day, did not warn when the table had lost all its records, because `VACUUM INTO` skips the indexes of an empty table; the index in the damaged file is now asked too (`TestALostRecordIsNotHiddenByRebuildingThePartialIndex`). The repair cannot tell which of the two was right, or notice a lost write that left both in agreement. If the records break a uniqueness rule, it is refused and the project is left as it was. The rebuilt copy is now readable by its owner only; `--repair` used to leave it readable by other accounts where the folder allowed it |
| SEC-11 | An account whose name had been used before could miss the notice that an administrator may have made its recovery codes, get one it should not, or see the wrong administrator named: the events of the deleted account were counted too | **Fixed 2026-12-23**: only events since the name's last deletion count (`TestRecoveryCodeNoticeIgnoresAnEarlierAccountOfTheName`). A missed notice appears after the next start |
| CI-02 | The macOS "Assurance checks" job (REUSE and coverage ledger) was cancelled without ever being assigned a runner, 15 minutes after it was queued, on the runs for PRs 335 and 336 (2026-12-09). It is not a required check, so PR 335 merged without it; its coverage-ledger checks had passed locally on macOS | Open; the cause is outside the repository. GitHub could not supply a free macOS arm64 runner: each such job ends after 15 minutes with GitHub's annotations "The job was not acquired by Runner of type hosted even after multiple attempts" and "Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times". In the last 100 CI runs on 2026-12-09, 10 ended this way, all from 2026-12-07 onwards; other jobs on the same label waited up to 10 minutes and passed. By owner decision on 2026-12-09 no paid runner and no Intel runner is used, so the label stayed `macos-26`. On 2026-12-22 it got worse: none of the nine attempts from 15:46 to 19:59 UTC got a machine. The last of them ran on `xcode-27`, a standard Apple silicon image with macOS 27, so that image did not help. The job stays on that image, because it has the oldest macOS the app supports. By [owner decision on 2026-12-22](review/macos-check-after-merge-owner-decision-2026-12-22.md) the job runs on `main` after each merge and not on pull requests, so a missing machine no longer fails a pull request. The license check is a job of its own on Ubuntu and runs on every pull request. The row stays open: the job on `main` can still be canceled. That is no pass. Rerun it ("Re-run failed jobs", or `gh run rerun <run-id> --failed`) until it is assigned a machine |
| CI-03 | The Verify job failed when Maven Central refused the runner's address (HTTP 429) for longer than the three minutes Maven retries, on PRs 412 and 414 (2026-12-22) | **Reduced 2026-12-22**: CI keeps Maven's downloads between runs. With them in place the Java check sends no request, checked on macOS with an unreachable repository address. A run that finds nothing kept (the first one, or after GitHub drops it) can still be refused; rerun the job. A version change downloads only what is new. The download of `protoc` in the step before asks Central, then Google's mirror, on every run |

## Owner decisions

Decided 2026-11-14 ([record](review/owner-decisions-2026-11-14.md)). Each
authorizes only the slice named; the last column says which are implemented.

| Decision | Chosen | Authorizes |
| --- | --- | --- |
| DEC-ADVISORY-SCAN | Release gate, review at most 90 days old | `make engine-advisories` in `check-release`: implemented |
| DEC-AUDIT | Approve the bridge design; 2026-11-30: implement with the format work | First slice verified on a disposable encrypted copy. Normal writer integration is a separate gate |
| DEC-FORMAT | Ratified 2026-12-18 after the walkthrough (1A) | Amendment 2 defines absent reference storage and normalized read views. The first disposable-project proof was approved and verified. Format gating and activation need separate approvals |
| DEC-HARDWARE | Two profiles: mid-range laptop minimum, Apple Silicon reference; 2026-11-30: the 4-CPU x86-64 Linux server is the minimum | PS-00 fixtures and measurement; budgets after measuring |
| DEC-INTEROP | G1 retains conditional authorization. The maintainer [accepted published references](review/levelling-delay-owner-decisions-2026-12-08.md) for levelling-delay fidelity and endorsed the G2 inspection scope for review after G1 on 2026-12-18 (4A) | G2 implementation and G3 need their own authorization |
| DEC-WINDOWS | Unsupported preview | Windows artifacts labelled unverified; no support claims: implemented |

SEC-04's security choices of the same day are in the SEC-04 row above.

Decided 2026-11-30 ([decisions 2026-11-30](review/owner-decisions-2026-11-30.md)): fixes for SEC-04 items 14 and 15, a `SaveChart`
version column (REL-04; implemented 2026-12-01: the store refuses a stale save
and the editor offers to reload or overwrite; an edit made during levelling is
no longer refused or silently lost, REL-07), the GitHub Actions allow-list, Hugo 0.170.1 for the
website, and the rows marked 2026-11-30 above.

Decided 2026-12-01: Undo in the chart editors puts back only the deleted
item, keeping edits and levelling done since, and says so when it cannot
(REL-09 in the [reliability report](testing/reliability-2026-11-28.md);
implemented the same day, with REL-10, the risk matrix's Remove item).

Decided 2026-12-01: an MSPDI import takes 100,000 tasks by default, and
assignments at two per task (first one to one, raised the same day), and
refuses a larger file with a clear message. A user may raise the limit in steps after an optional measurement of
their computer that recommends safe values, or without it through a manual
override behind a safety warning ([measurement](testing/mspdi-import-limits.md)).

Decided 2026-12-04 ([record](review/owner-decisions-2026-12-04.md)): publish
the website through a GitHub Actions deploy, with the undefined acceptance
gates and manual accessibility checks waived, and add a dated project status
page.

Decided 2026-12-09 ([record](review/owner-decisions-2026-12-09.md)): the CI
tool install passes the workflow's read-only token to mise through one
variable (CI-01), an exception to ADR-013 P1's rule against caller tokens;
implemented the same day.

Decided 2026-12-18: ADR-011 Amendment 2 ratified, provisional OWN-10
Layer A ceilings accepted for the next comparison run, and G2 inspection
scope endorsed for review after G1. See the [scheduling plan](design/professional-scheduling-modernization-plan.md#11-first-format-implementation-slice)
for the first format slice and subsequent gates.

Decided 2026-12-05 ([record](review/owner-decisions-2026-12-05.md)), on the
[2026-12-04 audit response](review/pre-plugin-audit-response-plan-2026-12-05.md).
The table says which slices are implemented:

| Decision | Chosen | Authorizes |
| --- | --- | --- |
| DEC-CI-GATES | All checks, staged | Shell baselines restored 2026-12-05 (step A6). The memory-scan job fails when the scan fails (step B1): `continue-on-error` is gone, and `make config-check` rejects that flag, a discarded or relocated scan command, and a condition, dependency or shell that skips the scan. The shell and workflow job runs `make tools-bootstrap` and `make tools-install` and then ShellCheck, shfmt, actionlint and zizmor (step B2). `make config-check` rejects skipping that job, a discarded or relocated check, and a condition, dependency or shell that skips a check. Neither of those jobs is a required branch-protection check. The verify job runs `make tools-bootstrap` and `make tools-install` and then a pinned, hash-checked gitleaks 8.30.1 scan of full history (step B3). `make config-check` rejects skipping that scan, a discarded or relocated command, a shallow checkout, and a condition, dependency or shell that skips it. The verify job is already a required check, so a failed scan fails that check; this change does not edit the branch-protection ruleset. The same job runs `make frontend-audit` (`npm audit --omit=dev --audit-level=high`) after the frontend install (step B4). `make config-check` rejects skipping that audit, a discarded or relocated command, and a condition or shell that skips it. A high or critical production advisory fails the verify job. Still one pull request, not started: Dependabot for `/website`. Branch protection changes beyond the existing required checks stay a repository setting |
| DEC-LINT-SET | Full set | errorlint, bodyclose, sqlclosecheck, nolintlint, forbidigo, gosec, tagliatelle (Wails structs only), one per PR. errorlint enabled 2026-12-07 (69 findings: 54 fixed, 15 adjudicated in place), bodyclose 2026-12-07 (1 finding, fixed) and sqlclosecheck 2026-12-07 (39 findings across 23 files, all fixed with deferred Close, 0 suppressions); see [Stage C](review/pre-plugin-audit-response-plan-2026-12-05.md#stage-c-stronger-go-lint-dec-lint-set-decided-2026-12-05). nolintlint next |
| DEC-CI-PLATFORMS | Drop Windows 10; add CI | Windows 10 leaves G1's targets (supersedes P04-D5). The maintainer accepted the existing `macos-26` Assurance Go test pass for D2 (2026-12-15); the job runs on macOS 27 since 2026-12-22 (CI-02). The D3 Windows preview job compiles the Wails app and Go packages with CGO, runs SQLCipher tests and covers the Go worker contract, named-pipe listener, job, and supervisor packages (with `-race`). D2 and D3 passed on `main` at `2fc4f1b2` ([run 50366027560](https://github.com/draconianneocoder-cpu/GoPMgr/actions/runs/50366027560)), satisfying the G1-2 entry gate. Since 2026-12-23 a second Windows job runs all Go and frontend tests. Add native G1 tests as those packages land. Cancelled jobs provide no passing evidence |
| DEC-PROVENANCE | Yes, from alpha.3 | Build-provenance attestations on release packages (ADR-013 P7 pilot). Not started |

## Proposed additions not yet taken up

NEW-02, the operation and provenance envelope, and NEW-09, the SQLite
feature boundary, are specified in ratified ADR-011 Amendment 2.
They are not implemented. NEW-04 (power-loss laboratory), NEW-05
(diagnostic bundle), NEW-08 (export fidelity corpus) and NEW-10
(mutation drills as a programme) stay proposed. NEW-01 (hostile-file
corpus) starts with response plan step A3.

## Documents known to be dated

Read these as records of their date, not as current status.

| Document | Dated because |
| --- | --- |
| [PS capability matrix](review/PS-capability-matrix.md) (2026-10-26) | Predates the engine upgrade, Wails v3 and Go-native analytics |
| [ADR-010 S0 baseline](testing/adr-010-s0-baseline.md) (2026-10-25) | Synthetic Linux probe; its 61-second Gantt layout predates RES-A-1 |
| ADR-011, Draft 1 and Amendment 1, before Amendment 2 (2026-11-18) | Those sections stay as written. Ratified Amendment 2 controls. The earlier sections discuss SQLite 3.33. The engine is now 3.55.0. Amendment 2 still excludes STRICT, RETURNING, JSON1, FTS5 and DROP COLUMN |
| [Connected project model](design/professional-scheduling-domain-model.md), open-decision table | Those rows are the questions as they stood before Amendment 2 |
| ADR-010, status lines written before the 2026-10-28 G1 clarification | Later decisions authorize bounded G1 work |
| [beta-release-backlog.md](beta-release-backlog.md) | A running log; a later row can supersede an earlier one |
