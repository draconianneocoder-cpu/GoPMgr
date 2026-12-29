<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decision, 2026-12-28: memory for large tasks

**Status:** decided by the maintainer on 2026-12-28, from rated options, after the
[memory inventory](../testing/memory-inventory.md) had been measured.
**Scope:** the five numbers that MR-0 needs from the owner, for the work that
GoPMgr does in its own process. They are limits to build to, not a claim that
GoPMgr was qualified on such a computer: OWN-10 and the acceptance cases stay open.

| Subject | Decision |
| --- | --- |
| Computer to protect | 8 GB of memory |
| Share for all large tasks together | 25% of installed memory, and at most 50% of what the system says is free. 1 GiB where memory cannot be read. This is the [rule for simulations](simulation-memory-owner-decision-2026-12-26.md), now for all of them |
| How they share it | One at a time. The others wait in the order they were asked for |
| Kept free for saving | 1 GB |
| Largest chart | What one save can send today: 64 MiB in one call from the window, until a larger transfer exists (MI-4) |

**What is a large task.** A simulation and its risk report, a schedule import, the
import measurement, a data file import, levelling, the preview of splitting, a
resource histogram, a schedule audit, an export of the schedule or of the
timeline as a calendar, and a combined report or its check. Those that were measured
used about 100 to 500 MB for 50,000 tasks. The preview of splitting, the calendar
export and the check of a report were not measured on their own.

**What is not.** Saving never waits for a turn. These do not take one either and are
not counted: opening and laying out a chart, comparing and setting baselines, the
timeline and portfolio pages, reports of one document, and work on a whole project
file, such as a backup.

**What this changes in earlier decisions.** The simulation's limit is lower than before
where little memory is free, because 1 GB of it is now left alone. The import
measurement still recommends an upper limit of up to 40% of installed memory, which
the owner accepted on 2026-12-01 behind a warning. That is more than 25%. The
conflict matters for imports on small computers and is to be settled when imports get
an estimate; until then both stand as written.

**Order of work.** First the turn and the reserve, then the share for the tasks other
than simulations, which needs a measured estimate for each, then the largest chart.
