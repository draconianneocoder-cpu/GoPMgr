<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# SQLCipher 4.22.0 upgrade evidence (2026-12-23)

GoPMgr moved from SQLCipher 4.21.0 (SQLite 3.54.1) to SQLCipher 4.22.0
(released 2026-12-15, SQLite 3.55.0), at the owner's request. The reason is
security: the [advisory review of the same day](../engineering/engine-advisories.md#evidence-2026-12-23-utc-after-nvd-changed-a-version-range)
found five published flaws in SQLite code that GoPMgr compiles, and 4.22.0
fixes them. The encrypted file format is unchanged, and existing files need no
migration. SQLCipher 5 is still a release candidate with another file format and
is out of scope.

## What changed

| Area | Change |
|---|---|
| Engine | `sqlite3.c` and `sqlite3.h` rebuilt, unmodified, from tag `v4.22.0` (commit `9c847bda…`; the tag has a valid signature). macOS and Ubuntu 26.04 produced identical files. The same steps on the 4.21.0 tag gave the files GoPMgr shipped until now |
| Size of the change | 7,784 lines added and 2,251 removed in `sqlite3.c`, almost all from SQLite |
| Build flags, Go bindings, LibTomCrypt | Unchanged |
| Notices | Only the version numbers: upstream's license files are the same in both tags |

Source, hashes and rebuild steps are in
[the provenance record](../../third_party/go-sqlcipher/GOPMGR.md).

## Upstream changes and their effect on GoPMgr

| Change | GoPMgr |
|---|---|
| `VACUUM` runs only rows returned by a `SELECT` (CVE-2026-156329) | Fixes a crash. The published case, run in a C program built from `sqlite3.c` alone, crashed 4.21.0 and returned normally with 4.22.0 |
| R-Tree, FTS3/FTS4 and nested `RIGHT JOIN` fixes (CVE-2026-156328, -156331, -156333, -156334) | Taken. GoPMgr compiles this code but does not use it. The published cases were not run |
| `sqlcipher_export()` is registered when a connection opens, which removes a start-up race | Applies: encrypting an existing project uses it |
| `integrity_check` reports surplus entries in a partial index | Applies: `idx_scenarios_one_active` is one, and repair and backup run this check. A sound file must still pass; see below |
| DDL is refused while another statement is part-way through writing the same table | Applies to schema migrations, which the full suite runs |
| Better error handling in rekey; `cipher_migrate` fix | Not used |
| JSON, FTS5, R-Tree precision, `printf`, `RENAME COLUMN`, `SQLITE_LIMIT_CTES`, `sqlite3_serialize`, the memory-map limit and the command-line shell | Not used: see the [2026-12-07 analysis](../DEPENDENCIES.md#sqlite-3550-and-xcrypto-v0600-analysis-2026-12-07) |

## Files move between the two engines

A small program, built once with each engine, used GoPMgr's own database package
to write a project: about 1,700 rows in 32 tables, with 300 changes to which
scenario is active, so that the partial index is used. The other engine then
opened the file, checked it, doubled its data, ran `VACUUM` and made a snapshot.
Both engines had to read the same content at each step.

| File | 4.21.0 first, then 4.22.0 | 4.22.0 first, then 4.21.0 |
|---|---|---|
| Unencrypted | Pass | Pass |
| Encrypted | Pass | Pass |

Each run also covered both integrity checks, the foreign-key check, the
restore check on the schema, and recovery of a 4 MB write-ahead log that the
first engine had left behind.

**Damaged files behave the same.** One byte was changed in each page of an
encrypted file (1,664 pages) and an unencrypted one (1,637 pages). For every
page, both engines agreed on whether the file opens, passes the integrity check
and can still be copied.

**Settings and schema are the same.** A new encrypted project had the same
schema and the same 21 connection settings with both engines, among them the
cipher settings, `trusted_schema`, foreign keys and `checkpoint_fullfsync`. The
only build option that differs is the upper limit for memory-mapped reads, which
GoPMgr leaves switched off.

**No list or total depends on an order the engine chooses.** A newer query
planner may return rows in another order when a query names none. The list
queries in `internal/` that name none were read by hand. Their order can decide
which account's audit entry is written first, and nothing a user sees.
Single-row reads select by a key, or rows the code or an index keeps single: the
project itself, its default Agile board and the current administrator key.

**A project the old engine called sound can now be reported damaged.** SQLite
3.55.0 also reports a partial index that holds entries it should not, as after a
lost disk write. Project files have one such index, `idx_scenarios_one_active`.
(`system.db` has another, but GoPMgr runs no integrity check on that file.) On a
project given this fault by hand, the old engine reported no damage and made a
backup. The new engine reports the damage and refuses a backup. Check and repair
could not cure the file at first, because `VACUUM INTO` copies an index as it is.
The repair now rebuilds the copy's indexes (PROJ-06 in
[STATUS](../STATUS.md)). With that, the same file was repaired, all 1,726 rows in
its 32 tables were unchanged, and a backup succeeded.
`TestRepairRemovesAnEntryAPartialIndexShouldNotHave` keeps this; it fails on the
old engine. No project with this fault is known.

**Three paths would have locked such a project.** Check and repair needs an open
project, so it cannot help with these. The old engine accepted the file in each
case, and the new one refused it:

- **Restoring a backup.** The old engine made a backup of the faulty project
  without complaint, and the new one refused to restore it.
- **Encrypting an unencrypted project.** Such a project does not open until it is
  encrypted.
- **An administrator viewing a copy** of another account's project.

All three now rebuild the partial indexes in one transaction, and keep that only
if the whole file then passes the check. No other index is rebuilt, because a
disagreement there can be the sign of a lost record: those files are refused, as
before. If the lost write was the one that recorded which scenario is active, the
restored project can show the older choice; no record is missing.

A restore records the rebuild in the project's audit log. The other two do not.
Encrypting changes the unencrypted file before it is replaced, so the copy kept
as `.pre-encryption.bak` has the rebuilt index.
`TestRestoreAcceptsABackupWithAnExtraPartialIndexEntry` uses a real backup made
with SQLCipher 4.21.0, and
`TestAnExtraPartialIndexEntryDoesNotLockAProject` covers the other two.

These were one-time checks on macOS arm64. The files written by SQLCipher 4.4.2
in `internal/sqlitedriver/testdata` are still opened by a permanent test.

## Verification

At commit `e1b12fb9`; later commits change documentation only.

| Check | macOS 27 (arm64) | Ubuntu 26.04 (amd64) |
| --- | --- | --- |
| `make verify` | passed | passed |
| `make check-release`: race detector, production build, encrypted database, live advisory scan, PDF/A and PAdES checks | passed | passed |
| golangci-lint, `memory-scan`, `secret-scan`, `license-check` | passed | not run |
| `make coverage-ledger-drift` | passed | not run |

On Windows, the hosted preview job (Windows Server) builds the app with this
engine and passes `go test ./internal/sqlitedriver`, which includes the source
hashes, encryption and the files written by SQLCipher 4.4.2. The WAL-reset test
is skipped there, because it needs Unix file locks.

The full suite includes the migration tests and the restore tests that the
[2026-12-07 analysis](../DEPENDENCIES.md#sqlite-3550-and-xcrypto-v0600-analysis-2026-12-07)
asked to repeat on this engine.

**Not verified:**

- The published cases for CVE-2026-156328, -156331, -156333 and -156334 were not
  run. The fixes are taken from SQLite's release notes and source.
- On Windows, the full suite and the release checks have not run, and nor has
  the app on a desktop edition. (Later on 2026-12-23 the full Go suite ran on
  Windows Server; see
  [G1-9](../design/adr-010-g1-implementation-plan.md#g1-9-workers-disabled).)
- The Windows installer script was not compiled
  (`GOPMGR_SKIP_NSIS_COMPILE=1`).
- A real power loss is not tested (SEC-07).
