+++
title = "Roadmap"
description = "Where GoPMgr is heading: current priorities, the next prerelease and planned work. Direction, not promises."
weight = 60
layout = "wide"
[params]
status = "planned"
applies_to = "Application snapshot 6090c342c049; planning review c6de9809ba6d"
last_reviewed = "2026-12-22"
claim_ids = ["page.roadmap"]
[[params.sources]]
label = "docs/ROADMAP.md"
url = "https://github.com/draconianneocoder-cpu/GoPMgr/blob/4eeb77e504e624029222d9f7a0f6cd8140f3997d/docs/ROADMAP.md"
[[params.sources]]
label = "docs/review/ADR-012-DUCKDB-RETIREMENT-OWNER-DECISION.md"
url = "https://github.com/draconianneocoder-cpu/GoPMgr/blob/6090c342c049eb1175b4ef06c7bebe490079f744/docs/review/ADR-012-DUCKDB-RETIREMENT-OWNER-DECISION.md"
+++

<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

This page describes where GoPMgr is heading. It is a direction, not a release
promise: nothing here has a date, and no figure on this site is a performance
guarantee. For what works today and what is still open, see the
[project status](../status/).

## Now: making existing work dependable

GoPMgr already stores projects locally and handles scheduling, earned value,
charts, documents, exports, encrypted storage and PDF signing. The work in
progress makes those workflows dependable enough for wider testing, in this
order:

1. **Qualify the desktop runtime** on the macOS 27 and Ubuntu 26.04 minimums:
   native saving and recovery, data and dialogs. Check the Windows installer.
2. **Prevent lost edits** by verifying save, discard and cancel in every editor
   that holds unsaved changes.
3. **Prove installation and upgrade** for every advertised package format, on
   real machines.
4. **Make downloads trustworthy** with code signing, notarization and a live
   update channel. The signed update mechanism is built and tested; it needs
   signing keys before releases can use it.
5. **Improve keyboard and assistive-technology support** before a broad
   release.

Memory planning is part of this work, not a later optimisation: each
memory-heavy change must show how it behaves when the computer runs short.

## Next prerelease: v1.1.0-alpha.3

The next prerelease will be unsigned, with the in-app update channel switched
off. It is not ready to tag.

| Item | Where it stands |
| --- | --- |
| Package versions taken from version tags only | Done |
| Account data marked so a build refuses data written by a newer one | Done |
| Release notes say going back to alpha.2 is unsupported, and to copy your data before installing | Done; the first is enforced by the release checks |
| Update channel confirmed off in the candidate | Partly checked; no release binary inspected yet |
| Review of the 730 changes since alpha.2 | Partly done: migrations, restore, the unsaved-change guard, the update channel and signing order are reviewed. The data-loss defect found is fixed and two low findings are open; most of the app is still to review |
| Install, upgrade and removal on macOS (Linux packages may be attached, unverified) | Not started; the macOS 27 test machine is available |
| Windows installer | NSIS template compilation passed locally on macOS. Native Windows build, install, upgrade, and removal remain unverified. |
| Target platforms, accepted risks and release operator | Decided: only the macOS 27 Apple silicon installers will be offered. The release waits until a failed save is shown to keep your work, and until upgrading from alpha.2 is shown to keep your data. Other accepted risks and the release operator still await the maintainer |

## Direction: professional scheduling

In October 2026 the maintainer set the long-term goal: professional-grade
scheduling, project controls, interoperability, security, documentation and
analysis, without giving up local-first storage. The work is split into
packages, in this priority order:

| Work package | Priority | Where it stands |
| --- | --- | --- |
| Verified performance baseline | Immediate | Partial: backend baselines and a provisional ceiling comparison recorded on both computers. One warm 500-task Mac Gantt trace reached the first correct retained frame 248.9 ms after mouse-up |
| Connected project model (new storage design) | Critical, foundational | Design ratified. Storage and activation await separate implementation approvals |
| Schedule-quality audit | High | First slice implemented |
| File inspection and interoperability | Critical | Partial |
| Large-schedule storage, audit and Gantt | Critical | Compact audit proof verified on a disposable encrypted project. Format gating and activation remain open |
| Connected scheduling workspace | High | Proposed |
| Task and resource usage views | High | Proposed |
| Resource and financial planning | High | Partial |
| Advanced scheduling | Medium | Partial |
| Analysis, comparison and reporting | High | Partial |
| Advanced local-first features | Later | Proposed |

The target for large schedules is 50,000 editable activities, tested up to
100,000. That is a goal, not a measured result. Each package needs its own
approval before it is built.

## Planned features

These are approved in principle or proposed. None is scheduled.

- **Hardware security keys.** Optional sign-in with a FIDO2 security key for
  any local user, and later an administrator policy that requires FIPS 140-3
  certified keys. Passwords, recovery codes and administrator recovery stay
  available. Approved in principle; design only.
- **Integrations with other tools.** A provider-neutral framework for
  connecting services such as Jira. Approved in principle; no implementation
  is authorized, and it stays behind the current release work.
- **Scheduling and controls.** Deeper cost forecasting, formal rebaselining,
  more contract, procurement and stakeholder controls, and more checking of
  resource levelling and schedule risk against real project data.
- **Usability and scale.** Keyboard-complete workflows, faster Gantt charts
  for large projects, and translation of the interface. Translation is under
  way: account screens and work-item editors are done.
- **Interoperability.** Wider project-file import and export. Local
  collaboration only once file locking and conflicts behave predictably.

## Later: plugins, reporting and extensions

The worker foundation and storage design have separate approval gates:

1. **A dependable application.** The current work above.
2. **A worker foundation.** Heavy jobs, such as reading other tools' project
   files, would run in separate processes that GoPMgr starts, checks and
   stops. This is in progress: the dependency slice is complete, and code
   for most later slices is on main, not all of it complete. No worker is
   bundled yet. File inspection also needs its own approval after the
   worker foundation.
3. **A new storage design.** Plugins that change project data need a
   storage format with typed, checked changes and a compact audit trail.
   The design is ratified and the compact audit proof passed on a
   disposable encrypted project. Format gating and activation still need
   separate approval.
4. **Extensions and richer reporting.** Third-party extensions, wider file
   import, and reports that are issued once and never change. These are
   design proposals with no approval to build, and each would get its own
   security review.

Alongside this, the maintainer has approved making more of the project's
automated checks mandatory, so fewer problems reach the main branch unnoticed.
The shell checks are clean again. CI runs them with the workflow checks, and
that job fails when a check fails. Requiring it on the main branch has not
started. The memory-scan job fails when the scan fails. Requiring that check
on the main branch has not started. The verify job, which already has to pass
before a change reaches the main branch, scans the full history for secrets
with a pinned tool and fails when that scan fails. It also checks production
npm dependencies and fails when one is high or critical.

## Commitments

- You never need a cloud account or a network connection to use GoPMgr.
- Every new dependency gets a maintenance, licence, security and packaging
  review.
- Keeping your project data and exports compatible comes before adding
  features.
- Release claims are backed by current evidence that can be reproduced.

## Not planned

- Hosted accounts, mandatory telemetry, or online access for core project
  management and export.
- Real-time collaborative editing, until there is a conflict model that
  protects local project data.
- DuckDB and DataFusion. DuckDB was retired in November 2026 in favour of
  analytics written in Go, and a DataFusion trial ended without adoption.

[Read the complete roadmap on GitHub](https://github.com/draconianneocoder-cpu/GoPMgr/blob/4eeb77e504e624029222d9f7a0f6cd8140f3997d/docs/ROADMAP.md).
