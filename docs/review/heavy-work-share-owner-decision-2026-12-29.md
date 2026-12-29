<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decision, 2026-12-29: the memory share for imports and small tasks

**Status:** decided by the maintainer on 2026-12-29, from rated options.
**Scope:** two questions that came up while every large task was given the share of
the [decision of 2026-12-28](heavy-work-memory-owner-decision-2026-12-28.md). The
other values of that decision stand.

| Subject | Decision |
| --- | --- |
| Imports | 25% of installed memory, as for every other large task. The import measurement no longer offers an upper range of up to 40%, which the owner had accepted on 2026-12-01 behind a warning |
| Small tasks | A task estimated at 64 MB or less runs even when little memory is free. It is still refused if it needs more than the computer's 25% |

**Why.** With one rule, the measurement does not offer a limit at which the memory
share would refuse a schedule like the ones it measured. Without the second decision, a computer with less than about 1 GB free
would refuse even a small levelling or report. If 1 GB was free, saving keeps at least
936 MB of it.

**What it changes.** A file that needs more than the share is refused after its
tasks, links and assignments have been counted and before it is decoded. A limit that
a user has already set stays as it is; it no longer decides alone.

**What 64 MB covers.** About 5,000 tasks for most large tasks, by estimate. For a
combined report with a schedule audit it is about 3,000.
