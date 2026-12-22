<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decisions, later on 2026-12-22: signed documents and plugin workers

**Status:** decided by the maintainer on 2026-12-22, after the
[first record of that day](owner-decisions-2026-12-22.md). The maintainer chose
each answer from rated options.
**Scope:** signed exports of a single document, and ADR-010 G1-5 to G1-7. These
decisions authorize no shipped plugin, release or G2 work, and set no numbers.

The first row replaces the "Not decided" paragraph of the first record, by
which a refused audit entry did not stop the export of a single document.

| Subject | Decision | Effect |
| --- | --- | --- |
| A signed single document whose audit entry cannot be written | The same rule as for a combined report | It covers certificate and GnuPG signatures. A full disk or a damaged project database now stops signing until it is repaired |
| A job that reaches a plugin release that is off (G1-7) | A separate code, `PLUGIN_NOT_AVAILABLE`, with its own message | The user is no longer told to reinstall GoPMgr, which would not help. This adds one code to the [B.9 list](../design/adr-010-implementation-plan.md#b9-error-codes). GoPMgr should still never offer such a job |
| How the host cancels a worker (G1-5) | It closes the connection | This confirms what is built, and the correction of the same day to the [transport design](../design/adr-010-g1-transport-design.md). The worker is not told why |
| Three interpretations made while building G1 | Accepted | The [failure codes](../design/adr-010-g1-implementation-plan.md#g1-6-failure-codes) for rare worker failures, manifests in JSON, and the version families that a manifest lists for each format |
