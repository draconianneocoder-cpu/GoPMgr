<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner confirmations, 2026-12-29: three readings of the memory rule

**Status:** confirmed by the maintainer on 2026-12-29, after the work was merged.
**Scope:** three points where the author had read the decisions of
[2026-12-28](heavy-work-memory-owner-decision-2026-12-28.md) and
[2026-12-29](shared-memory-owner-decisions-2026-12-29.md) in one of several ways. Each stays as built.

| Subject | Confirmed |
| --- | --- |
| Free memory on Windows | The lower of the free physical memory and what Windows still promises to programs. Some small computers then allow a large task less than the 1 GiB of before |
| A memory limit that Linux sets for GoPMgr | The 25% applies to that limit in place of installed memory. This settles the point that the second decision left open |
| A lock file that cannot be used, as on some network drives | Each open copy works on by itself, one large task at a time in each |
