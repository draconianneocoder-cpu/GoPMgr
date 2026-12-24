+++
title = "Project status"
description = "What works today, what is still open, and the known defects, as of 23 December 2026."
weight = 55
layout = "wide"
[params]
status = "development"
applies_to = "Application snapshot 6090c342c049; status as of b98a61602612 (23 December 2026)"
last_reviewed = "2026-12-23"
claim_ids = ["page.status"]
[[params.sources]]
label = "docs/STATUS.md as of 23 December 2026"
url = "https://github.com/draconianneocoder-cpu/GoPMgr/blob/b98a6160261287887753e2f640e5a0a854f9871b/docs/STATUS.md"
[[params.sources]]
label = "docs/published-release-tags.txt"
url = "https://github.com/draconianneocoder-cpu/GoPMgr/blob/6090c342c049eb1175b4ef06c7bebe490079f744/docs/published-release-tags.txt"
+++

<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

This page summarises the project's status file as it stood on 23 December 2026.
The status file changes with most merged work. For today's version, read
[docs/STATUS.md on GitHub](https://github.com/draconianneocoder-cpu/GoPMgr/blob/main/docs/STATUS.md).

## At a glance

| Item | Where it stands |
| --- | --- |
| Latest release | v1.1.0-alpha.2, an unsigned evaluation build that predates most of the work below. Read the [evaluation release](../downloads/) page before installing it. |
| Next release | v1.1.0-alpha.3, not ready yet. See the [roadmap](../roadmap/#next-prerelease-v110-alpha3). |
| Platforms | macOS 27 and Ubuntu 26.04 are the targets but are not yet qualified; FreeBSD is a planned intended target (not built or tested). Windows is an unsupported preview. |
| Open defects | KRN-05, listed below. Two confirmed security findings are tracked privately (one fix is merged; details stay private until a release carries it). |

"Implemented" means the code is in the main branch. It does not mean the feature
has been qualified on your platform.

## Implemented

- **Desktop foundation.** Go 1.27.5, Wails 3.1.0 and Svelte 5; GTK 4 and
  WebKitGTK 6.0 on Linux.
- **Encrypted project storage.** SQLCipher 4.22.0 on SQLite 3.55.0. The engine
  distrusts schemas stored in a file, and a restored backup must match the
  schema this build creates.
- **Schedule-quality audit.** Eighteen rules, with a findings panel in the
  critical-path editor and a section in combined reports.
- **Constraints and levelling.** All eight constraint types. Levelling works in
  part days, keeps its delays separate from constraints, and Monte Carlo
  simulation applies the levelled starts.
- **Microsoft Project exchange (MSPDI).** Import and export carry constraints
  and levelling delays. Imports are limited to 64 MiB and, by default, 100,000
  tasks; a larger file is refused with a clear message.
- **Save protection.** A chart saved from an out-of-date copy is refused, and
  the editor offers to reload or overwrite. Overlapping project saves wait for
  their turn rather than failing as locked, and signed reports and documents
  are released only after their audit entry is synced to disk.
- **Sign-in boundary.** Every desktop action refuses a caller who is not signed
  in, and administrator actions refuse a standard user.

## Still open

- **Native qualification.** Installation, upgrade, recovery, dialogs and
  accessibility are not yet qualified on macOS 27 or Ubuntu 26.04.
- **Trusted distribution.** Signing, notarization and the live update channel
  are built but have no keys yet.
- **Windows.** An unsupported preview. The Go and frontend tests pass on a hosted
  Windows Server, but no one has run the current source on a desktop edition,
  and the release checks have not run on Windows.
- **Large schedules.** 50,000 editable activities is the target, not a
  qualified capacity. ADR-011 Amendment 2 was ratified on 18 December 2026;
  normalized schema and activation slices await separate approvals.
- **Accessibility.** Keyboard and screen-reader coverage of the desktop
  application is incomplete.

## Known defects

| Problem | Status | ID |
| --- | --- | --- |
| The resource histogram's memory grows with the number of resources times the schedule's length. | **Open** since 2 December 2026. | KRN‑05 |
| Memory used by a Microsoft Project import grows faster than the file. | Reduced. Imports above 40,000 tasks are not qualified, and choices above 100,000 need confirmation. | KRN‑04 |
| Importing levelling delays took time growing with the square of the schedule's size. | Fixed 2 December 2026: 20,000 tasks in 0.9 s, down from 12.2 s. | KRN‑03 |
| A new Six Sigma list row could take the ID of an existing row. | Fixed 28 November 2026. | SIG‑01 |

## Waiting on decisions

Normalized-storage slice approvals under ratified ADR-011 Amendment 2, numeric
performance budgets for the reference hardware, and remaining alpha.3 release
gates. Plans beyond these are on the [roadmap](../roadmap/).
