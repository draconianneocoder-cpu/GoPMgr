<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decisions, 2026-12-21: G1 plugin supervisor

**Status:** decided by the maintainer on 2026-12-21. The maintainer chose each
answer from rated options.
**Scope:** ADR-010 G1 only. These decisions authorize no shipped plugin,
release or G2 work.

| Subject | Decision | Effect |
| --- | --- | --- |
| Slice order | Later G1 slices may merge while G1-5's TPT-013, TPT-017 and TPT-021 are open | They stay listed as open and must pass before the G1 gate. No test is waived |
| Debug logs (TPT-021) | G1 offers no debug logs | Worker output stays capped, counted and discarded. The redaction, encryption and time-limit rules apply to the first slice that adds such logs |
| Resource limits (TPT-013) | G1 builds and tests enforcement of the count, memory and scratch limits with test budgets | The product's numbers come from measuring MPXJ in G2. OWN-10 stays reserved |
| Failure before READY | Always `PLUGIN_START_FAILED`, whatever the exit code | Plan B.9 applies before READY and transport §5 after it. This confirms the interpretation of the same date |
| Worker limit reached | The job waits for a free worker, then reports that plugins are busy | The wait is bounded and can be canceled. It needs a new B.9 code, `PLUGIN_BUSY`. The waiting time is not set |
| Wording of the busy message | The text in plan B.9 stays as written | It tells the user to restart GoPMgr if the message keeps appearing, because only a restart frees a slot held by a lost worker |
| Exit after the final result | The worker keeps the stream open until the host closes it | A worker that exits first may have its session reported as failed. This can be relaxed later without breaking a worker |

The records these decisions change are the
[G1 plan](../design/adr-010-g1-implementation-plan.md), plan B.9 in the
[implementation plan](../design/adr-010-implementation-plan.md) and the
[transport design](../design/adr-010-g1-transport-design.md).
