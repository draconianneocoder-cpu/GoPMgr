<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# ADR-001: Per-user database encryption at rest

**Status:** Implemented
**Decision date:** 2026-06-12

## Context

GoPMgr stores account bootstrap data in `system.db` and project data in
per-user `.gopmgr` databases. Local file permissions and whole-device
encryption reduce exposure, but do not protect a copied project database when
its storage location is exposed.

The design must preserve SQLite transactions, WAL behavior, backups, repair,
and password recovery without keeping a plaintext working copy on disk.

## Decision

Use `github.com/mutecomm/go-sqlcipher/v4` as the SQLite driver for encrypted
project databases. Each user has one randomly generated 32-byte data-encryption
key (DEK). The DEK is wrapped by the login password and by each valid recovery
code. New project databases are encrypted by default; eligible plaintext
projects are migrated where they are opened, from the project list or the
Portfolio (until 2027-01-01 from Project Settings, which an unencrypted project
could not reach).

The project builds a runtime subset of go-sqlcipher v4.4.2 with a Go-side
transaction cleanup correction and, since 2026-11-10, the SQLCipher 4.20.0
engine (SQLite 3.54.1) in place of 4.4.2, refreshed to SQLCipher 4.21.0 on
the same SQLite on 2026-12-07 and to 4.22.0 (SQLite 3.55.0) on 2026-12-23. This is a maintenance constraint,
not a new encryption design: key handling, codec provider, the SQLCipher 4
page format, journal mode, and existing public driver signatures remain
unchanged (upgrade evidence for [4.20](../testing/sqlcipher-4.20-upgrade.md),
[4.21](../testing/sqlcipher-4-21-upgrade.md) and
[4.22](../testing/sqlcipher-4-22-upgrade.md)).
The additive `IsValid` method enables safe pool eviction. The local replacement
may be removed only after a containing
upstream driver release passes the causal WAL-reset and old/new encrypted-file
interchange tests and the COMMIT/ROLLBACK cleanup regressions.

`system.db` stays plaintext by design. It contains account names, password
hashes, recovery-code metadata, and wrapped DEKs, but not project records.
Keeping it available before login avoids an unresolvable bootstrap problem.

## Key hierarchy

```text
login password ──Argon2id──► password KEK ──┐
recovery code ──Argon2id──► recovery KEK ──┼──► one user DEK
                                            │        │
                                            └────────┴──► SQLCipher project databases
```

Changing a password re-wraps the same DEK. Resetting with a valid recovery
code also re-wraps that DEK, so encrypted projects remain available. If the
password and every valid recovery code are lost, recovery is intentionally
impossible for the user.

[ADR-004](ADR-004-administrator-access-to-user-data.md) adds a third copy:
each enrolled account's DEK sealed to an escrow key that administrators hold.
So the password and recovery codes are no longer the only ways to the DEK;
an administrator's password also reaches every enrolled account's DEK. Phase
1 (2026-10-02) creates and seals the copies; nothing opens them until phase
2's recorded access.

## Migration

The plaintext-to-encrypted migration verifies the source, exports into a
temporary encrypted sibling with `sqlcipher_export`, validates the destination,
and creates a private independent plaintext backup from a temporary sibling.
It completes every fallible preparation step before one replace-existing
operation publishes the encrypted sibling at the canonical project path. A
synchronous preparation or publication failure leaves the canonical plaintext
project readable and removes only artifacts created by that attempt. The
schema-migrated plaintext backup remains until the user removes it. The
implementation is structured to avoid a missing canonical path on ordinary
process interruption; power-loss durability remains platform-specific and is
not yet empirically verified.

## Consequences

- Every database opener, including repair, backup verification, and headless
  maintenance, needs authenticated access to the DEK.
- PAdES and PDF/A validation are independent of the database driver.
- SQLCipher source and release builds require CGO, which this project already
  uses.
- Whole-device encryption remains recommended for host-level threats:
  FileVault, BitLocker, or LUKS complement project-file encryption.

## Rejected alternatives

- A whole-file AES-GCM envelope would require an on-disk plaintext working copy
  while SQLite uses WAL files.
- Field encryption would complicate querying, integrity, repair, and backup
  without protecting the database metadata consistently.
- Relying only on whole-device encryption does not protect copied project
  files.

## Verification

`internal/crypto`, `internal/users`, and `internal/db` cover DEK wrapping,
wrong-key rejection, encrypted opens, migration, and recovery-code behavior.
`internal/sqlitedriver` additionally proves the WAL-reset scenario (with a
control that removes SQLite's check), source provenance, and that files written
by the previous 4.4.2 engine open, verify and accept writes.
`make check-encrypted-db` and `make check-release` are the release gates for
the encrypted database contract.
