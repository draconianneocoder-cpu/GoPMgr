<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# PS-00 owner decision, 2026-12-16: S0-v2 fixture and Layer A harness

**Status:** decided by the maintainer on 2026-12-16. This record changes no
product code, check, threshold, budget or release gate.
**How:** in a working session, after a review of the PS-00 kernel benchmark,
the maintainer wrote: "Approve S0-v2 and build the Layer A draft PR".
**Repository state when decided:** `main` at `c4f38c1` (PR 354).
**Context:** PS-00 in [STATUS.md](../STATUS.md) and the
[OWN-10 qualification plan](../testing/ps04-own10-qualification-plan.md).

## Why a new fixture

The OWN-10 plan names the S0 synthetic generator (seed 20261024) as the
first fixture cohort. At T2 it cannot be scheduled: its single long chain
exceeds the kernel's limit of 18,250 working days, so `LayoutChart` returns
"schedule is longer than 18250 working days" instead of a schedule. The
existing T2 kernel benchmark avoids this by timing one kernel stage on a
different fixture, which does not measure what PS-00 asks for: the time
from a user action to a correct result, with peak memory.

## Decisions

| Decision | Chosen option | Effect |
| --- | --- | --- |
| Fixture cohort 1 | **S0-v2** | Cohort 1 becomes S0-v2: S0's seed, duration mix, milestone rate, link types, lags and resource pool, arranged as independent 100-task streams. Stream 0 is a serial spine of 25-day tasks that sets the horizon (2,500 working days at every tier) and is the only critical path. Every tier stays inside the kernel limit and has an answer that can be computed independently. |
| Part-day variant | **S0-v2 part-day** | The same shape with durations in eighths of a day and each assignment at half or full units, so the part-day overallocation path runs at T2. It is the first part of cohort 4. Splits and resource calendars remain to be added. |
| Layer A | **Build it in the spike module, as a draft PR** | An automated harness in `spikes/adr010-s0-baseline` drives the real desktop `App` without a window, five independently launched sessions of 30 operations each, and rejects any result that differs from an independent oracle. It measures `LayoutChart` (Gantt) and `AuditSchedule`, with peak memory per session. |

## What this does not authorize

- Budgets, or a PASS against any candidate in the plan's §4.
- Treating a container or development-machine run as HW-MIN or HW-REC
  evidence. Qualification runs need those hosts.
- Native first-view timing (Layer B) or cold launches.
- Adding the harness to `make verify`, CI or release gates.
- Any change to the kernel limit, the S0 generator or the existing
  `s0bench` results.
