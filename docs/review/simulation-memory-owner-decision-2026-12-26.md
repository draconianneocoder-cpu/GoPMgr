<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decision, 2026-12-26: how much memory a simulation may use

**Status:** decided by the maintainer on 2026-12-26. The maintainer chose the
rule first and the values after they had been measured, each from rated options.
**Scope:** Monte Carlo simulations and their risk report, as the second part of
the MR-1 pilot in the [resource contract](../design/resource-resilience.md).
It sets no hardware profile and no budget for other work: DEC-HARDWARE and
OWN-10 stay open.

| Subject | Decision |
| --- | --- |
| When memory is short | A simulation runs with fewer workers, which takes longer and gives the same results. It is refused only if one worker does not fit |
| Limit | 25% of installed memory, and at most 50% of the memory the system says is free, where it says so (Linux) |
| Where memory cannot be read | 1 GiB, as on Windows. A failed reading never means that there is no limit |

What the values allow, for tasks with three links each: about 248,000 tasks on
8 GB, 499,000 on 16 GB and 123,000 where memory cannot be read. The figures are
estimates from measurements on one Mac with 50,000 and 200,000 tasks; see the
[record](../testing/resource-resilience-assurance.md#monte-carlo-memory-limit-mr-1-pilot-second-part-2026-12-26).

**Not chosen:** 40%, 75% and 2 GiB, which leave less memory for everything else;
15%, 30% and 0.5 GiB, with which 100,000 tasks would not run where memory cannot
be read.
