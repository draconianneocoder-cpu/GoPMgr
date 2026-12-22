<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decisions, 2026-12-22: signed exports and plugin workers

**Status:** decided by the maintainer on 2026-12-22. The maintainer chose each
answer from rated options.
**Scope:** signed exports, and ADR-010 G1-5 to G1-7. These decisions authorize
no shipped plugin, release or G2 work, and set no numbers.

| Subject | Decision | Effect |
| --- | --- | --- |
| A signed combined report whose audit entry cannot be written | The entry is written before the file is released | A refused entry stops the export. The other way round is possible: an entry can remain for a file that was then not written. GoPMgr then tries to record that failure too, but a crash or a full disk can prevent it |
| Resource policy per worker (G1-7) | GoPMgr's own record of each tested release holds that release's limits | A worker cannot raise its own limits. The values still come from measuring MPXJ in G2 |
| Rollout state (G1-7) | A stage for each release: off, inspect only, or import. Off is the default | This follows the implementation plan, which enables inspection before import. GoPMgr's code sets the stage; there is no user setting |

## Later the same day

At first, signed exports of a single document kept their earlier rule, in which
a refused audit entry did not stop the export. The first row replaces that.

| Subject | Decision | Effect |
| --- | --- | --- |
| A signed single document whose audit entry cannot be written | The same rule as for a combined report | It covers certificate and GnuPG signatures. A full disk or a damaged project database now stops signing until it is repaired |
| A job that reaches a plugin release that is off (G1-7) | A separate code, `PLUGIN_NOT_AVAILABLE`, with its own message | The user is no longer told to reinstall GoPMgr, which would not help. This adds one code to the [B.9 list](../design/adr-010-implementation-plan.md#b9-error-codes). GoPMgr should still never offer such a job |
| How the host cancels a worker (G1-5) | It closes the connection | This confirms what is built, and the correction of the same day to the [transport design](../design/adr-010-g1-transport-design.md). The worker is not told why |
| Three interpretations made while building G1 | Accepted | The [failure codes](../design/adr-010-g1-implementation-plan.md#g1-6-failure-codes) for rare worker failures, manifests in JSON, and the version families that a manifest lists for each format |
