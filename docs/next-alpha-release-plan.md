<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Next alpha release plan

This is the version-neutral execution plan for GoPMgr's next alpha. It does not
authorize a tag, push, hosted workflow, or publication, and it does not turn an
unverified package into a supported-platform claim.

The completed designation, risk dispositions, recovery action, and evidence
for the published `v1.1.0-alpha.2` prerelease are recorded in
[releases/v1.1.0-alpha.2.md](releases/v1.1.0-alpha.2.md).

## Release intent

The next alpha is a limited engineering-validation release. Its purpose is to
collect install, launch, update, persistence, export, and accessibility
evidence from explicitly named target environments. It is not the wider beta:
the P0 exit criterion in [beta-release-backlog.md](beta-release-backlog.md)
still applies to wider distribution.

The candidate must contain no known unfixed critical data-loss, project-data
isolation, update-integrity, or export-integrity defect in its advertised
scope. Package formats without current lifecycle evidence may be attached for
engineering evaluation only if the release notes label them as unverified;
they must not be described as supported.

## Decisions required before candidate preparation

| Decision | Required record |
| --- | --- |
| Version and tag | Confirm the version of record in `internal/cli/parser.go` and `build/config.yml` (`info.version`), then choose the symbolic form `v<version-of-record>-alpha.<sequence>`. |
| Target matrix | Name each OS, architecture, package format, and test host that the alpha will advertise. |
| Trust posture | Decide whether this alpha remains explicitly unsigned or waits for platform signing, macOS notarization, the signed-update keypair, and trusted-certificate PAdES evidence. |
| Residual-risk acceptance | Review every open P0/P1 item and state whether it blocks this limited alpha, remains a disclosed alpha limitation, or is outside the advertised scope. |
| Release operator | Name the person responsible for the tag, hosted run, artifact/digest review, publication, and rollback decision. |

No default owner, date, candidate tag, or platform claim is inferred by this
document.

### Owner decisions recorded on 2026-11-11

| Decision | Record |
| --- | --- |
| Version and tag | `v1.1.0-alpha.3`. The version of record stays `1.1.0`. |
| Trust posture | Explicitly unsigned, with the in-app update channel off. No platform signing, notarization, signed-update keypair or trusted-certificate PAdES evidence is claimed. Confirm on the candidate that the update channel is unconfigured. |
| `system.db` downgrade | A reader-level gate is required before the tag (see [security notes](SECURITY.md)). It cannot protect `v1.1.0-alpha.2`; the release notes must say that going back is unsupported and untested. |

### Owner decisions recorded on 2026-12-14

| Decision | Record |
| --- | --- |
| Target matrix | macOS 27 arm64 `.dmg` and `.pkg` only. Linux and Windows artifacts may be attached as unverified engineering builds. |
| Silent editor data loss | Blocks the tag until ALPHA3-NATIVE-02 passes on the candidate on the advertised macOS target. Crash and power loss stay unverified and are named in the notes. |
| macOS upgrade path | Blocks the tag until an upgrade from `v1.1.0-alpha.2` preserves user data on the downloaded hosted artifact. |

See the [decision record](review/owner-decisions-2026-12-15.md). The other
residual-risk dispositions, the SEC-04 private findings and the release
operator remain open. These records do not authorize a tag, push, hosted run
or publication.

### Behaviour changes the release notes must state

| Change | Statement |
| --- | --- |
| Scheduling constraints (KRN-01, 2026-11-18) | MSO, SNLT and FNET constraints are now scheduled; earlier versions scheduled such tasks as ASAP. Charts holding them can show different dates, float, critical path and audit counts. Saved baselines are unchanged, so variances against them can change. No conversion is needed. |
| Constraint dates, part-day tasks and levelling (2026-11-18) | A "no later than" date on a non-working day now means the previous working day, and one before the project start cannot be met; an MSO or MFO on such a date is flagged as violated. Tasks shorter than a day show on the day their work starts. Levelling keeps delays as each task's levelled start and no longer writes SNET constraints; SNETs written by earlier levelling remain until removed. The editor says when a constraint is not applied. |
| Part-day resource demand and levelling (2026-11-21) | Resource demand counts the part of each day a task uses, on the days its bar shows: a part-day task is no longer counted on the next day as a whole day, so overallocation badges, the histogram and the split preview can change for charts with part-day durations or starts. Levelling works in part days, so part-day tasks can share a day instead of being spread out. Whole-day schedules are unchanged. |
| Monte Carlo and levelling notes (2026-11-21) | Monte Carlo applies date constraints and levelled starts, as the schedule does, so P50/P80/P90 can move for charts that have them, and it refuses a schedule beyond the length limit. The CPM and Gantt editors warn when a levelled chart's schedule changed since levelling. |
| MSPDI constraints (2026-11-18) | MSPDI import (with the new Constraints option, on by default) and export now carry task constraints. |
| MSPDI export numbers and durations (REL-80, 2026-12-31) | A schedule exported as Microsoft Project XML now numbers its tasks, resources and assignments as the format requires, names the project's start, and keeps durations to a tenth of a minute; earlier versions wrote text IDs and rounded to whole hours. Export again any file made with an earlier version. |
| Sprints in the calendar export (REL-81, 2026-12-31) | A sprint in an exported calendar now covers whole days through its last one, on the same dates in every time zone; earlier versions left out the last day. Export the calendar again. |
| Large numbers in Word and OpenDocument files (REL-82, 2026-12-31) | A number of a million or more in a list, such as a Project Budget's cost categories, prints in full; earlier versions printed `1.25e+06`. |
| Monte Carlo risk report (REL-83, REL-84, 2026-12-31) | Long project, chart and task names stay in their place, and a schedule in which no duration varies no longer has a leading risk driver. |
| Six Sigma report file name (REL-85, 2026-12-31) | The file keeps the title's own letters, with spaces, and a long title is cut. |
| Six Sigma report contents (REL-86, 2026-12-31) | The report now prints everything entered, including the Voice of Customer and the measurement methods, so it can be longer. Export again a report made with an earlier version. |
| Six Sigma root causes and solutions (REL-87, 2026-12-31) | A cause can be marked as a root cause with its evidence, in the dialog that holds its five whys, and a solution can have a description. The report prints them. |
| Exporting a Six Sigma report with unsaved text (REL-88, 2026-12-31) | The app asks whether to save or discard it first; earlier versions left it out of the report without a word. |
| Portfolio rollup (REL-89, 2026-12-31) | The rollup says how many projects could not be read and are in no total; earlier versions left them out without a word. |
| Resource capacity that cannot be read (REL-90, 2026-12-31) | Levelling, its preview, the histogram and the schedule audit refuse; earlier versions counted everyone as full-time. |
| Cost entry quantity of 0 (REL-91, 2026-12-31) | It is refused; earlier versions saved the entry without it. Leave the box empty for no quantity. |
| Holidays in the calendar export (REL-92, 2026-12-31) | They cover the project's dates also when only one date is set or a date has a time. |
| Charts in the combined report (REL-93, REL-94, 2026-12-31) | A linked CPM chart prints with its dates, float and critical path, as its editor shows it. RACI, risk, stakeholder and work breakdown charts stay inside the page without overprinting, and the page counts what it has no room for and says when its text is too small to read on paper. In the network, PERT and CPM editors too, a link now passes between the boxes, not behind them. Export again a report made with an earlier version. |
| Gantt, burndown and cumulative flow charts in documents (REL-97, 2026-12-31) | A schedule field of a Project Plan, Project Schedule or Status Report takes a CPM or a Gantt chart, and a Status Report can link a burndown and a cumulative flow chart. A combined report prints them, and its warning that they are not linked can be cleared. A Gantt chart of more than about 30 tasks counts the rows that do not fit its page. |
| One project open in two copies of GoPMgr (PROJ-10, 2026-12-31) | A form whose record was saved in the other copy after it was opened no longer replaces that save. It keeps what was typed and offers Reload or Overwrite, as charts do. Resource calendars can be saved again (REL-98). |
| Account and administrator screens (REL-99 to REL-103, 2027-01-01) | New recovery codes stay on screen until they are acknowledged: no menu item leaves them. Another user's data is closed if the administrator left while it was opening. A failed close keeps the page open, with its text. |
| Project screens (REL-104 to REL-109, 2027-01-01) | A project that is not encrypted can be opened again: the project list and the Portfolio offer **Encrypt and open**; the Encrypt button in Project Settings is gone, as no such project could reach it. Forms in Project Settings ask before typed text is dropped, and deleting a scenario or a calendar asks first. A click on a timeline date no longer moves it. |
| Chart editors (REL-110 to REL-117, 2027-01-01) | Schedule charts no longer ask for a layout without end. The last edit is stored before a baseline, a splitting preview, a histogram or earned-value figures read the chart. Ctrl/Cmd+S saves in every chart editor, Connect can be cancelled, and a removal from a statistics chart can be undone. A chart opens on a loading page until it has been read. |
| Link labels that cannot be read (REL-95, 2026-12-31) | The CPM and Gantt editors name them; they still count as `FS`. Correct them, for example `FS+2d` to `FS+2`, and the dates change. |
| Closed date of a work item (REL-96, 2026-12-31) | Moving an item out of done clears it. Items reopened on the board earlier keep their old date until they are moved or saved again. |
| Signed reports (2026-11-18) | PAdES and GnuPG signed reports can include a schedule audit. PAdES signed reports now run report preflight and write the provenance manifest, as unsigned exports do. |
| Replacing the administrator key (ESC-02, 2026-12-08) | A replacement that is to keep a standby who has no account key is now refused and changes nothing; earlier versions replaced the key and left the standby without it. The standby signs in once, or the standby is changed first. |
| Refused first administrator key (ESC-01, 2026-12-08) | If GoPMgr's records were changed outside it so that the first administrator key cannot be made, the account history now says so. Sign-in still works. |

## Candidate entry gate

Run from the exact clean commit proposed for the tag:

```sh
git status --short
make verify
make lint-all
make license-check
make coverage-ledger-drift
make release-scope
make check-release
GOPMGR_RELEASE_TAG=v<version-of-record>-alpha.<sequence> make tag-preflight
```

ADR-004 escrow rotation (owner decision 3) is built (ADR-005 part 3a,
2026-10-07), as are the recovery code (part 3b, 2026-10-07) and a new key
with a sign-in notice when nobody holds the old one (part 3c, 2026-10-09),
and all three are on `main`, so
[ADR-005](design/ADR-005-super-administrator-and-succession.md) no longer
holds the tag. See
[ADR-004](design/ADR-004-administrator-access-to-user-data.md).

Before the tag, also require:

- an adversarial review of the complete candidate diff and release claims;
- current dependency/advisory results from the full release gate;
- a release note draft that distinguishes verified facts, blocked checks,
  unrun checks, and known limitations;
- no tracked private handoff material, credentials, user databases, exports,
  certificates, or local-only branding archives;
- a recorded recovery action for any schema or encryption migration included
  since the prior alpha.
- `make check-encrypted-db` from the candidate commit, including the SQLCipher
  source-provenance, WAL-reset (with its guard-removed control), and
  old-engine fixture tests. The SQLCipher 4.22.0 engine
  must also be built and run on a Windows desktop. So far only the hosted
  jobs (Windows Server) have built it and passed the Go tests
  ([4.22 evidence](testing/sqlcipher-4-22-upgrade.md),
  [4.21 evidence](testing/sqlcipher-4-21-upgrade.md),
  [4.20 evidence](testing/sqlcipher-4.20-upgrade.md)). A future SQLCipher source refresh must update the pinned
  provenance and retain equivalent evidence before a tag.

## Platform evidence matrix

| Surface | Current evidence boundary | Alpha requirement |
| --- | --- | --- |
| macOS `.dmg` / `.pkg` | Unsigned local arm64 packaging and selected lifecycle flows have prior evidence. `.github/workflows/release.yml` currently builds and uploads only `.dmg`; `.pkg` is local-only via `make package-macos-installer` until added to `release.yml`. | Rebuild from the candidate; inspect package contents; install, launch, preserve user data across relaunch/upgrade, and remove the app without removing user data. Run Gatekeeper/notarization checks only if credentials are provisioned. |
| Linux `.deb` / `.rpm` | Package structure and version ordering have evidence; a real root-level install/launch/removal cycle is still unavailable on the SSH-only host. | Obtain an interactive display and installation authority, or label the packages unverified and do not advertise Linux support. |
| Windows `.exe` | Hosted Windows Server builds the app and passes the Go and frontend tests (2026-12-23). No installer or desktop evidence is recorded. | Obtain a Windows host and run install, launch, update/upgrade, uninstall, data-preservation, and Narrator/keyboard smoke checks, or label the artifact unverified and do not advertise Windows support. |
| Signed update channel | Code and manifest verification are tested, but the release keypair is not provisioned. | Provision and protect the Ed25519 keypair, verify the embedded public key and manifest URL, test a real alpha-to-newer-alpha update, or state that updates are disabled. |
| PDF/A and PAdES | Deterministic and external-validator harnesses exist; trusted-certificate evidence is blocked. | Run the local/external gates. Do not claim trusted-chain validity without a separately supplied trusted sample and `make check-pades-trusted` evidence. |
| Recovery-code printing (ADR-005 part 3b) | macOS: printer listing and a refused print to a missing queue run against real CUPS; a real print not yet run. Linux: unit tests only (CI has no CUPS). Windows: built and unit-tested, never run (owner decision: ships marked unverified); a field-separator bug in the Windows listing was found by review, not by running it. | Run one real print on macOS and Linux before the tag, or say in the release notes that it was not run; the notes must say Windows printing is unverified. |
| Keyboard and assistive technology | Focused macOS keyboard work exists; broad VoiceOver and all Windows AT coverage remain open. | Run the flows advertised in the alpha notes and record the exact screen reader, OS, route, and outcome. |

The untagged 2026-12-25 native runs provide partial evidence for macOS and
Ubuntu. The Mac upgrade used a copy of data written by alpha.2. The Ubuntu
package exercise did not run the alpha.2 app on Ubuntu 26.04. The candidate
still needs the macOS upgrade, editor and recovery checks on the actual
artifacts. Include restoration of a large project backup and recovery after
an insufficient-space refusal. See the [native pass record](testing/native-qualification-2026-12-25.md).

## Publication sequence

1. Freeze the candidate commit and complete the entry gate.
2. Resolve the decisions above and write release notes from the evidence matrix.
3. Push the reviewed branch/commit only after explicit approval.
4. Create and push the approved prerelease tag. The tag-triggered workflow must
   pass preflight before any package job can build artifacts; its final job
   creates a draft GitHub prerelease rather than publishing immediately.
5. Review every hosted job and every draft-release package name, platform
   metadata, signature/trust result, SHA-256 digest, generated note, and
   required limitation before publishing the draft. Review the signed-update
   manifest when the channel is configured; otherwise record that the channel
   is disabled and no manifest was produced. Keep the platform notice from
   `docs/release-notes/platform-notice.md` at the top of the notes; if the
   draft's notes are rewritten by hand, put it back first.
6. Publish the reviewed draft as a GitHub prerelease, not a general release.
   Add the tag to
   `published-release-tags.txt` only after the public release exists and has
   been independently checked.
7. Repeat the advertised install/launch/persistence/removal checks against the
   downloaded artifacts, not the local pre-publication copies.

## Stop and rollback conditions

Stop publication for a failed required gate, mismatched version/channel,
missing or unexpected artifact, invalid digest/signature, project-data loss or
cross-project disclosure, migration failure, or a release note that overstates
evidence. If a defect is found after publication, mark the release affected,
remove it from recommendation, preserve diagnostics without user data, fix on
a new commit, and issue a new alpha sequence. Never move or reuse the original
tag.

## Evidence record

For each candidate, preserve the commit, tag, commands, tool versions, host OS
and architecture, package digest, outcome, and reviewer. Use only these states:
`Verified`, `Failed`, `Blocked`, `Not run`, and `Decision needed`. A structural
source check is not native lifecycle evidence, and a local pass is not hosted
workflow evidence.
