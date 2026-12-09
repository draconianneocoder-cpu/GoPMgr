<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decisions, 2026-12-08: levelling-delay evidence

**Status:** decided by the maintainer on 2026-12-08.
**How:** the maintainer chose one option for each question from rated options.
The questions were first put before Microsoft's LevelingDelay element page
had been read. Once its example and its rule requiring a format were found,
they were put again with that evidence; these are the answers to the
corrected questions.
**Repository state when decided:** `main` at `850141e6` (PR 331).
**Context:** on 2026-11-30 G2 and G3 were deferred until PS-03's levelling-delay
import "has been checked against a file Microsoft Project saved"
([owner decisions, 2026-11-30](owner-decisions-2026-11-30.md)). No such file
with a task levelling delay could be found, and Microsoft Project was not
available to make one. The maintainer chose to weigh published references in
its place. This note records that evidence and the decisions. It does not
edit the 2026-11-30 record.

## Decisions

| Question | Chosen option | What it means |
| --- | --- | --- |
| The levelling-delay check | **Met, siding with MPXJ** | GoPMgr keeps reading `LevelingDelay` in tenths of elapsed minutes, as MPXJ does. The sources conflict on the unit (below); MPXJ, the documented `LinkLag` unit and a measurement in Project 2024 are taken to outweigh one documentation example. G2 and G3 are no longer deferred; authorizing them still needs its own decision |
| A delay with a missing, null (21, 53) or undocumented `LevelingDelayFormat` | **Keep skipping** | As before, such a delay is left out and counted in the import receipt, because Microsoft's reference says a delay requires a format. MPXJ reads one without. Only the code comment that called this MPXJ's behaviour was corrected |

## Evidence

| Point | Microsoft's reference | MPXJ | Other | GoPMgr |
| --- | --- | --- | --- | --- |
| Unit of `LevelingDelay` | The schema gives none. The element page's only example writes "a leveling delay of 3 days" as `<LevelingDelay>3</LevelingDelay>` with format 7, the display unit | Tenths of elapsed minutes, whatever the format | `LinkLag`, a duration integer in the same schema, is documented "in tenths of a minute". A third-party measurement through Project 2024's automation interface found levelling stores a two-day move as 2,880 minutes: elapsed time (docxy PR 1633; the interface, not an XML file) | Tenths of elapsed minutes (since 2026-11-23) |
| `LevelingDelayFormat` codes | 3–12, 19, 20, the estimated forms 35–44, 51, 52, and 21 and 53 for Null | Display unit only | — | The same codes; 21 and 53 count as no format |
| Delay without a format | "A LevelingDelay requires the LevelingDelayFormat to be specified" | Read, shown in hours | — | Skipped and counted |

Sources, read on 2026-12-08:

- Microsoft, [XML Schema for the Tasks Element](https://learn.microsoft.com/en-us/office-project/xml-data-interchange/xml-schema-for-the-tasks-element?view=project-client-2016),
  [LevelingDelay Element](https://learn.microsoft.com/en-us/office-project/xml-data-interchange/levelingdelay-element?view=project-client-2016)
  and [LevelingDelayFormat Element](https://learn.microsoft.com/en-us/office-project/xml-data-interchange/levelingdelayformat-element?view=project-client-2016)
  (last updated 2021-09-16).
- MPXJ (LGPL-2.1), `src/main/java/org/mpxj/mspdi/MSPDIReader.java`,
  `MSPDIWriter.java` and `DatatypeConverter.java` on its `master` branch
  (`MSPDIReader.java` last changed in `482e481b`). The reader's comment says
  the value is "represented in the MSPDI file in Elapsed 10ths of Minutes".
- [yeroo/docxy PR 1633](https://github.com/yeroo/docxy/pull/1633), section
  "Measured on Project 2024 (COM)".

## Limits

- No file Microsoft Project saved has confirmed the unit. MPXJ's test data
  holds 97 MSPDI files saved by real copies of Project 2007 to 2019; none has
  a non-zero task levelling delay (one has an assignment delay, which GoPMgr
  does not import). MPXJ's own tests check no levelling-delay value.
- MPXJ's reader was read, not run: running its converter here was refused by
  the session's permission check.
- If a file Microsoft Project saved shows a different unit, the 2026-11-23
  decision, this one and anything built on them are reopened.
