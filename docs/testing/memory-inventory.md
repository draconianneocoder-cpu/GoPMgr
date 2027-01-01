<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Memory inventory (MR-0)

**Status:** current. Inventory and baseline recorded 2026-12-26 at `eac1215b`.
The owner [set the numbers](../review/heavy-work-memory-owner-decision-2026-12-28.md) on
2026-12-28. MR-0 is not complete: owners and independent reviewers are not assigned,
and nothing was measured on an 8 GB computer.
The measurements, limits and method counts below describe that commit. Since
2026-12-28 Wails 3.2.0 writes an answer as JSON once, not twice, in a release
build ([evidence](wails-3-2-upgrade.md)); this was not measured. The
[findings](#findings) and the [current limits](../STATUS.md#limits-that-are-easy-to-confuse)
say what changed later.

This is the MR-0 inventory that the
[resource contract](../design/resource-resilience.md#work-sequence-and-delivery-gates)
asks for: every path in GoPMgr that can use much memory, what bounds it, what
it was measured to use, and what is missing. It sets no budget and changes no
behavior. The [acceptance contract](resource-resilience-assurance.md) keeps the
detailed record of each path that already has one.

## Summary

- Of the 217 methods the window can call, 102 are in one of 19 families of
  paths that can hold much memory or copy a whole project. The other 115
  [handle small records](#every-method).
- One path, the simulation, estimates its memory and is held to a limit
  before it loads anything. No other path does.
- Files that GoPMgr imports have size limits. Charts, documents, lists and the
  audit history have none of their own.
- Saving is the largest of the steps a user depends on: a schedule of 50,000
  tasks (10.8 MB) took up to 465 MB and 6.6 s to save on the minimum computer, and the
  schedule editors save after each pause of 0.3 s in editing. Exporting the
  audit evidence of that project after six saves took 1,367 MB.
- Memory grew about in line with the schedule, from 10,000 to 50,000 tasks. The
  copies of whole project files stayed under 10 MB at every size.
- Nothing stops heavy paths from running together, except two simulations, and
  an import with a capacity measurement. Since 2026-12-28 most of them
  [run one at a time](#what-can-run-together).
- A backup of a project larger than 1 GiB is reported as made and cannot be
  restored ([MI-1](#findings)). A project with a schedule of 10,000 tasks
  was larger than that after 64 saves.

## Paths

"Where" says which memory grows: the Go heap, C memory (SQLite and SQLCipher),
the web view, or only the disk. A chart is one JSON text, so a chart path
grows with the size of that text.

The table is as of 2026-12-26. Since then the large tasks of P3 to P10 [take turns](#what-can-run-together),
imports included, and since 2026-12-29 each is refused if it is [estimated to need more than its
share](resource-resilience-assurance.md#the-memory-share-for-every-large-task-mr-1). This does not
hold for the timeline, reports of one document and opening a chart.
Since 2027-01-01 the form in Project Settings that edits a copied chart also keeps the text it loaded,
to tell whether it was changed, as the chart editors do. That is one more copy of it in the web view.

| Path | What it holds at once | Where | Bound on input | Limit, turn or stop |
| --- | --- | --- | --- | --- |
| P1 Chart read: open, list, lay out, compare | The chart's text and the decoded chart; for a layout also the scheduled tasks and the laid-out document; then the answer as JSON, encoded twice. | Go, C, web view | None | None |
| P2 Chart write: save, baseline, scenario | The new text, the stored one, the scheduled tasks while a schedule is checked, and both texts again as JSON for the audit entry, which is hashed | Go, C | 64 MiB for one call from the window (Wails); none in GoPMgr | One write at a time; another waits at most 30 s |
| P3 Levelling and histogram | The schedule two or three times; for a histogram a demand and a capacity value for each resource and day | Go, web view | None ([KRN-05](resource-resilience-assurance.md#krn-05-resource-histogram-baseline)) | None |
| P4 Schedule audit | The schedule and every saved baseline of it | Go | None | Stops when the call is cancelled |
| P5 Timeline and calendar file | Every chart of the project, then a full layout of each CPM and Gantt chart in turn | Go, C | None | None |
| P6 Simulation | The schedule, at most 16 MiB of samples, and a copy of the tasks for each worker | Go | 100,000 runs, 128 workers | [Estimated and limited](resource-resilience-assurance.md#monte-carlo-memory-limit-mr-1-pilot-second-part-2026-12-26) before loading; one at a time; can be stopped |
| P7 Schedule import (MSPDI) | The file, the parsed schedule, the chart, its scheduled tasks and the save | Go, C | 64 MiB; 100,000 tasks unless the user raises it; links and assignments follow | Not while the capacity measurement runs; several imports may run together |
| P8 Tabular import | The rows, then the answer as JSON | Go, web view | 10,000 rows, 1,000,000 cells, 64 MiB of text, 16 MiB for one record; limits on Parquet metadata | Stops when the window closes |
| P9 Schedule export (PDF, DOCX, ODT, CSV, HTML, XML) | The schedule and the whole file | Go | None | None |
| P10 Reports, documents and signing | Every section and linked chart; the PDF, then a new copy for each of the PDF/A and signature steps | Go | None on sections; certificate 16 MiB; time-stamp answer 1 MiB | None. A report cannot be stopped |
| P11 Audit history | Checking reads one entry at a time. The evidence export holds every entry, the same entries as records, and the whole file | Go | None | None |
| P12 Whole project file: open, check, back up, restore, repair, clone, encrypt, delete | Streamed in small blocks | Disk, up to three copies of the project | Restore: 1 GiB for a project, 34 entries. Backup: none ([MI-1](#findings)) | None |
| P13 Every project: portfolio, project lists | One project at a time; the portfolio decodes its schedule | Go, C | None on projects | None |
| P14 Whole-project lists: documents, costs, work items, deployments | Every row; for the timeline and one document, its whole content; then the answer as JSON | Go, C, web view | None on rows | None |
| P15 Attachments | One file, twice while it is written | Go, C | 10 MiB a file, 10 for each entry, 200 MiB a project | None |
| P16 Password work: sign in, change password, recovery codes | 64 MiB for each key derived, one after another | Go | Fixed, but a stored value is trusted ([MI-6](#findings)) | None |
| P17 Fonts | One face; an export loads the faces it uses | Go | 64 MiB a file | None |
| P18 Update download | Streamed | Disk | 500 MiB; manifest 64 KiB | Checksum before use |
| P19 Problem report | The whole log of the day | Go | None ([MI-7](#findings)) | None |
| N1 Web view screens | The chart as text, as objects, as page elements and as a canvas | Web view | None. Tables show pages of rows; a large histogram draws the chosen resources | None |
| N2 Database engine | A cache of about 2 MB for each connection; temporary tables stay in memory | C | No limit on connections; two stay open when idle | None |
| N3 Plugin workers | A worker is its own process. No product code starts one yet | Other process | 4 MiB for one message; memory and scratch limits for each release, checked at intervals | [Worker records](resource-resilience-assurance.md#worker-memory-limit-tpt-013-2026-12-21) |

## Measurements

Each cell gives the highest Go heap and the growth of the whole process, in
MB (10⁶ bytes), above the level just before the step. The process is the
physical footprint on the Mac and the resident set on Ubuntu, which leaves out
the web view. The time is for 50,000 tasks. Every figure is the highest of at
least two runs, each in a new process. "Save a chart" includes the copies that
Wails v3.1.0 makes of the request and the answer; a save of 100,000 tasks, tried
on Ubuntu only, took 677 / 919 MB and 14.2 s.

| Path | Mac, 10,000 | Mac, 50,000 | Mac time | Ubuntu, 10,000 | Ubuntu, 50,000 | Ubuntu time |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Open one chart | 12 / 11 | 50 / 59 | 0.1 s | 12 / 10 | 50 / 61 | 0.3 s |
| List the charts (one in the project) | 10 / 19 | 50 / 101 | 0.1 s | 12 / 12 | 50 / 61 | 0.3 s |
| Lay out a chart | 41 / 45 | 211 / 276 | 1.1 s | 40 / 50 | 221 / 260 | 2.9 s |
| Save a chart | 64 / 87 | 329 / 409 | 2.1 s | 58 / 95 | 314 / 465 | 6.6 s |
| Save a baseline | 41 / 74 | 196 / 337 | 0.9 s | 48 / 64 | 238 / 313 | 4.0 s |
| Level resources | 65 / 103 | 295 / 483 | 2.3 s | 62 / 87 | 275 / 419 | 7.4 s |
| Make a histogram | 38 / 59 | 116 / 131 | 0.4 s | 43 / 52 | 116 / 130 | 2.2 s |
| Audit a schedule | 56 / 67 | 306 / 357 | 0.5 s | 58 / 68 | 312 / 347 | 1.5 s |
| Build the timeline | 46 / 69 | 258 / 346 | 1.1 s | 46 / 50 | 236 / 239 | 3.1 s |
| Portfolio of one project | 22 / 35 | 115 / 173 | 0.3 s | 22 / 26 | 90 / 103 | 0.8 s |
| Schedule as PDF | 48 / 66 | 211 / 256 | 0.8 s | 50 / 52 | 189 / 194 | 2.4 s |
| Schedule as DOCX | 27 / 43 | 116 / 174 | 0.3 s | 28 / 33 | 116 / 127 | 1.0 s |
| Schedule as ODT | 70 / 90 | 278 / 415 | 0.4 s | 70 / 80 | 324 / 366 | 1.4 s |
| Schedule as CSV | 21 / 31 | 116 / 175 | 0.3 s | 22 / 24 | 90 / 106 | 1.0 s |
| Schedule as HTML | 26 / 38 | 116 / 183 | 0.3 s | 22 / 27 | 116 / 133 | 0.9 s |
| Schedule as XML | 32 / 54 | 178 / 323 | 0.5 s | 34 / 49 | 178 / 245 | 1.6 s |
| Report with a schedule document | 52 / 64 | 224 / 267 | 1.6 s | 52 / 68 | 200 / 248 | 4.6 s |
| Report with an audit section | 80 / 90 | 406 / 468 | 2.0 s | 90 / 86 | 368 / 422 | 6.3 s |
| The same report, signed | 81 / 93 | 374 / 438 | 2.1 s | 86 / 93 | 406 / 461 | 6.3 s |
| Check the audit history | 43 / 57 | 208 / 275 | 1.4 s | 49 / 75 | 207 / 316 | 3.3 s |
| Export the audit evidence | 197 / 227 | 1097 / 1300 | 3.0 s | 219 / 249 | 1097 / 1367 | 7.9 s |
| Open a project | 0 / 3 | 0 / 3 | 0.3 s | 0 / 4 | 0 / 4 | 0.6 s |
| Check the project file | 0 / 0 | 0 / 0 | 1.2 s | 0 / 1 | 0 / 1 | 2.0 s |
| Back up | 1 / 4 | 1 / 4 | 3.7 s | 1 / 3 | 1 / 3 | 9.0 s |
| Restore | 0 / 0 | 0 / 0 | 0.2 s | 0 / 0 | 0 / 0 | 2.2 s |
| Clone | 0 / 3 | 0 / 3 | 2.7 s | 0 / 4 | 0 / 4 | 6.1 s |
| Copy for a repair | 0 / 3 | 0 / 3 | 2.4 s | 0 / 3 | 0 / 2 | 5.5 s |
| Encrypt | 1 / 5 | 1 / 4 | 3.3 s | 1 / 6 | 1 / 6 | 15.3 s |

Steps whose size does not come from the schedule, as heap / process:

| Path | Mac | Ubuntu |
| --- | ---: | ---: |
| Sign in | 134 / 134 | 134 / 133 |
| Make ten recovery codes | 134 / 198 | 134 / 135 |
| Import a generated schedule of 50,000 tasks (23 MB of XML) | 232 / 345 | 240 / 310 |
| Attach a file of 10 MiB | 0 / 21 | 0 / 21 |
| Export ten attachments of 10 MiB | 64 / 64 | 64 / 96 |

Figures for the simulation, the tabular import, the histogram in the web view
and the import by size are in the [acceptance contract](resource-resilience-assurance.md#slice-records)
and the [import record](mspdi-import-limits.md).

**How it was measured.** Fixture cohort S0-v2 (the approved cohort 1), 2.1 MB
at 10,000 tasks and 10.8 MB at 50,000, as the only chart of an encrypted
project that had saved it six times, with a project start date and one schedule
document. It had no baseline, so opening and auditing a schedule cost more in a
project that has them. The steps called the methods of `App` in a test program
built from `eac1215b` with Go 1.27.5. The answers of opening, listing, laying
out, levelling, the histogram and the timeline were also encoded twice, as
Wails does; for a save the whole call was imitated, from the parts of the
request to the encoded answer. Other steps leave the call out. The import and
the attachment began with their file in memory. Mac: Apple M4, 32 GB, macOS 27.
Ubuntu: the 4-processor, 30 GB computer that DEC-HARDWARE names as the minimum,
Ubuntu 26.04. The Go heap was sampled every millisecond and the process about
every 5 ms, so a shorter peak can be missed. On the Mac, the system often still
counted the 64 MB that signing in had used and given back. Readings that began
at more than 62 MB (95 MB for saves) were discarded, because the growth after
such a start is too small. The program is not in the repository.

**Since then:** hashing an audit event no longer copies it. At 50,000 tasks, checking
the audit history now takes up to 52 MB on the Mac and 169 MB on Ubuntu, and
a save took up to 382 MB on Ubuntu. On the Mac a save did not change measurably. [Figures](resource-resilience-assurance.md#audit-event-hashing-mr-0).
A save also no longer lays the schedule out, decodes it for the audit history or
reads it back. It took up to 319 MB on the Mac and 325 MB on Ubuntu, 1.1 s and 3.9 s
without Wails' copies. An import of 50,000 tasks took up to 261 MB on Ubuntu. [Figures](resource-resilience-assurance.md#a-lighter-chart-save-mr-0).
On 2026-12-29 every large task was measured again on twelve shapes of schedule, and the
preview of splitting, the calendar export and the check of a report for the first time.
Levelling 50,000 tasks now takes up to 306 MB on the Mac and 302 MB on Ubuntu. [Figures](resource-resilience-assurance.md#the-memory-share-for-every-large-task-mr-1).

**Not measured:** the web view, except the [histogram](resource-resilience-assurance.md#krn-05-resource-histogram-baseline)
and the [schedule](resource-resilience-assurance.md#finding-a-drawings-items-by-id-mi-9-mi-10)
and [other diagram](resource-resilience-assurance.md#the-diagram-editors-that-build-everything-mi-10) editors;
Windows; several charts, long histories or several heavy steps at once; 100,000
tasks, except saving; an 8 GB computer.

## What can run together

The window may call any method while another runs, and each call has its own
goroutine. Only these wait or refuse:

- two simulations: the second waits;
- a schedule import and the capacity measurement: the later one is refused;
- two writes to one project: the second waits up to 30 s (5 s until
  2026-12-28), then fails with "database is locked" ([MI-8](#findings));
- one editor's automatic saves: the next one waits for the last.

So a report, a layout, an import and a simulation can hold their memory at the
same time, and the simulation's limit does not count the others. A second copy
of GoPMgr counts nothing of the first.

Since 2026-12-28 the large tasks of P3 to P10 [run one at a
time](resource-resilience-assurance.md#one-large-task-at-a-time-mi-5): a simulation, its
report, an import, the import measurement, levelling, the preview of splitting, a
histogram, a schedule audit, a schedule or calendar export, and a combined report. The
others in this inventory still run beside them, and so does a second copy of GoPMgr.
Since 2026-12-29 each of them is also [refused](resource-resilience-assurance.md#the-memory-share-for-every-large-task-mr-1) before
it loads anything if it is estimated to need more than its share of memory.

## What is kept, and when

| State | What it means today |
| --- | --- |
| Edited | Only in the window's memory. Nothing is written to disk as a draft. The schedule and statistics editors save about 0.3 s after an edit. Other editors save every 60 s by default, and 0 turns that off, so a crash can lose the edits since the last save that finished |
| Waiting | A large task waiting for its turn is in memory only and is lost when GoPMgr closes. Until 2026-12-28 only simulations waited |
| Saved | The save returned, and the data and its audit entry were committed together. It survives a crash of GoPMgr. After a power loss, the project file is whole but the last commits can be missing, except audit entries for signed files, which reach the disk first |
| Issued | Reports and exports are written to a temporary file, synced and then named, so a file under its final name is whole |

No memory failure has been tried in any of these states.

## The four requirements of MR-0

| ID | State |
| --- | --- |
| MEM-01 Capacity and profile | Scoped, not met. The computer's memory is read on macOS, Linux and, since 2026-12-29, [Windows](resource-resilience-assurance.md#the-memory-of-a-windows-computer-is-read-mem-01) (`internal/sysmem`), and what is free on Linux and Windows. Since 2026-12-29 so is [a limit set for GoPMgr on Linux](resource-resilience-assurance.md#a-memory-limit-set-for-gopmgr-counts-mem-01), as in a container. [Open copies of GoPMgr take turns](resource-resilience-assurance.md#open-copies-of-gopmgr-take-turns-mem-01) with large tasks since the same day. DEC-HARDWARE names an 8 GB laptop as the minimum and a 30 GB computer to measure it on, so no figure here comes from 8 GB |
| MEM-02 Budgets under one limit | Scoped, not met. The paths and their costs are above. One share for all large tasks is decided. Since 2026-12-28 they take turns, and since 2026-12-29 each is held to the share. Paths outside the turn have no budget |
| MEM-09 States and drafts | Scoped: the table above. There is no draft on disk and no durable queue. Both need MR-3 decisions |
| MEM-12 Independent qualification | Not started. The author made these measurements. No MEM-T case was run |

Owners and independent reviewers are not assigned. Until they are, the contract
keeps MR-0 open. The numbers below were approved on 2026-12-28.

## Findings

| ID | Finding | Severity | State |
| --- | --- | --- | --- |
| MI-1 | A backup is written and reported as made whatever the project's size, but restore refuses a project larger than 1 GiB. Every save of a chart adds the chart's text to the audit history twice, and the schedule editors save after each pause in editing. 10,000 tasks with notes and three links each (7.4 MB) added about 17 MB for each save, and the project was 1,101 MB after 64 saves. At that rate 1,000 such tasks would pass 1 GiB after about 640 edits. The backup took 25 s and reported success; its restore failed with "exceeds its size limit". The file inside the backup is whole | High | Fixed 2026-12-28 (PROJ-07 in [STATUS](../STATUS.md#known-defects)) |
| MI-2 | The audit evidence export holds the whole history about eight times over. A project near 1 GiB would need several gigabytes, so the export can fail for the project that needs it | Medium | Fixed 2026-12-28: the export is [streamed](resource-resilience-assurance.md#streamed-audit-repair-evidence-mi-2) |
| MI-3 | The Dashboard, the chart picker and the report composer load the whole text of every chart to show titles. Opening a schedule loads every saved baseline to count them, and so does the schedule audit | Medium | Fixed 2026-12-28: these screens read [titles](resource-resilience-assurance.md#metadata-only-chart-lists-mi-3) and [baseline names](resource-resilience-assurance.md#scoped-baseline-reads-mi-3) only |
| MI-4 | A chart has no size limit of its own, and one call from the window may carry at most 64 MiB (Wails). By calculation a schedule passes that between about 80,000 tasks with notes and three links each and 270,000 plain ones. It could then be opened but not saved from its editor. An import may bring 100,000 tasks, or more if the user raises the limit | Medium | Partly fixed 2026-12-29: an import, a histogram and levelling [refuse to store such a chart](resource-resilience-assurance.md#imports-histograms-and-levelling-keep-a-chart-small-enough-to-save-mi-4). Open for charts that are larger already. A scenario copy's save also sent the baseline; since the same day it [takes what its chart takes](resource-resilience-assurance.md#scenario-copies-take-what-their-chart-takes-mi-4-mi-13). Native windows reproduced the mismatch with 10,000 quote-heavy task names. Task count alone cannot predict encoded size. [Evidence and limits](resource-resilience-assurance.md#mi-4-import-to-save-boundary-2026-12-27). |
| MI-5 | Heavy paths do not count each other ([above](#what-can-run-together)) | Medium | Fixed 2026-12-28 for the large tasks, which [run one at a time](resource-resilience-assurance.md#one-large-task-at-a-time-mi-5). Since 2026-12-29 [open copies of GoPMgr take turns](resource-resilience-assurance.md#open-copies-of-gopmgr-take-turns-mem-01) too. Paths outside the turn are not counted |
| MI-6 | Signing in uses the memory setting stored with the password's hash and does not check that it is reasonable. A damaged or altered account file could ask for up to 4 TiB | Low | Fixed 2026-12-28: a hash that asks for more than GoPMgr has ever written is [refused before any work](resource-resilience-assurance.md#password-settings-mi-6) |
| MI-7 | The problem report read the whole daily log to show its last 200 lines | Low | Fixed 2026-12-28: the report reads only the [end of the log](resource-resilience-assurance.md#mi-7-problem-report-log-tail) |
| MI-8 | A save waits at most 5 s for another one, then fails. On the minimum computer a save kept the project locked for 0.5 s at 10,000 tasks, 2.1 s at 50,000 and 4.0 s at 100,000 (21.6 MB), so one of more than about 26 MB would make another save fail | Medium | Fixed 2026-12-28: the failure was reproduced with a chart of 41.8 MB, and a save now [waits up to 30 s](resource-resilience-assurance.md#waiting-for-another-save-mi-8) |
| MI-9 | Opening a schedule in the CPM editor uses much memory in the web view: 343 MB with 1,000 tasks, 825 MB with 2,000, and more than 12 GB with 10,000, where the diagram was still not drawn after about 45 s. One run each on the reference computer (macOS 27), with the app slowed on purpose, so the time is not a normal one | High | Reduced 2026-12-28, still open. Each link of the diagram searched the whole list of tasks, and the window then remembered every task that each link had passed. Items are now [found by ID](resource-resilience-assurance.md#finding-a-drawings-items-by-id-mi-9-mi-10): in the app, 2,000 tasks take 271 MB and 10,000 take 1,081 MB, drawn within 10 s. The diagram now also holds [only the part in and near the window](resource-resilience-assurance.md#drawing-the-visible-part-of-a-diagram-mi-9): 10,000 tasks take 250–344 MB in the app. 50,000 tasks still took 1,817 MiB in a measuring page, and the memory that an open chart may use has no agreed limit |
| MI-10 | The Gantt, activity, cause and effect, WBS and workflow editors searched in the same way. Opening 2,000 tasks in the Gantt editor took 1,742–2,357 MiB in a measuring page | High | Reduced 2026-12-28 with MI-9, still open: 597–621 MiB for 2,000 tasks. 10,000 still took 2,252–2,317 MiB, because the Gantt editor built every table row, link and bar. Since 2026-12-29 it builds [the visible ones](resource-resilience-assurance.md#drawing-the-visible-part-of-the-gantt-editor-mi-10): 395–402 MiB. The other four and the fishbone editor [stay as they are](resource-resilience-assurance.md#the-diagram-editors-that-build-everything-mi-10): 113–134 MiB to open 1,000 items, and what scrolling adds depends little on the items |
| MI-11 | A resource histogram keeps a value for every resource on every day. 50,000 tasks on 5,000 resources over 13,409 days made 270 MB of text and took 3.6 GB on the Mac and 4.2 GB on Ubuntu. A chart that large could not be opened or saved from its editor either (MI-4) | Medium | Reduced 2026-12-29: it is [refused](resource-resilience-assurance.md#the-memory-share-for-every-large-task-mr-1) before the values are built if they do not fit in the share. Since the same day a histogram too large for its editor to save is refused on every computer (MI-4) |
| MI-12 | Finding overbooked resources keeps a record for each overbooked day. 4,000 tasks of 3,000 days each took up to 2.7 GB in an audit, 2.9 GB in the preview of splitting and 2.8 GB in the calendar export. Opening such a chart does the same work | Low | **Fixed 2026-12-29**: [the days are not kept](resource-resilience-assurance.md#overbooked-days-are-not-kept-mi-12). The same chart takes 12 MB to open on the Mac |
| MI-13 | The Dashboard and the report composer load the text of every document to show titles. The administrator's view of a project loads every chart to show the schedules, and every document's text to list titles | Low | Fixed 2026-12-29, also for the scenario copies in Project Settings: [they read what they show](resource-resilience-assurance.md#document-lists-and-the-administrators-view-mi-13-2026-12-29) |

The growth behind MI-1 is known: [ADR-011](../design/ADR-011-normalized-schedule-store.md)
plans compact audit entries, which wait for DEC-AUDIT.

## Decisions that MR-0 needs

None of these is made here. The owner [made all five](../review/heavy-work-memory-owner-decision-2026-12-28.md)
on 2026-12-28: 8 GB, 25%, one at a time, 1 GB, and what one save can send today.
The list says what was asked.

1. **The computer to protect.** DEC-HARDWARE says about 8 GB. Confirm it, and
   name one to measure on.
2. **The share for heavy work.** The simulation may use 25% of installed memory
   ([decision](../review/simulation-memory-owner-decision-2026-12-26.md)). That
   sets nothing for other work.
3. **How heavy work shares it:** one at a time, or several within one total.
4. **The reserve for saving.** A save of 50,000 tasks took 465 MB on the minimum
   computer, and one of 100,000 tasks 919 MB; its size follows the largest chart GoPMgr promises to save.
   Since 2026-12-28 they take up to 325 MB and 577 MB.
5. **The largest chart** GoPMgr accepts, so that whatever opens can be saved.

## Every method

The 99 methods in a family:

- **P1 Chart read:** `GetChart`, `LayoutChart`,
  `CompareScheduleBaseline`, `ComputeScheduleEVM`,
  `ListScenarioCharts`, `GetScenarioChart`, `CompareScenarioChart`,
  `PreviewSplitLeveling`.
- **P2 Chart write:** `SaveChart`, `DeleteChart`, `SetScheduleBaseline`,
  `DeleteScheduleBaseline`, `SaveScenarioChart`, `BranchScenarioChart`,
  `PromoteScenarioChartToBaseline`, `DeleteScenario`,
  `SyncRiskRegisterToMatrix`.
- **P3 Levelling and histogram:** `LevelChartResources`, `GenerateResourceHistogram`.
- **P4 Schedule audit:** `AuditSchedule`.
- **P5 Timeline:** `BuildTimeline`, `MoveTimelineEntry`, `ExportProjectICS`.
- **P6 Simulation:** `RunChartMonteCarlo`, `ExportChartMonteCarloRiskReport`, `StopSimulations`.
- **P7 Schedule import:** `ImportMSPDIChartWithOptions`, `MeasureImportCapacity`.
- **P8 Tabular import:** `ImportDatasetForAnalysis`.
- **P9 Schedule export:** `ExportScheduleReportCSV`,
  `ExportScheduleReportDOCX`, `ExportScheduleReportHTML`,
  `ExportScheduleReportMSPDI`, `ExportScheduleReportODT`,
  `ExportScheduleReportPDF`.
- **P10 Reports and signing:** `PreflightCombinedReport`,
  `ExportCombinedReport`, `ExportCombinedReportGnuPG`,
  `ExportCombinedReportSigned`, `ExportCombinedReportWithOptions`,
  `ExportDocumentDOCX`, `ExportDocumentODT`, `ExportDocumentPDF`,
  `ExportDocumentPDFGnuPG`, `ExportDocumentPDFSigned`,
  `ExportFinancialReportPDF`, `SigmaExportProjectReport`,
  `SaveRecoverySheetPDF`, `AdminPrintEscrowRecoveryCode`.
- **P11 Audit history:** `ExportAuditRepairEvidence`, `ExportAuditVerificationReport`.
- **P12 Whole project file:** `OpenProject`, `CheckOpenProject`,
  `CreateProject`, `CreateProjectFromLaunchpad`, `CloneProject`,
  `DeleteProject`, `EncryptProjectAtRest`, `RepairAndSwap`, `SecureArchive`,
  `RestoreProjectArchive`, `AdminViewUserProject`.
- **P13 Every project:** `RunPortfolioAnalytics`, `ProjectsOverview`,
  `ListProjects`, `AdminListUserProjects`.
- **P14 Whole-project lists:** `ListCostEntries`, `SearchCostEntries`,
  `AggregateCostEntryQuantities`, `ComputeBudget`, `ComputeCostSummary`,
  `ComputeCostClassificationSummary`, `ApproveCostBaseline`,
  `AdminViewSchedule`, `AdminViewCosts`, `AdminViewDocuments`, `ListWorkItems`,
  `ListDeployments`, `ComputeDORA`, `GetDocument`, `SaveDocument`,
  `NewDocument`, `DeleteDocument`.
- **P15 Attachments:** `AttachCostEntryFile`, `ExportCostEntryAttachmentsZip`.
- **P16 Password work:** `Login`, `CreateAccount`, `ChangePassword`,
  `CompleteFirstSignIn`, `ResetWithRecoveryCode`, `IssueRecoveryCodes`,
  `PrepareRecoveryCodes`.
- **P17 Fonts and certificate files:** `ImportFont`, `ListFonts`,
  `ChooseCertFile`, `ChooseTSARootCertFile`.
- **P18 Update download:** `DownloadAndInstallUpdate`, `CheckLatestVersion`.
- **P19 Diagnostics:** `GenerateBugReport`.

The other 120, which read or write small records, one setting or a fixed list.
Some return rows without a limit on their number, such as sprints, stakeholders or accounts; each row is short:

- `app.go`: `CompleteNativeClose`, `EnableNativeCloseGuard`.
- `app_access_notice.go`: `AcknowledgeDataAccessNotices`,
  `MyDataAccessHistory`, `MyDataAccessNotices`.
- `app_admin_access.go`: `AdminOpenUserData`, `AdminStopUserData`.
- `app_agile.go`: `AgileEnabled`, `DeleteColumn`, `DeleteDeployment`,
  `DeleteSprint`, `DeleteWorkItem`, `EnsureDefaultBoard`, `GetWorkItem`,
  `ListSprints`, `MoveWorkItem`, `SaveColumn`, `SaveDeployment`, `SaveSprint`,
  `SaveWorkItem`, `SetAgileEnabled`, `WIPCounts`.
- `app_catalog.go`: `ListCatalogItems`, `ListCatalogVendors`,
  `SaveCatalogItem`, `SaveCatalogVendor`.
- `app_charts.go`: `CountScheduleBaselines`, `ListChartKinds`,
  `ListChartSummaries`, `ListScheduleBaselineSummaries`.
- `app_cost_control.go`: `ListCostBaselines`, `ListCostReserves`,
  `ListCostTypes`, `SaveCostEntry`, `SaveCostReserve`.
- `app_cost_control_attachments.go`: `ListCostEntryAttachments`.
- `app_documents.go`: `DismissOpenProjectCheck`, `ListDocumentKinds`,
  `ListDocumentSummaries`, `ListReportProfiles`.
- `app_fonts.go`: `GetDefaultFont`, `SetDefaultFont`.
- `app_foundation.go`: `DeleteResourceCalendar`, `DeleteStakeholder`,
  `GetScenario`, `LaunchpadEvaluate`, `ListCalendarPolicies`, `ListHolidays`,
  `ListResourceCalendars`, `ListScenarios`, `ListStakeholders`,
  `QuitToInstallUpdate`, `SaveResourceCalendar`, `SaveScenario`,
  `SaveStakeholder`.
- `heavy_queue.go`: `StopWaitingWork`.
- `app_import_limits.go`: `GetImportLimits`, `ResetImportLimits`, `SetImportTaskLimit`.
- `app_plaintext_copy.go`: `DeletePlaintextCopy`, `PlaintextCopyPath`.
- `app_projects.go`: `CloseProject`, `GetAppInfo`, `GetProjectMeta`,
  `IsProjectEncrypted`, `ListProjectDeletions`, `OpenLogsFolder`,
  `ResetAppSettings`, `SaveAppSettings`, `UpdateProjectMeta`.
- `app_recovery_codes_clipboard.go`: `CopyRecoveryCodes`.
- `app_recovery_codes_file.go`: `SaveRecoveryCodesFile`.
- `app_session.go`: `AcceptEncryptionWithoutRecoveryCodes`, `AccountSetup`,
  `AdminListAccountEvents`, `AdminListUsers`, `AdminPurgeUser`,
  `AdminSetUserDisabled`, `AdminSetUserRole`, `BecomeAdmin`,
  `ConfirmRecoveryCodes`, `CurrentUser`, `DiscardRecoveryCodes`, `HasAnyAdmin`,
  `Logout`, `RecoveryCodeStatus`.
- `app_settings.go`: `GetSettings`, `ResetProjectSettings`, `SaveSettings`.
- `app_sigma.go`: `SigmaAdvancePhase`, `SigmaCalculateCapability`,
  `SigmaCalculateDescriptive`, `SigmaCalculatePareto`, `SigmaCheckReadiness`,
  `SigmaCreateProject`, `SigmaGetCharter`, `SigmaGetControlPlan`,
  `SigmaGetFishbone`, `SigmaGetProject`, `SigmaGetSIPOC`, `SigmaGetSolutions`,
  `SigmaGetToolStatus`, `SigmaGetVoC`, `SigmaListProjects`, `SigmaSaveCharter`,
  `SigmaSaveControlPlan`, `SigmaSaveFishbone`, `SigmaSaveSIPOC`,
  `SigmaSaveSolutions`, `SigmaSaveVoC`.
- `app_super_admin.go`: `AdminConfirmEscrowRecoveryCode`,
  `AdminCreateEscrowRecoveryCode`, `AdminCreateNewEscrowKey`,
  `AdminHandOverSuper`, `AdminPrinters`, `AdminRecoverEscrowKey`,
  `AdminReplaceEscrowKey`, `AdminRoles`, `AdminSetStandby`,
  `AdminTakeOverSuper`.
