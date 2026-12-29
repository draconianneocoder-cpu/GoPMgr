<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decisions, 2026-12-29: several open copies, and memory on Windows

**Status:** decided by the maintainer on 2026-12-29, from rated options.
**Scope:** two questions that the [decision of 2026-12-28](heavy-work-memory-owner-decision-2026-12-28.md)
left open. Its values, and those of the [decision on small tasks](heavy-work-share-owner-decision-2026-12-29.md),
stand.

| Subject | Decision | Not chosen |
| --- | --- | --- |
| Several open copies of GoPMgr | One large task at a time across all of them, by a file lock that the system gives back when a copy ends in any way. A second copy waits | A smaller share for each copy; leaving each copy its own 25% |
| Memory on Windows | Read it with a small C function, as the code for Windows workers does. This replaces the decision of 2026-12-02 not to read it, which was made because the query needed unsafe Go code | Keeping 1 GiB |

**What follows on Windows.** Once memory is read there, the rules of 2026-12-28 apply
as they do on Linux: 25% of installed memory, at most half of what is free, and 1 GB
kept for saving. A computer with little memory or little free then allows less than
the 1 GiB of today, and others allow more. **Measure this computer** becomes available.

**Not decided here.** Whether the 25% also applies to a memory limit that Linux sets
for GoPMgr, in place of installed memory, was put to the owner as the author's reading
and has not been confirmed or rejected.
