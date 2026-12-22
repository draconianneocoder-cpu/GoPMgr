<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decisions, 2026-12-22: signed reports and plugin workers

**Status:** decided by the maintainer on 2026-12-22. The maintainer chose each
answer from rated options.
**Scope:** signed combined reports, and ADR-010 G1-7. These decisions
authorize no shipped plugin, release or G2 work, and set no numbers.

| Subject | Decision | Effect |
| --- | --- | --- |
| A signed combined report whose audit entry cannot be written | The entry is written before the file is released | A refused entry stops the export. The other way round is possible: an entry can remain for a file that was then not written. GoPMgr then tries to record that failure too, but a crash or a full disk can prevent it |
| Resource policy per worker (G1-7) | GoPMgr's own record of each tested release holds that release's limits | A worker cannot raise its own limits. The values still come from measuring MPXJ in G2 |
| Rollout state (G1-7) | A stage for each release: off, inspect only, or import. Off is the default | This follows the implementation plan, which enables inspection before import. GoPMgr's code sets the stage; there is no user setting |

**Not decided:** signed exports of a single document keep their earlier rule,
in which a refused audit entry does not stop the export.
