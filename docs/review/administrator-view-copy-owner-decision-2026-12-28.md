<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decision, 2026-12-28: how the administrator's view copies a project

**Status:** decided by the maintainer on 2026-12-28, from three rated options.
**Scope:** REL-56 in [STATUS](../STATUS.md#known-defects). It replaces how item 7
of [ADR-004](../design/ADR-004-administrator-access-to-user-data.md) copies a
project. What an administrator can see, and every other rule there, stays.

ADR-004 has the project's files copied one after the other, and expects the
integrity check to refuse a copy made while the owner was saving. A copy that
mixes two saved states can pass that check: with the owner saving all the time, 10
of 40 views were mixed and shown without a warning.

| Subject | Decision |
| --- | --- |
| The copy for the view | One snapshot of the project, taken by the database engine as for a clone. It is still checked before it is shown |

**What follows from it:**

- The owner's project is opened, but read-only, so it is never changed. As when the
  owner lists their projects, the engine can leave a `-shm` file and an empty `-wal`
  file beside it.
- A project that fails the check is damaged. The message says so and no longer
  advises to try again.
- A large project takes longer to open for viewing: 390 MiB took 8.6 s on the
  reference Mac instead of 2.9 s.

**The snapshot is a page copy.** When the options were offered, a clone was made
with SQLite's `VACUUM INTO`. That leaves out the indexes of an empty table, which can
be the only sign of a lost record, so the check would have passed such a project.
Both now use SQLite's backup function, which keeps them.

**Not chosen:** copying twice and comparing, which might never end while the owner
saves; and keeping the copy with a warning, which could still show wrong figures.
