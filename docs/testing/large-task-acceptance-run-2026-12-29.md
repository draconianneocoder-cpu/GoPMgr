<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Large tasks in the built application, 2026-12-29

A run of the memory limits, refusals and waiting notices of MR-1 in the application as
built, against the [acceptance contract](resource-resilience-assurance.md). The expected
result of each case was worked out from the published table and rules before the run.

**No MEM-T case passes as a whole.** Each result is for the profile and path named here.
There was no independent human review.

## Where

- **Ubuntu:** 26.04 amd64, 32 GB, X11 without a screen (Xvfb), WebKitGTK 2.52.6. The
  application and its web view ran in a control group without swap. A script read and
  pressed the controls through the accessibility interface and took pictures.
- **macOS:** 27.3.1 arm64, 34 GB, in the project's isolation profile.
- **Windows:** NOT RUN.

Throwaway data and a test account. Defects found on the way were fixed and the affected
cases run again, so the builds go from `fa3b6447` to `c6c4f105`. They differ only in the
frontend; the Go code is the same.

## Results on Ubuntu

| Case | Result |
| --- | --- |
| A1. Each kind of large task with a 1 GiB limit, four projects (MEM-T01, T03, T04, T11) | **PASS** for the tasks in the next table: each ran or was refused as worked out. The highest use of the group was 449 MB and nothing was stopped for lack of memory. In the three projects with refusals the project files were the same, byte for byte, after all of them |
| A2. The limit changes while GoPMgr is open (T01) | **PASS**: a histogram of 120 MB was refused at 1 GiB, made at 8 GiB and refused again at 1 GiB, without a restart |
| A3. Another program takes the memory (T01, T05) | **PASS**: in a shared group of 3 GiB the histogram was made; refused, with "of what is free now", while another program held 2 GB; and made again when that had ended |
| A4. The system's memory figures cannot be read (T01) | **BLOCKED**: they can be hidden only in a sandbox, and the web view cannot start its own sandbox inside one. Unit tests cover the rule |
| A5. Two copies on one data folder (T01, T03) | **PASS**: while one simulated, the other waited for its audit, and said so. The lock was read about every millisecond: the two never held it together, and the second took it 51 ms after the first gave it back |
| A6. Editing while a task waits (T05) | **PASS**: a task was added and saved in the waiting copy. That copy was then killed, and a new one showed the task |
| A7. Ending (T04, T07) | **PASS**: **Stop waiting** gave the reason and left the other copy at work. A copy that waited closed 0.2 s after Quit, and one at work 0.3 s after. When the copy at work was killed, the audit that waited ran 0.1 s later. No process of a closed copy and no held lock was left |
| A8. The limit does not change the result (T12) | **PASS** for levelling 300 tasks: the exported schedules with a 1 GiB limit and without one are the same, except for the time of the export |
| A9. Growth against the estimate (T02) | Seen, no verdict, because no margin is agreed. The Go process grew most for the histogram: 70 MB of an estimated 120, and 349 of 503. Splitting, the audit and levelling grew by 1 to 74 MB, estimated at 162 to 441. It can reuse memory from earlier work, so these figures are too low as a measure of need |

In A5 to A7 the copy at work was paused as soon as it held the lock, because its task
takes only 40 ms.

| Task at 1 GiB (268 MB allowed, 64 MB of what is free) | 300 tasks | 400 tasks × 15,000 days | 1,000 tasks × 17,000 days | 300 tasks and 10 MB of text |
| --- | --- | --- | --- | --- |
| Levelling, splitting | ran | refused, free | refused, allowed | refused, free |
| Audit | ran | refused, free | refused, allowed | ran |
| Histogram | ran | refused, free | refused, allowed | refused, free |
| Simulation | ran | ran | ran | refused, free |
| Risk report | ran | ran | ran | not reached |
| Schedule as ODT and XML, calendar | ran | ran | ran | refused, free |
| Check, linked schedule | ran | ran | ran | ran |
| Report, linked schedule | ran | ran | refused, free | refused, free |
| Check, with an audit | ran | refused, free | refused, allowed | refused, free |
| Report, with an audit | ran | refused, allowed | refused, allowed | refused, allowed |

"Free" and "allowed" are the two reasons a refusal can give. The other four formats of
the schedule were tried with the last project only, and refused. An import of 2,000 tasks
ran, 30,000 were refused (free) and 95,000 refused (allowed). A data file of 5,000 rows
ran and one of 100,000 was refused (free).

## Results on macOS

The tool that drives the window reaches only the first of two open copies, so a second
one could not be driven: A5 is **BLOCKED** there. A6 is NOT RUN. With one copy:

- While GoPMgr measured imports, a script that asked for the same lock got it only when
  the measurement had finished.
- While the script held the lock, a second measurement waited, in the panel and in the
  notice. **Stop waiting** gave the reason in the panel. The end of the page could be
  scrolled clear of the notice.
- Quit closed the copy that waited; its process was gone at the next look, 4 s later. There
  was no crash report, and the database had been closed: its write-ahead files were gone. On
  macOS the log [never says that GoPMgr ended](wails-3-2-upgrade.md).

Refusals are NOT RUN: with 34 GB they would need very large projects.

## Defects found

| ID | What | Found by |
| --- | --- | --- |
| REL-63 | Refusals went after 4 s or were not announced; panels said that a waiting task ran | A1, and the look at the notice before this run |
| REL-64 | The findings of a report check were never shown when two were of one kind | A1 |
| REL-65 | A schedule with two links between the same two tasks showed no diagram | A suspicion from REL-64, then an import in the application |

Each was reproduced in a test that failed before the change; [STATUS](../STATUS.md) says
what changed. After the changes the notice was looked at in the CPM and Gantt editors and
in App Settings, in a window of 800 × 600: the diagram and the settings page scroll clear
of it. In the editors it makes the page itself scroll by its own height while it shows, so
the bar can leave the window until one scrolls back. No test covers this layout, because
the test environment draws none.

## Not run

Windows; refusals in the Gantt editor and in the text of a scenario's copy; a measurement
of imports at 1 GiB; a chart too large to save (MI-4); screen readers; the cases for
workers and stored jobs (MEM-T06, T08, T09) and MEM-T10.
