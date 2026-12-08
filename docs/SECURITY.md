<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Security

GoPMgr is a local-first desktop application. Its primary security
boundary is the local machine and OS account. The app must protect
project data against casual local disclosure, accidental release drift,
and tampering of exported signed documents while remaining recoverable
for a legitimate local user.

## Local Accounts

- Account incarnations use an additive identity registry in plaintext
  `system.db`. Current creators allocate an immutable random token in the same
  transaction as the account; reopening validates the identity schema and
  bindings rather than regenerating missing metadata. Deletion retains only an
  opaque token in the detached registry row, without username or generation.
  This is not secure erasure: existing account history and physical database
  pages retain their existing privacy limits. Tokens can still be correlated.
  Identity-capable creation is required after upgrade; old-style inserts and
  replacement writes are refused. Do not delete the registry to downgrade.
  See the [identity contract](design/wbs-authenticated-account-identity.md).
  The registry and protected-state generation do not yet authenticate WBS
  callers or revoke existing App sessions. Older-binary read-only support,
  system-database restore/replacement and WBS activation remain unverified gates.
- `system.db` carries a reader level in `PRAGMA user_version`. A build refuses
  to open, and stops writing to, a file marked for a newer level; it checks at
  the start of every account write and raises the mark before any change an
  older build would misread. Additive changes do not raise it. This guards
  against accidents only: the file is plaintext, so anyone who can edit it can
  edit the mark. `v1.1.0-alpha.2` and earlier have no such check, so moving
  back to them after a later build has opened the data is not supported and
  has not been tested; those builds do not know about disabled accounts,
  administrator access or the super administrator. A second, older copy of
  GoPMgr that is already running keeps reading. Its account, password,
  recovery-code and preference writes stop; a start-up that is part-way through
  its own schema steps when the mark arrives does not.
- Desktop sign-in, headless maintenance sign-in, and administrator-issued
  recovery codes check the password and unlock the key from one snapshot, then
  require the same account identity, hash, and key wrap in the transaction
  that makes their writes. An account purged and created again under the
  same name meanwhile is refused like an unknown user, and nothing is written
  to it. Escrow enrollment at sign-in runs in that transaction.
- The desktop session changes only at sign-in, sign-out, and shutdown, and
  each change advances a session counter. A sign-in, first-account sign-in,
  or administrator access that finishes after a sign-out or another sign-in
  is not published; a refused sign-in has still recorded the sign-in, and a
  refused administrator access is still recorded and shown to the user. An
  operation takes the session's key only together with the session it
  started in, so one account's name, folder, or project is never paired
  with another account's key or open project. Work that already holds the key can still
  finish after sign-out, for the same account.

- User credentials are stored in `system.db` as Argon2id PHC strings.
  Passwords must be at least 8 bytes (`users.ValidatePassword`, applied at
  account creation, password change, and recovery reset). Changing a
  password (`Store.ChangePassword`) verifies the current one and re-wraps
  the same DEK in one compare-and-swap write, so encrypted projects and
  recovery codes are unaffected and a concurrent change is not overwritten.
- Login errors should remain generic so unknown users and wrong
  passwords are not distinguishable.
- Per-user directories under the GoPMgr application data root are created with
  restrictive POSIX permissions where supported. A new account's folder is
  created with an exclusive `os.Mkdir`: if anything already exists at that
  path, such as a folder left by an account deleted before permanent
  deletion existed or by a deletion that could not finish (in any letter
  case on a case-insensitive filesystem), creation is refused instead of handing the
  old projects, certificates, and exports to the new account. `logs` is
  reserved for GoPMgr's own log folder. New accounts also cannot use the
  names Windows keeps for devices (`CON`, `PRN`, `AUX`, `NUL`, `COM0`–`COM9`,
  `LPT0`–`LPT9`, in any letter case) on any platform, so a data folder stays
  valid if it moves to Windows; an existing account with such a name keeps
  working and can still be disabled or deleted.
- `system.db` file permissions are tightened to owner-only access where
  supported.
- The first account on a machine is always an administrator. After that,
  only a signed-in administrator can create accounts. `Store.CreateAccountAs`
  checks this in the same write transaction as the insert, reading the
  caller's role from `system.db`. Accounts from releases before this rule
  may have no administrator; one of them claims the role with
  `BecomeAdmin`, and until then nobody can add accounts.
- Administrators take an account out of use by disabling it (sign-in
  refused after the password matches; projects, key wraps, and recovery
  codes kept) or by permanently deleting it (`Store.PurgeAccount`: the
  account row, its recovery codes, and its folder, after the username is
  typed). Both read the acting administrator's role inside the transaction,
  so a session demoted or disabled by another GoPMgr process cannot still
  act. Purge is refused when another account's name differs only in letter
  case (such pairs predate the case-insensitive duplicate check of
  2026-06-20 and may share one folder). Last-administrator guards count
  only administrators who can sign in. Each account creation (with its
  role), promotion, demotion, disable, enable, and deletion is written to
  `account_events` in `system.db` in the same transaction as the change,
  naming the acting administrator, whose role is read inside that
  transaction; claiming the role on an install with no administrator
  (`Store.ClaimAdmin`) records the user as their own actor. Actions are
  checked in Go before insert, since history rows cannot be corrected. Limits: the history is
  plaintext and anyone who can write `system.db` can change it (triggers
  only stop the app); a recovery-code reset still works on a disabled
  account but does not sign it in; a disabled user or demoted administrator
  already signed in through another GoPMgr process keeps working until they
  sign out. (The unauthenticated `ListUsers` method, which listed every
  account and its disabled flag, was removed on 2026-09-29; account lists
  come only from `AdminListUsers`, which checks the role.)
- Administrators may read another user's data, and each access must be
  recorded with who read which account, when, and why (owner decision,
  2026-09-24, replacing the same day's rule that they must not). The
  design is [ADR-004](design/ADR-004-administrator-access-to-user-data.md):
  read-only, projects only, the user told at their next sign-in. **Built
  2026-10-02:** each account's encryption key is
  sealed to an escrow key at creation or sign-in, and administrators hold
  the escrow key, granted only when an administrator creates, promotes, or
  enables them, never at sign-in. Pins and attestations detect a swapped
  escrow key, grant, or personal key, and the Admin panel's account history
  shows each mismatch. Only the super administrator
  ([ADR-005](design/ADR-005-super-administrator-and-succession.md)) holds
  the escrow key, changes administrators, and opens users' data; other
  administrators manage standard accounts. The super administrator names a
  standby successor, who also holds the key but acts as a subordinate; once
  the super administrator has not signed in for the takeover period (30
  days unless they set another), the standby, or any administrator when no
  standby is named or the standby has also been away that long, can take
  over, and it is recorded with a chosen reason that protects the former
  super administrator from being disabled, deleted, or demoted for 7 to 180
  days. The role and the
  standby are plaintext rows, so they never unlock the key by themselves:
  every key operation also needs the caller's own grant. The exception is
  the standby, who holds a grant, so a row forged to name them opens data
  (still recorded, and the user still told). The Admin panel's **Open
  data** requires a reason,
  records it with the access before the target's key is released, keeps
  that key out of the session key, and shows projects only through a
  read-only copy (summary, schedule, costs, document titles), with nothing
  changeable or exportable. The user sees each access (who, when, and why)
  on the first screen after every sign-in until they acknowledge it, which
  is recorded, and App Settings lists every access to their data. Limits:
  the record is plaintext in `system.db`, so an administrator who can write
  it can delete an access row or mark it read, and the user is not told; an
  administrator who decrypts outside the app with their own password leaves
  no record; headless sign-in shows no notice; the administrator key is
  replaced whenever someone stops holding it (ADR-005 part 3a), but a copy
  of `system.db` taken before that still opens every DEK sealed in it; the
  super administrator keeps a printed recovery code that restores the key
  when nobody can open it (ADR-005 part 3b), and the code with a copy of
  `system.db` opens every user's data sealed to that key, so it must be
  kept like the key; printing it hands it to the operating system's print
  service, which holds the job until it prints; without the code, the
  super administrator can make a new key (ADR-005 part 3c), and each
  user's data moves to it at their next sign-in, where they are told who
  made it, when, and why; until then nobody can open that user's data.
  Someone who can write `system.db` can plant a key and remove the pins
  without writing a notice: users are then not told, and only the account
  history records the re-enrollment, as before part 3c; the
  takeover period and the
  protection use this computer's clock, so an administrator who sets it
  forward can take over early and end the protection early, and a hostile
  administrator can pick the shortest protection (7 days).
- Every IPC method that opens, mutates, or archives a project by a
  frontend-supplied path (`OpenProject`, `DeleteProject`, `CloneProject`,
  `EncryptProjectAtRest`, `SecureArchive`, etc.) is confined to the
  signed-in user's own `projects/` directory via `projectPathFor` in
  `app_projects.go`, rejecting anything outside it before touching disk. The
  target must also be an existing regular file in a real project folder: a
  symlinked project file or folder is refused, because the containment check
  is made on the path, and a missing file is refused rather than letting
  SQLite create an empty database in its place.
- Chart, schedule-baseline, document, stakeholder, and resource-calendar IPC
  methods resolve
  frontend-supplied record IDs against the currently open project. Combined
  reports apply the same rule to selected documents and linked charts. A
  record attached to another project row in the same database file is returned
  as not found rather than read, changed, exported, or deleted.

## Encryption At Rest

Project databases are SQLCipher-capable. The intended key hierarchy is:

1. Generate one per-user 32-byte data-encryption key.
2. Use that DEK as the SQLCipher raw key for the user's encrypted
   `.gopmgr` databases.
3. Store the DEK only in wrapped form.
4. Wrap the DEK with the login password and with each valid recovery
   code.

`system.db` deliberately remains openable before login. It should contain
only bootstrap metadata such as password hashes, recovery-code metadata,
and wrapped DEKs, not project content.

A password reset never replaces the DEK: a recovery code re-wraps the same
DEK under the new password. A legacy code (issued before ADR-001, with no
DEK wrap) cannot unlock the DEK, so `ResetWithRecoveryCode` refuses it with
`ErrLegacyRecoveryCode` and writes nothing: the code stays unused and the
old password keeps working. That specific error is returned only after the
code verifies, so it reveals nothing to someone without a code; a wrong code
or unknown user still gets the same generic error. The one exception is an
account with no DEK yet (not signed in since ADR-001), where the password is
reset and the DEK is created at the next sign-in.

Before enabling encryption for a user with legacy recovery codes, new codes
must be created, because those codes could not reset the password once the
account has encrypted data. `EncryptProjectAtRest`
refuses while any unused code is legacy; Project Settings offers the same
two-step renewal as App Settings (below), and `App.IssueRecoveryCodes`, which
replaces codes at once, is used only at account creation.

New projects are always encrypted, so every path that produces an
encrypted project (`CreateProject`, `CreateProjectFromLaunchpad`,
`EncryptProjectAtRest`) calls `encryptionReadiness` first, before touching
any file: an unused legacy code is refused outright, and having no unused
codes is refused unless the same signed-in user accepted, this session,
that such projects cannot be recovered if they forget their password
(`AcceptEncryptionWithoutRecoveryCodes`, cleared on sign-in, sign-out, and
shutdown). The Launchpad and Project Settings show a guided "save a way
back in" step first (`RecoveryCodeStatus.encryption_ready`), so this is a
prompt, not a dead end. After sign-in, Portfolio shows the same renewal
panel while the account has one or no unused codes or any legacy code
(`RecoveryReminder.svelte`), since a legacy code cannot reset the password;
"Not now" lasts until the next sign-in, and a failed status read shows
nothing rather than blocking the screen.

Recovery codes are a lasting way into an account, so App Settings issues new
ones only after the current password is verified, and wraps the DEK
unwrapped from that password into every code. The new set is prepared in
memory (`Store.PrepareRecoveryCodes`) and replaces the old codes only when
the user confirms they saved it (`Store.ConfirmRecoveryCodes`), in one
transaction that refuses if the codes changed meanwhile; signing out or
leaving the page discards it, so renewing codes never takes away working
codes before the new ones are saved. `App.IssueRecoveryCodes` refuses a session without its DEK instead of
issuing codes that could not recover it. App Settings counts a legacy code
(no DEK wrap) as unsafe, not as a working code.

Copied recovery codes are cleared from the clipboard 60 seconds after the
latest Copy, or at a normal quit before then, only if the clipboard still
holds exactly those codes. Clipboard history and sync may keep their own
copy, a crash within 60 seconds leaves the codes, and codes copied by hand
are not covered.

Plaintext-to-encrypted migration must:

- Reject already encrypted sources.
- Verify the plaintext source before export.
- Export with `sqlcipher_export` into a temporary encrypted sibling.
- Verify encrypted integrity before publish.
- Keep the plaintext source as `<project>.pre-encryption.bak` until the user
  deletes it or the project. Project Settings offers that only while the encrypted project
  is open, and first checks that it opens read-only with the user's key and
  passes its integrity checks. GoPMgr never deletes the copy by itself, and
  deleting it is not secure erasure: it may remain recoverable from the disk
  or from other backups.
- Tighten file permissions on the published encrypted database.

## Secrets

Never log or commit:

- Passwords.
- Recovery codes.
- Raw DEKs or wrapped key ciphertexts from real users.
- SQLCipher keys or raw key DSNs.
- Private signing keys.
- Local certificates unless they are test fixtures.
- Generated user project databases or exports containing real data.

Use deterministic test keys and temporary directories in tests.

## Document Security

PAdES signing must be the final PDF mutation because it signs byte
ranges. PDF/A metadata, XMP, output intents, and rendering changes must
happen before `pdfmeta.InjectPAdESSignature`.

The deterministic local PAdES sample is self-signed. Validator output can
prove structural correctness and tamper evidence, but trusted-chain
validity requires a trusted signing source in the release environment.

## Audit Integrity

Each project database keeps a tamper-evident `audit_events` hash chain.
Every event stores `event_hash = sha256(previous_event_hash ||
canonicalJSON(payload))`, chaining it to the prior event. Project, chart,
document, schedule-baseline, scenario, scenario-chart-copy, approval,
signature, and signed combined-report lifecycle actions append to the
chain. Canonical JSON (marshal, unmarshal, re-marshal) makes each digest
independent of key order.

`VerifyAuditChain` recomputes every hash and checks sequence continuity and
the previous-hash links. When a project has **Compliance Mode** enabled,
`OpenProject` runs this verification first (`verifyProjectAuditForOpen`) and
refuses to open a project whose chain has been altered. Compliance Mode is
opt-in per project; with it off, tampering is not detected on open. The
`Export audit verification report` and `Export audit repair evidence`
actions write JSON evidence to the user's private exports folder without
mutating the project database.

A project's chain is deleted with the project, so deleting a project is
recorded outside it, in the signed-in user's deletion log
(`<data dir>/deletions.gopmgr`). The log is SQLCipher-encrypted under a
subkey of the session key, like the reusable catalog, and triggers refuse any
update or delete of its rows. `DeleteProject` commits a `requested` entry
(synchronous=FULL) before removing anything, then records `deleted` or
`failed`. Each entry keeps the project's ID, name, location, who deleted it,
and the audit chain's validity, verified-event count, and terminal hash at
that moment (for a chain that fails verification, the count and hash stop
at the first bad event), so a deleted project's name stays in the log. A file the user's key
cannot open is not deleted; a tampered chain does not block deletion and is
recorded as invalid. Deleting removes the project file, its SQLite sidecars
and its unencrypted pre-encryption copy. Backups and anything else in the
project's folder are kept, and the folder is removed only if that leaves it
empty.

Audit integrity detects tampering; it does not by itself prevent it — a
holder of the DEK can rewrite the database. It complements, and does not
replace, encryption at rest and OS-level disk encryption.

## Release Safety

Run the relevant gates before release claims:

```sh
make license-check
make release-scope
make memory-scan
make check-pdfa
make check-pades
make check-pades-external
make check-release
```

`make release-scope` protects important public claims such as PDF/A,
PAdES, and encryption status from drifting away from supported behavior.

Each release package ships with CycloneDX and SPDX SBOMs, written by the
release workflow and checked by `make sbom-check`; see [SBOM.md](SBOM.md).
They are unsigned until the SBOM signing key is published.

### Known upstream advisories

- [GO-2026-5932](https://pkg.go.dev/vuln/GO-2026-5932)
  (`golang.org/x/crypto`): affects a code path GoPMgr does not call
  (`govulncheck` reports 0 reachable symbols). No fixed release exists,
  and none is expected: the advisory records that `x/crypto/openpgp` is
  unmaintained and unsafe by design, so its OSV entry carries no fixed
  version at all rather than a fix that has yet to ship (`govulncheck`
  reports `Fixed in: N/A`). It leaves this list only if GoPMgr's
  dependency tree stops reaching the package. The dependency tracks
  current upstream regardless. No version is named here on purpose: the
  next sentence licenses exactly the bumps that would falsify one, so
  `go.mod` is the only accurate source for the version in force. Routine
  version bumps that don't fix this advisory may be skipped without
  updating this note.

  A 2026-08-28 documentation-drift pass found `govulncheck` additionally
  reporting three advisories not previously tracked here — all likewise
  0 reachable, but each already had a fix available:
  [GO-2026-6303](https://pkg.go.dev/vuln/GO-2026-6303) (`x/crypto/ssh`,
  fixed in v0.55.0) and [GO-2026-6180](https://pkg.go.dev/vuln/GO-2026-6180)/
  [GO-2026-6179](https://pkg.go.dev/vuln/GO-2026-6179) (`x/mod/sumdb`, fixed
  in v0.40.0). Rather than document them as accepted risk, `x/crypto` was
  bumped to v0.55.0 and `x/mod` to v0.40.0 in the same pass, closing all
  three; `go build ./...`, `go vet ./...`, `go test ./...`, and
  `go test -race` on `internal/crypto`/`internal/db`/`internal/auth` all
  passed clean afterward. This is the mechanism by which advisories should
  keep leaving this list going forward: fix when a fix exists and nothing
  else breaks, document as accepted risk only when it doesn't.

## Reporting

Report a security vulnerability in private. Use GitHub's form at
<https://github.com/draconianneocoder-cpu/GoPMgr/security/advisories/new>.

Include a summary, the details, a proof of concept, and the impact. Do not
put vulnerability details or secrets in a public issue. GitHub shows this
policy above the form.
