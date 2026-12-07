<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Review of the changes since v1.1.0-alpha.2

This is the change review that the [next-alpha release plan](../next-alpha-release-plan.md)
requires before `v1.1.0-alpha.3` is tagged: "an adversarial review of the complete
candidate diff and release claims". **It is a pre-candidate review, and it is partial.**
No candidate commit exists yet. When one is chosen, the commits after the reviewed
commit need their own review, and so do the areas listed under "Not reviewed".

| | |
| --- | --- |
| From | `v1.1.0-alpha.2`, `ad5c134a` (2026-09-07) |
| Reviewed commit | `main` at `d9209395` (2026-12-07, the merge of PR 315) |
| Size | 730 commits without merges (1,038 with them); 1,643 files changed |
| Product and tooling code | 608 files, about 52,500 lines added and 18,300 removed, not counting documentation, tests, `third_party/`, `spikes/`, `website/`, generated bindings, `code-map/` and lock files |
| Method | Risk-first by the plan's four defect classes, not commit by commit. Evidence states as in the release plan: Verified, Failed, Blocked, Not run, Decision needed |

The plan forbids an unfixed critical data-loss, project-data isolation,
update-integrity or export-integrity defect in the advertised scope. This review
found none in the parts it read. That is not a claim about the parts it did not read.

## Coverage

Earlier reviews cover part of this range, so this one cites them instead of
repeating them:

| Earlier review | Commit | Commits since, to `d9209395` |
| --- | --- | --- |
| [Independent evaluation](independent-evaluation-2026-11-10.md) | `1ca5ffae` (2026-11-10) | 338 |
| [SEC-04 triage](sec-04-triage.md) | `d764e50` (2026-11-12) | 311 |
| [Pre-plugin readiness audit](pre-plugin-readiness-audit-2026-12-04.md) | `0f958f9` (2026-12-04) | 57 |

| Area | Depth |
| --- | --- |
| Schema and encryption migrations (`internal/db`, `internal/users`) | Read: every `CREATE TABLE`, `ALTER TABLE` and table rebuild added since alpha.2, and the migration order in `users.Store.migrate` and `db.Database.Migrate` |
| Project restore (`internal/db/backup_restore.go`, `publish_restore_*.go`) | Read |
| Removing the plaintext copy (`internal/db/plaintext_backup.go`) | Read |
| WBS storage (`internal/db/wbs_store.go`) | Reachability only: only tests call `OpenWBSStore`, so a release creates none of its tables |
| Unsaved-change guard (`frontend/src/lib/session.svelte.ts`, `autosave.svelte.ts`, sign-out and project close) | Read; searched for view changes that bypass the guard |
| Update channel (`internal/update`, `scripts/release-update-ldflags.sh`, `release.yml`) | Read |
| Signed export order (`internal/export/pdf.go`, `internal/desktop/app_documents.go`, `internal/reporting/reporting.go`, `internal/documents/pdfa.go`) | Read the three signing paths |
| Session and administrator boundaries | Not re-read. Covered by `app_session_boundary_test.go` and `app_admin_boundary_test.go`, which classify every bound App method ([STATUS](../STATUS.md), security findings) |

## Gate checklist

| Gate item from the release plan | State | Evidence |
| --- | --- | --- |
| Recorded recovery action for each schema or encryption migration since alpha.2 | **Decision needed** | No recovery action is recorded. The release notes only say not to go back to alpha.2. The migrations are listed below |
| No tracked private material, credentials, user databases, exports or certificates | Verified | `git ls-files` at `d9209395` finds only test fixtures: three `testonly-*.p12` certificates, two synthetic SQLCipher databases in `internal/sqlitedriver/testdata`, and `scripts/release-tool-versions.env`, which holds tool versions |
| Candidate ships with the update channel unconfigured | Partial | `release.yml` reads `vars.GOPMGR_UPDATE_PUBLIC_KEY` and uses no environment. On 2026-12-07 the repository had no Actions variables, so the key is empty and `scripts/release-update-ldflags.sh` leaves `ManifestURL` and `UpdateChannelPublicKey` unset. No release binary has been built and inspected |
| PAdES remains the final PDF change, after PDF/A | Verified (source) | All three signing paths sign the bytes after PDF/A tagging and change nothing afterwards: `export.renderPDFWithSignerLoader`, `App.exportDocumentPDFSignedWithRuntime`, and the combined report's `Finalize` step, which runs before `reporting.Service.Export` writes the file |
| Release-note behaviour changes match the code | Not run | The six statements in the release plan were not checked against the code |
| Adversarial review of the complete candidate diff | Partial | This document, at `d9209395` |

### Migrations an alpha.2 installation goes through

All are additive except one table rebuild, and each runs when the file is first
opened by the new build.

| File | Change | Notes |
| --- | --- | --- |
| `system.db` | Reader level in `PRAGMA user_version` | Checked first, before any statement can change the file (`schema_gate.go`). alpha.2 ignores it |
| `system.db` | New columns `users.disabled`, `users.must_set_password`, `super_succession.standby_named_at` | `ALTER TABLE … ADD COLUMN` with defaults |
| `system.db` | New tables: `account_events`, `access_notices`, the `escrow_*` tables, `personal_keys`, `sealed_deks`, `super_admin`, `super_succession`, `takeover_protection`, `account_identity_meta` and `account_identity_registry` | Created if missing |
| `deletions.gopmgr` in each user's data folder | New encrypted file holding `deletion_events`, the record of deleted projects | Created on first use; alpha.2 never reads it |
| `system.db` | `account_events` rebuilt without its original `CHECK` | Only in files from development builds between 2026-09-24 and its removal; alpha.2 had no such table. Runs inside `BEGIN IMMEDIATE` and keeps every row and id |
| Project file | `charts.version INTEGER NOT NULL DEFAULT 1` | Added on a writable open; a read-only open adds nothing |
| Project file | Engine SQLCipher 4.20.0, then 4.21.0 | Old-engine fixtures are tested ([4.21 evidence](../testing/sqlcipher-4-21-upgrade.md)). The Windows engine build is unverified |

Not tested: whether alpha.2 still opens a project file after alpha.3 has added
`charts.version`. The release notes cover going back only for account data.

## Findings

No confirmed security defect was found, so none is held privately.

| ID | Severity | Finding | Proposed action |
| --- | --- | --- | --- |
| R-1 | Gate gap | No recovery action is recorded for the migrations above, as the release plan requires. Once alpha.3 has opened the data, the only route back is a copy taken beforehand, and nothing tells users to take one | Owner decision on the action. One option: the release notes tell users to copy the whole data folder (`system.db` and the projects) before first launch, and to restore that copy and reinstall alpha.2 to go back |
| R-2 | Low | A signed document or report is still signed and written when PDF/A tagging fails. `documents.tagPDFA` logs the failure and passes the untagged bytes on, so the user gets a signed PDF that is not PDF/A with no notice in the app. New in this range (`7cc1ce8e`, PDF/A-2u by default). The file does not claim PDF/A it lacks | Decide whether a signed or archival export should fail instead, or tell the user. Release notes should not say every export is PDF/A |
| R-3 | Low | Restore publishes with a no-replace rename (`renameat2` `RENAME_NOREPLACE` on Linux, `renamex_np` `RENAME_EXCL` on macOS, `MoveFileEx` without replace on Windows). A Linux file system without `RENAME_NOREPLACE` refuses it, so restore fails with an error and changes nothing. No directory sync follows the rename, so a restore that completes just before power loss may not survive it | No change before the tag. Power-loss behaviour belongs to SEC-07 |
| R-4 | Information | The roadmap said "over 550 commits"; the measured count is 730 without merges | Corrected in the roadmap |

`Dashboard.close` calls `CloseProject` before its guarded navigation. That is
safe only while the Dashboard view registers no unsaved state, which a code
comment of 2026-08-18 already records. It is not a finding.

## Not reviewed

These carry most of the changed code and remain to be reviewed before the tag:

- `frontend/src`, about 10,500 lines, apart from the guard paths above:
  editors, charts, the account and administrator screens, settings
- `internal/kernel`, `internal/charts`, `internal/schedaudit`, `internal/analytics`,
  `internal/agile`: scheduling results, levelling, Monte Carlo and the audit rules
- The account, escrow and succession logic in `internal/users` beyond its migrations
- `internal/desktop` App methods beyond the signing paths
- `internal/export` beyond signing, `internal/pdfmeta`, `internal/pdfdoc`, `internal/printing`, `internal/fonts`
- `.github/workflows` beyond the update-channel lines, and the release scripts
- Developer tooling (`tools/`, `scripts/engineering`), needing only a check that it cannot pass on a failure
