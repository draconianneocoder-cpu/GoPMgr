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
found none of those in the parts it read. It did find one data-loss defect
in unsaved form input (R-1), fixed on 2026-12-07. That is not a claim about the parts it did not read.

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
| Schema and encryption migrations (`internal/db`, `internal/users`) | Read: every `CREATE TABLE`, `ALTER TABLE` and table rebuild added since alpha.2, every function `users.Store.migrate` and `db.Database.Migrate` call, and the data each one writes on open |
| Project restore (`internal/db/backup_restore.go`, `publish_restore_*.go`, `App.restoreProjectArchiveFrom`) | Read. A restore always goes into a newly reserved project folder, and a failure removes only that folder, so an existing project is never touched |
| Removing the plaintext copy (`internal/db/plaintext_backup.go`) | Read |
| WBS storage (`internal/db/wbs_store.go`) | Reachability only: only tests call `OpenWBSStore`, so a release creates none of its tables |
| Unsaved-change guard (`frontend/src/lib/session.svelte.ts`, `autosave.svelte.ts`, `draft-guard.ts`, sign-out, the menu's and the Dashboard's project close) | Read; searched for view changes that bypass the guard and for components that register drafts. The other places that clear `session.project` are not affected: Project Settings reopens the same project after encrypting it, the repair panel clears it only after the backend has closed a project it could not reopen, and the project picker is its own view |
| Update channel (`internal/update`, `scripts/release-update-ldflags.sh`, `release.yml`) | Read |
| Signed export order (`internal/export/pdf.go`, `internal/desktop/app_documents.go`, `internal/reporting/reporting.go`, `internal/documents/pdfa.go`) | Read the three signing paths |
| First sign-in of an account someone else created (`internal/users/first_sign_in.go`, `credentials.go`; added 2026-11-30) | Read on 2026-12-08 at `087acb74`. No defect found. The first password, the escrow pin and the personal key are replaced, and the recovery codes, the sealed copy of the first key and grants sealed to the old personal key are removed. All of it happens in one transaction that rechecks the credentials it read, so a refusal changes nothing. Every place `internal/users` wraps or seals an account key is covered. Sign-in, headless sign-in and the commit of a sign-in refuse an account still marked to set its password. A recovery-code reset cannot reach one: only the account's own session makes its codes. The deletion log and catalog are keyed from a session, so none exists before first sign-in. One test gap was closed: the refusal test planted a file directly in `projects/`, so a check that looked only at the top level would have passed while missing a real project database one folder down. A case for `projects/<id>/project.gopmgr` now fails against such a check |
| Closing the window or quitting with unsaved drafts (`frontend/src/lib/native-close.ts`, the Wails quit hook in `internal/desktop/app.go`) | Read on 2026-12-07. No defect found: a quit or window close asks the unsaved-changes guard first, and a single permit lets the app close only once the guard has saved or discarded |
| Super administrator, standby, takeover and administrator-key replacement, recovery code and new key (`internal/users/super_admin.go`, `succession.go`, `escrow_rotation.go`, `escrow_recovery.go`, `escrow_new_key.go`, the administrator branch of sign-in in `escrow_enroll.go`, and their App methods in `internal/desktop/app_super_admin.go`; ADR-005) | Read on 2026-12-08 at `087acb74`. No defect found, and no test added: each ADR-005 rule read has an owner test in `super_admin_test.go`, `succession_test.go`, `escrow_rotation_test.go`, `escrow_rotation_integrity_test.go`, `escrow_recovery_test.go` or `escrow_new_key_test.go`. Only the super administrator changes administrators, and nobody can disable, delete or demote them. A hand-over or standby passes the key only after the attestation check, and the role moves without the key when it does not open. A takeover needs the period to have passed, from the later of the last sign-in and the time the role or standby was given; a period read from `system.db` is held to 7 to 365 days, and two claimants are serialized by the write lock. Every change that ends someone's hold on the key replaces it at once or marks the replacement pending; a failed automatic replacement rolls back only itself and stays pending. A recovery code restores the key only when the actor's own pin and the active key both match it, and a new key is refused while another administrator who can sign in holds a grant of the current one. The App opens the key for each operation, so no copy of a replaced key stays in memory. Two behaviours ADR-005 already accepts: setting the clock forward lets an administrator take the role early, and a replacement run at the super administrator's sign-in drops the standby's key, which the Admin panel then offers to pass again |
| Administrator access to a user's data and the sign-in notice (`internal/users/escrow_access.go`, `escrow_enroll.go`, `access_notice.go`; `internal/desktop/app_admin_access.go`; ADR-004) | Read on 2026-12-08 at `5f543a17`. One defect, R-6, fixed. Only the super administrator, holding a grant that opens with their own key and matches their pin, opens an account's data. The checks, the opening and the access record with its reason are one transaction, and the key is released only after it commits. The App keeps the key for that access only: every session change, sign-out or loss of the super administrator role zeroes it, and a project is viewed as a read-only copy confined to the account's projects folder. Enrollment seals nothing to a key the account did not pin, a forged or unusable grant is removed and recorded, and the super administrator's sign-in removes any sealed key that does not open. The other rules read already had owner tests in `escrow_access_test.go`, `escrow_enroll_test.go`, `access_notice_test.go`, `app_admin_access_test.go`, `app_admin_view_test.go` and `app_admin_boundary_test.go`. Noted, not changed: the project file is checked to be a regular file before it is copied, and another account on the same operating-system user could swap it in between; such an account can already change any GoPMgr file |
| Account identity, sign-in, password change and recovery codes (`internal/users/account_identity.go`, `account_status.go`, `credentials.go`, `store.go`, `password_change.go`, `recovery.go`, `recovery_rotation.go`; their App methods in `internal/desktop/app_session.go`) | Read on 2026-12-08 at `17c30132`. One hardening gap, R-7, fixed. Sign-in checks the password before it says an account is disabled or must set its password, and a wrong password costs the same work for a name that does not exist. A password change rechecks the stored hash it read before writing, so two changes cannot both succeed. A failed recovery code always costs as many checks as a full set of codes, so its time does not tell an unknown name or an account with few codes left. A code that works is spent in the same transaction that resets the password; two uses of one code cannot both commit. A code from before key wrapping cannot reset the password, so it cannot leave encrypted projects unreadable. New codes from App Settings need the current password and replace the old ones only when confirmed. The rules read already had owner tests in `account_identity_test.go`, `password_change_test.go`, `recovery_test.go`, `recovery_rotation_test.go` and `admin_recovery_test.go`. Password changes and resets are not recorded as account events; no requirement asks for that |
| Project files: list, create, open, close, clone, delete and encrypt, and the projects-folder confinement (`internal/desktop/app_projects.go`, apart from restore) | Read on 2026-12-08 at `be1f3644`. One defect, R-8, and two low findings, R-9 and R-10, fixed. Every path from the frontend is confined to the account's own projects folder, to where the project list finds a project (a project file directly in it, or one named `project.gopmgr` or `project.pmforge` one or two folders down), as an existing regular file reached through no symbolic link; a name the frontend got back with U+FFFD is matched to the one real entry or refused. A deletion is serialized, records `requested` before removing anything and refuses a file the account's key cannot open. Creating reserves a fresh folder atomically and removes it again if the database cannot be made. Cloning the open project takes a `VACUUM INTO` snapshot rather than copying files under a live WAL. Encrypting closes the project first and keeps the unencrypted copy. The rules read already had owner tests in `project_path_confinement_test.go`, `project_storage_test.go`, `project_deletion_test.go`, `encryption_migration_test.go` and `session_state_test.go` |
| Session and administrator boundaries | Not re-read. Covered by `app_session_boundary_test.go` and `app_admin_boundary_test.go`, which classify every bound App method ([STATUS](../STATUS.md), security findings) |

## Gate checklist

| Gate item from the release plan | State | Evidence |
| --- | --- | --- |
| Recorded recovery action for each schema or encryption migration since alpha.2 | Recorded, not yet in a built release | Since 2026-12-07 [platform-notice.md](../release-notes/platform-notice.md), which starts every release's notes, tells users to copy the whole GoPMgr data folder before installing and how to go back with that copy (R-2). Going back that way is not tested |
| No tracked private material, credentials, user databases, exports, certificates or local-only archives | Verified | `git ls-files` at `d9209395` was searched for handoff notes (`session-notes`, `.agent_memory`), databases (`*.db`, `*.gopmgr`, `system.db`, `*.sqlite`), keys and certificates (`*.p12`, `*.pfx`, `*.pem`, `*.key`), `.env` files, archives and packages (`*.zip`, `*.tar*`, `*.tgz`, `*.7z`, `*.dmg`, `*.pkg`, `*.deb`, `*.rpm`, `*.exe`, `*.pmba`) and exports (`*.pdf`, `*.xlsx`). It finds only test fixtures: three `testonly-*.p12` certificates, two synthetic SQLCipher databases in `internal/sqlitedriver/testdata`, and `scripts/release-tool-versions.env`, which holds tool versions |
| Candidate ships with the update channel unconfigured | Partial | `release.yml` reads `vars.GOPMGR_UPDATE_PUBLIC_KEY` and uses no environment. On 2026-12-07 the repository had no Actions variables, so the key is empty and `scripts/release-update-ldflags.sh` leaves `ManifestURL` and `UpdateChannelPublicKey` unset. No release binary has been built and inspected. Repeat the variable check at the candidate |
| PAdES remains the final PDF change, after PDF/A | Verified (source) | All three signing paths sign the bytes after PDF/A tagging and change nothing afterwards: `export.renderPDFWithSignerLoader`, `App.exportDocumentPDFSignedWithRuntime`, and the combined report's `Finalize` step, which runs after `documents.BuildCombinedReport` tags it and before `reporting.Service.Export` writes the file. `pdfmeta.TagPDFA` returns its input unchanged on every error |
| Release-note behaviour changes match the code | Verified (source and tests), for the plan's statements | Each of the six statements in the release plan matches the code at `6e246f2c`, and its owner tests pass there (see "Release-note statements" below). No release-note draft exists yet; the notes written for the candidate need the same check |
| Adversarial review of the complete candidate diff | Partial | This document, at `d9209395` |

### Migrations an alpha.2 installation goes through

Each runs when the file is first opened by the new build unless the table says
otherwise. Apart from the account identities and one rebuild, all are additive.

| File | Change | Notes |
| --- | --- | --- |
| `system.db` | Reader level in `PRAGMA user_version` | Checked first, before any statement can change the file (`schema_gate.go`). alpha.2 ignores it |
| `system.db` | New columns `users.disabled`, `users.must_set_password` | `ALTER TABLE … ADD COLUMN` with defaults; existing accounts are not marked to set a new password |
| `system.db` | New tables: `account_events`, `access_notices`, the `escrow_*` tables, `personal_keys`, `sealed_deks`, `super_admin`, `super_succession`, `takeover_protection`, `account_identity_meta` and `account_identity_registry` | Created if missing |
| `system.db` | Every existing account gets a random account identity in `account_identity_registry`, with triggers on `users` that keep it current | A data write on first open, in one `BEGIN IMMEDIATE` transaction (`migrateAccountIdentity`) |
| `system.db` | The super administrator is assigned: the earliest enabled administrator, recorded in `super_admin` and the account history | Not at open: on first use of the role (`ensureSuperTx`) |
| `deletions.gopmgr` in each user's data folder | New encrypted file holding `deletion_events`, the record of deleted projects | Created on first use; alpha.2 never reads it |
| `system.db` | `account_events` rebuilt without its original `CHECK`, and `super_succession.standby_named_at` added | Only in files from development builds: alpha.2 had neither table. The rebuild runs inside `BEGIN IMMEDIATE` and keeps every row and id |
| Project file | `charts.version INTEGER NOT NULL DEFAULT 1` | Added on a writable open; a read-only open adds nothing |
| Project file | Engine SQLCipher 4.20.0, then 4.21.0 | Old-engine fixtures are tested ([4.21 evidence](../testing/sqlcipher-4-21-upgrade.md)). The Windows engine build is unverified |

Not tested: whether alpha.2 still opens a project file after alpha.3 has added
`charts.version`. The release notes cover going back only for account data.

## Release-note statements

Checked on 2026-12-07 against the code at `6e246f2c`, which is `main` at
`d9209395` plus this review's changes; none of those changes touches the code
below. Tests run on macOS: `go test ./internal/kernel/ ./internal/export/
./internal/reporting/`, the matching `internal/desktop` tests (Monte Carlo,
levelling, part-day, MSPDI, combined and signed reports), and the chart editor
and Dashboard Vitest files (251 tests). All pass.

| Statement in the release plan | Where the code does it | Owner tests |
| --- | --- | --- |
| MSO, SNLT and FNET are scheduled | `kernel.CalculateCPM`: forward pass SNET, FNET, MSO, MFO; backward pass MSO, MFO, SNLT, FNLT | `constraints_test.go`: `TestMSOPinsStartAndLateStart`, `TestSNLTCapsLateStart`, `TestFNETDelaysFinish` and the violation cases |
| A "no later than" date on a non-working day means the previous working day; one before the start cannot be met; MSO or MFO on such a date is violated; part-day tasks show on their start day; levelling keeps levelled starts and writes no SNET; the editor says when a constraint is not applied | `latestWorkdayOffset`, `ConstraintLateShift`, `kernel.LevelStartsToKeep` (no code outside the editor's own option list writes `SNET`), the `cpm.constraint.unapplied.*` messages in the CPM editor and `gantt.bar.constraintUnapplied` on Gantt bars | `TestSNLTOnASaturdayMeansFriday`, `TestFNLTBeforeTheProjectStartIsViolated`, `TestMustDatesThatAreNotWorkingDaysCannotBeMet`, `TestAnchorScheduleShowsAPartDayStartOnItsDay`, `TestApplyConstraintDatesSaysWhyAConstraintIsNotApplied` |
| Resource demand counts part days; levelling works in part days; whole-day schedules unchanged | `internal/kernel/resources.go` | `TestPartDayDemandMatchesAnEighthDayGrid`, `TestLevelResourcesInPartDays`, `TestLevelChartResourcesLeavesAFittingPartDayChain`, the overallocation contract and differential tests |
| Monte Carlo applies date constraints and levelled starts, and refuses a schedule beyond the length limit; the CPM and Gantt editors warn when the schedule changed since levelling | `App.RunChartMonteCarlo` arms constraints from the project start and checks a copy against the scheduling limit; `leveling.stale` in `_layered_editor_shell.svelte` and `GanttEditor.svelte` | `internal/desktop` Monte Carlo tests, chart editor Vitest files |
| MSPDI import (Constraints option, on by default) and export carry constraints | `export.MSPDIImportOptions.IncludeConstraints`; the Dashboard import option starts checked; `ConstraintType` and `ConstraintDate` in `internal/export/mspdi.go` | `internal/export` MSPDI tests |
| PAdES and GnuPG signed reports can include a schedule audit; PAdES signed reports run preflight and write the provenance manifest | Both `ExportCombinedReportSigned` and `ExportCombinedReportGnuPG` build the report through `reporting.Service.Export`, which resolves audit sections, runs preflight and writes the manifest | `internal/reporting` tests, `internal/desktop` combined and signed report tests |

## Findings

One low privacy defect, R-6, and one hardening gap, R-7, were fixed in public by owner decisions of 2026-12-08, and so were R-8, a data-loss defect, and the low findings R-9 and R-10. No other confirmed security defect was found, so none is held privately.

| ID | Severity | Finding | Proposed action |
| --- | --- | --- | --- |
| R-1 | Medium (data loss) | The Dashboard's **Close project** closed the project before it checked for unsaved drafts. `Dashboard.close` calls `CloseProject` and cleared `session.project`, then navigated through the guard. Since 2026-11-24 (`c5c07310`) the Cost Control panel on the Dashboard registers its typed drafts with that guard, and its comment promises that closing the project asks first. Reproduced at `d9209395` with a throwaway Vitest case (not committed): after typing an amount and clicking Close project, `CloseProject` had been called once and `session.project` was null, and only then was the leave prompt pending. Saving from that prompt targets a project that is already closed, so the draft cannot be kept (not run). The menu's Close Project and sign-out run the guard first and are not affected. Stored data is not lost | **Fixed 2026-12-07**: `Dashboard.close` now closes the project in the guard's `beforeCommit` step, as the menu does, and shows a message if closing fails. `Dashboard.test.ts` "asks about an unsaved Cost Control draft before closing the project" fails against the old code |
| R-2 | Gate gap | No recovery action is recorded for the migrations above, as the release plan requires. Once alpha.3 has opened the data, the only route back is a copy taken beforehand, and nothing tells users to take one | **Recorded 2026-12-07** (the review's recommended option): the platform notice tells users to quit GoPMgr and copy the data folder before installing, names the folder on each platform, and says how to go back. The owner may instead choose an automatic copy of `system.db` before migration |
| R-3 | Low | A signed document or report is still signed and written when PDF/A tagging fails. `documents.tagPDFA` logs the failure and passes the untagged bytes on, so the user gets a signed PDF that is not PDF/A with no notice in the app. New in this range (`7cc1ce8e`, PDF/A-2u by default). The file does not claim PDF/A it lacks | No change before the tag. `pdfmeta.TagPDFA` fails only on malformed PDF structure or an embedded font over 64 MiB or with an unknown filter; GoPMgr writes the PDF itself, and font import refuses files over the same 64 MiB, so the fallback is not reached by GoPMgr's own output. The user guide, help and website say PDFs are PDF/A-2u, which holds on that basis. Whether a signed export should fail instead is an open owner decision |
| R-4 | Low | Restore publishes with a no-replace rename (`renameat2` `RENAME_NOREPLACE` on Linux, `renamex_np` `RENAME_EXCL` on macOS, `MoveFileEx` without replace on Windows). A Linux file system without `RENAME_NOREPLACE` refuses it, so restore fails with an error and changes nothing. No directory sync follows the rename, so a restore that completes just before power loss may not survive it | No change before the tag. Power-loss behaviour belongs to SEC-07 |
| R-5 | Information | The roadmap said "over 550 commits"; the measured count is 730 without merges | Corrected in the roadmap |
| R-6 | Low (privacy) | A deleted account's name can be reused (by design), but the sign-in notice and "My data access history" chose events by username. A new account under that name was shown the deleted account's administrator accesses, with the reasons the administrator gave, and its own notice counted them. Reproduced at `5f543a17` with a throwaway test. Only accesses, new-key and recovery-code notices are affected; no key or data of the deleted account is reachable, since every key table is removed with the account | **Fixed 2026-12-08**: those reads count only events after the name's latest deletion. `TestAccessNoticesSurviveReopeningAndGoWithTheAccount` fails against the old code at each of the four reads |
| R-7 | Low (hardening) | `IssueRecoveryCodes`, which asks for no password, replaced an account's codes whenever it was called. The screens call it only after creating an account or its first sign-in, when there are none, but any code running in the signed-in window could call it and get a new set of codes, a lasting way into the account, without the password that App Settings asks for. It needs that code already running, so it adds no access the window lacks while it is open | **Fixed 2026-12-08** by owner decision: it now issues codes only to an account that has none, used or not, and otherwise refuses and changes nothing. `TestIssueRecoveryCodesNeverReplacesAnAccountsCodes` fails against the old code |
| R-8 | Medium (data loss) | Deleting a project removed its whole folder, and Project Settings saves every backup of the project in that folder. A user who made a backup and then deleted the project lost the backup too, although the picker says to restore a deleted project from a backup. A project folder moved into another one in a file manager was listed as a project, and deleting the outer project removed it as well, with no deletion record for it. Reproduced at `be1f3644` with throwaway tests. Not new in this range: both date from before alpha.2 | **Fixed 2026-12-08** by owner decision: deleting removes the project file, its SQLite sidecars and its unencrypted pre-encryption copy, and the folder only if nothing else is left in it. `TestDeleteProjectKeepsBackupsAndAnotherProjectInItsFolder` fails against the old code and restores the kept backup. Files a file manager writes into folders it shows (`.DS_Store`, `Thumbs.db`, `desktop.ini`) kept an otherwise empty folder; since R-9's fix they do not |
| R-9 | Low | The project list looks for project folders up to two folders deep, but opening, cloning and deleting accept one at most. A project folder moved into another folder is listed and cannot be opened ("project is outside your projects folder"). No data is lost; moving the folder back makes it open. Not new in this range | **Fixed 2026-12-08** by owner decision: opening, cloning and deleting accept exactly what the list shows, and every folder on the way must be a real folder, not a symbolic link. This also refuses a file of another name in a project folder, which was accepted before though never listed. `TestListedProjectsAndOnlyThoseOpen` fails against the old rule at the wrapped project, and at each refused case when its check is removed |
| R-10 | Low | When opening a project fails, the project that was open is already closed, but its path and its administration and Sigma services are kept. The picker and portfolio keep showing it, since they change the shown project only on success, and later calls fail until another project is opened. Those services then work on a closed database, so they return errors and write nothing. Not new in this range | **Fixed 2026-12-08**: `OpenProject` opens and checks the new project before it closes the open one, so a failure leaves that project, its path and its services as they were. `TestOpenProjectFailureLeavesTheOpenProjectOpen` fails against the old order |

A code comment of 2026-08-18 above `Dashboard.close` said the ordering was safe
because the Dashboard registered no unsaved state. That stopped being true when the
Cost Control panel gained its draft guard (R-1); the fix replaced the comment.

## Not reviewed

These carry most of the changed code and remain to be reviewed before the tag:

- `frontend/src`, about 10,500 lines, apart from the guard paths above:
  editors, charts, the account and administrator screens, settings
- `internal/kernel`, `internal/charts`, `internal/schedaudit`, `internal/analytics`,
  `internal/agile`: scheduling results, levelling, Monte Carlo and the audit rules
- `internal/desktop` App methods beyond the signing, restore and project-file paths
- `internal/export` beyond signing, `internal/pdfmeta`, `internal/pdfdoc`, `internal/printing`, `internal/fonts`
- `.github/workflows` beyond the update-channel lines, and the release scripts
- Developer tooling (`tools/`, `scripts/engineering`), needing only a check that it cannot pass on a failure
