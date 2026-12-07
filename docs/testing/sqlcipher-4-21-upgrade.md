<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# SQLCipher 4.21.0 upgrade evidence (2026-12-07)

The owner asked for every dependency to move to its newest stable release.
GoPMgr moved from SQLCipher 4.20.0 to SQLCipher 4.21.0 (released
2026-12-01). The SQLite version is unchanged at 3.54.1. SQLite 3.55.0
(2026-12-07) cannot be taken until SQLCipher ships it; the owner chose to
wait rather than fork SQLCipher (see the analysis in
[DEPENDENCIES.md](../DEPENDENCIES.md#sqlite-3550-and-xcrypto-v0600-analysis-2026-12-07)).
Upstream describes 4.21.0 as a maintenance release and expects it to be the
last SQLCipher 4. SQLCipher 5.0.0 is a release candidate with a new file
format and is out of scope. Source, hashes and rebuild steps are in
[the provenance record](../../third_party/go-sqlcipher/GOPMGR.md).

## What changed

| Area | Change |
|---|---|
| Engine | `sqlite3.c` rebuilt, unmodified, from tag `v4.21.0` (commit `367f8d64…`). macOS and Ubuntu 26.04.1 produced byte-identical files. `sqlite3.h` is byte-identical to 4.20.0's. The amalgamation diff is 187 lines added and 44 removed, all in SQLCipher's own code. |
| Build flags | Added `-DSQLITE_EXTRA_INIT_MUTEXED=sqlcipher_extra_init`, which upstream "strongly recommends". SQLCipher's set-up then runs under `sqlite3_initialize`'s mutex, before SQLite counts as initialised, so a connection opened concurrently (as a `database/sql` pool can) never reaches the codec before the provider is ready. |
| Notices | Unchanged: upstream changed no licence or notice file between the tags. |
| Review record | `tools/engine-advisories/reviewed.json` pins the new `sqlite3.c` and `flags.go` hashes and SQLCipher 4.21.0, reviewed 2026-12-07. |

## Upstream changes and their effect on GoPMgr

| 4.21.0 change | GoPMgr |
|---|---|
| A rolled-back schema change could leave a cache that made later statements fail with `SQLITE_CORRUPT` on an intact file | Applies: the `sigma_projects` rebuild migration runs its DDL in a transaction that rolls back on failure (`internal/db/sqlite.go`) |
| `SQLITE_EXTRA_INIT_MUTEXED` start-up race fix | Adopted (above) |
| Refuses a page-size mismatch between a plaintext header and the cipher context | Not used: GoPMgr sets no plaintext header |
| Refuses `PRAGMA cipher_migrate` on a read-only main database; keeps URI parameters when migrating | Not used: GoPMgr never calls `cipher_migrate` |
| Skips automatic clean-up at process exit while keyed connections are open | No effect on behaviour; avoids clean-up racing open connections |
| Salt generated at first encryption when the VFS preallocates the file | Not used |
| CommonCrypto provider changes | Not linked: GoPMgr uses LibTomCrypt |

## Verification (macOS 27.2.1, Go 1.27.4, 2026-12-07)

| Check | Result |
|---|---|
| `go test -count=1 ./internal/sqlitedriver` (provenance, linked versions, 4.4.2 fixtures, WAL-reset fault test) | Pass |
| `go test -race -count=1 ./internal/sqlitedriver` | Pass |
| `scripts/validate-encrypted-db.sh` | Pass |
| Repair, self-heal, swap, encryption and migration tests in `internal/db` and `internal/desktop` | Pass |
| `go test ./tools/engine-advisories ./tools/sbom` | Pass |
| `make engine-advisories` (live NVD) | Pass: SQLCipher 4.21.0 has no CVE; SQLite 3.54.1's only applicable CVE keeps its `not_affected` disposition |
| Ubuntu 26.04.1, Go 1.27.4: `go test ./internal/sqlitedriver`, and with `-race` together with `./tools/engine-advisories` | Pass |

The page-corruption sweep was not repeated. SQLite and therefore the page
layout are unchanged, and the repair tests, which locate the severe-case
page from SQLite metadata, pass.

Two advisory-tool tests had NVD modification dates written against the
previous review day (2026-11-13) and failed when the record's date moved.
They now derive those dates from the record, as their helper already
intended, without changing what they assert.

## Not verified here

A Windows build and test run, the full test suite on Linux, and the release
gates on macOS 26 and Ubuntu 26.04 remain for release qualification.
