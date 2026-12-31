<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Resource resilience acceptance contract

**Status:** Test specifications, 2026-11-14. No case below has passed
as a whole. A [run in the built application](large-task-acceptance-run-2026-12-29.md) on
2026-12-29 passed parts of MEM-T01, T03–T05, T07, T11 and T12 on Ubuntu; the rest is **NOT RUN**.
The [development contract](../design/resource-resilience.md) defines MEM-01–12,
MR-0–5, authority, owners and per-slice completion obligations. Existing input-limit
unit tests are useful but do not qualify this application-wide contract.

| Test | Requirements | Observable oracle and prohibited effects |
| --- | --- | --- |
| MEM-T01 Effective capacity | MEM-01 | Vary physical RAM, lower container/job ceiling, unavailable telemetry and external pressure. Two app instances cannot both reserve the same assumed capacity under the selected policy. Observe named effective ceiling and headroom; no unknown-to-unlimited conversion or unapproved hardware floor. |
| MEM-T02 Whole envelope | MEM-02 | Include Go heap, webview, native SQLCipher/cache, workers/descendants, transport, staging and overlapping serialization/output copies. Compare estimated and measured peaks with the approved profile/error margin; exceed a component allowance without bypassing the global check. No claim that a heap cap or sampled RSS alone enforces the process tree. |
| MEM-T03 Admission race and early expansion | MEM-03 | Last fitting request reserves; simultaneous next requests wait before large read/decode/allocation. Seed estimate overflow, omitted decode/host copy and reservation race; intended assertions reject each defect. Oversized compressed/JSON/RPC data stops incrementally before expansion exceeds its allowance. No partial resource hold-and-wait deadlock. |
| MEM-T04 Queue and impossible work | MEM-04 | Fill descriptor count/bytes; exercise fairness, age, expiry, cancellation and producer backpressure. Capacity release starts an eligible waiting job. A never-fitting request is visibly blocked rather than retried forever; preserve the user's intent within the stated acceptance contract. No full dataset/transaction retained, dropped accepted job or silent smaller calculation. |
| MEM-T05 Pressure and critical work | MEM-05 | Reduce available memory after admission, vary estimate error and oscillate pressure. Stop new heavy work without restart thrash. While heavy queues are full, perform edit/save/cancel/quit and recover using the approved latency/storage profile. Exhaust checkpoint capacity: no false save acknowledgement, prior durable state intact, pending edits explained and unsafe work blocked. |
| MEM-T06 Worker failure containment | MEM-06 | In a bounded disposable environment, exceed a real worker's limit and exercise native allocations and descendants. Host/control plane remains alive and usable, project data/audit unchanged, keys and DB paths undisclosed. Test actual installed enforcement separately on each supported OS/profile; child exit alone does not prove containment. |
| MEM-T07 Cancellation and cleanup | MEM-07 | Cancel before start and during load, compute, result transfer and shutdown. Inject failed termination/reap and delayed resource reclamation; reservations remain unhealthy until ownership and cleanup are verified. No leaked process/handle, prematurely returned capacity, long transaction or abandoned sensitive staging. |
| MEM-T08 Replay and commit ambiguity | MEM-08 | Kill a worker before result, after result and around host commit/receipt boundaries. Only classified replay-safe attempts restart under bounded policy and feasible capacity; repeated identical OOM trips the circuit breaker. A committed result is reconciled rather than duplicated, and notification failure never resubmits it. Unknown exit is not falsely labelled confirmed OOM. |
| MEM-T09 Acknowledgement and draft recovery | MEM-09 | Distinguish volatile queued, durably queued, started, result available, durably committed and notified. Crash host/worker/webview and inject disk-full/checkpoint failure. Reopen and compare acknowledged project writes, audit, exact issued bytes and supported draft checkpoints. Nothing not durably accepted is claimed durable; draft recovery window is explicit. New schemas retain approved compatibility/migration semantics. |
| MEM-T10 Identity and snapshots | MEM-10 | While queued or retrying, switch account, revoke grants, change project copy/revision or destination. No cross-account disclosure/commit; stale results require review/new approval. Retry preserves approved input/seed/algorithm identity or becomes a new authorized operation. No transaction held across waiting or worker execution. |
| MEM-T11 Honest user recovery | MEM-11 | Observe accessible localized queued/blocked/running/retrying/cancelled/recovered/committed states with attempt/reason and actionable controls. Sanitize bounded diagnostics. Failed notification cannot turn a committed job into failure; post-restart explanation matches persisted evidence, with unknown cause stated honestly. |
| MEM-T12 Exactness and qualification | MEM-12 | Compare admitted/in-process/isolated/retried results to independent domain oracles, including deterministic Monte Carlo seeds/distributions/iterations/exact percentiles, row counts, money, format parity and PDF/A before final PAdES. Exercise approved hardware profiles and applicable 50k editable/100k stress objectives. No approximation, silent cap, missing record or mock-only installed-platform claim. |

For each authorized slice, assign a test command/fixture and independent oracle
before code. Record applicability per path/profile, exact source/build/tool and
data hashes, OS/installed package, settings and approved budgets, peak memory,
queue/interactive/cancel/recovery timing, expected/observed state and residual
findings. Use PASS, FAIL, BLOCKED or NOT RUN; N/A requires path/profile reasoning
and reviewer agreement. The reviewer for independent sign-off is neither the
implementation author nor the expected-oracle author (RILD Q8).

Use deterministic reservation/cancellation tests first, controlled bounded worker
faults next, then installed pressure/recovery and domain-scale fixtures. Do not
exhaust the user's machine to test OOM. Prove a fault by the intended failed oracle,
not a compiler error or unrelated timeout. Distinguish actual OS-confirmed OOM,
allocation failure, resource rejection, generic termination and unknown cause.
Polling and synthetic process exits cannot establish hard OS enforcement.

MR-1 admission, cancellation and accounting evidence must be available before its
corresponding delivery claim, independently of future G1 workers. MR-2 containment
and MR-3 durable queue/receipt evidence gate their stronger claims. Repeat applicable
MEM cases with each affected RILD/PS/ARC/EXT delivery; MR-5 is not permission to
defer safety tests to the end. A failed or unrun mandatory case blocks that claim.
These specifications add no executed evidence or implementation authorization.

## Slice records

The [memory inventory](memory-inventory.md) lists every path, with these records
where they exist.

### MI-7 problem report log tail

On 2026-12-27, the desktop report reader switched to scanning backwards in
32 KiB blocks on one open file. The initial file length excludes later
appends. The reader copies the selected suffix exactly and reports a short
read as an error. A final LF terminates the last line. Blank lines, CRLF and
unterminated text are preserved. Concurrent truncation and regrowth can
still change bytes within the original extent.

The desktop log-tail and report tests cover the 200-line boundary and a
90,000-byte UTF-8 line. A macOS arm64 Go 1.27.5 probe compared the reader
with forward splitting for every string of zero through eight bytes over
`a` and LF, for limits zero through nine. All 5,110 comparisons matched.
With 200 copies of `entry` followed by LF, the measured Go TotalAlloc delta
was 3,056 bytes both with and without a 64 MiB sparse prefix before the
preceding delimiter. This measures the helper only. Memory still scales
with the selected text, which can include very long lines. Whole-process
MEM-02 qualification remains open.

### Waiting for another save (MI-8)

SQLite lets one write at a time change a project file. A second one waits, and until
2026-12-28 it gave up after 5 s with "database is locked". The user's change was then
not stored. Since then it waits up to 30 s.

**Reproduced.** On local Ubuntu 26.04 amd64, the minimum computer, one save updated a
large chart in an encrypted project and a second, small save started 1.5 s later.

| Chart | Update took | Small save before | Small save now |
| ---: | ---: | --- | --- |
| 41.8 MB | 6.7 s | failed after 5.0 s | stored after 5.1 s |
| 64.9 MB | 10.4 s | failed after 5.0 s | stored after 8.8 s |

With two updates of 64.9 MB started first, the small save was stored after the first of
them, 10.2 s after the start, and all three were done after 20.5 s.

**Why 30 s.** One call from the window can carry at most 64 MiB (67.1 MB), and a chart
grows on the way, because its text is sent as a JSON string. These charts are near that
limit: 60.0 MB of tasks is 66.9 MB when sent, and 33.2 MB of text that is mostly
quotation marks is 66.2 MB. The first column of the first four rows used a chart of
64.9 MB, slightly more than the window can send. The figures are the seconds for which
one write kept the project locked, seen from another connection on the same computer,
one run each.

| Write | Tasks | Quotation marks |
| --- | ---: | ---: |
| Create the chart | 3.9 | 3.9 |
| Update it | 10.1 | 8.9 |
| Set a baseline | 3.8 | 3.9 |
| Delete the chart | 7.2 | 5.8 |
| Copy it into a scenario | 3.6 | 3.8 |
| Update the scenario's chart | 9.1 | 8.9 |
| Make a baseline of the scenario | 5.6 | 5.8 |
| Delete the scenario | 2.2 | 1.2 |

So 30 s lets a save wait for two of the longest ones. `TestSaveWaitsForALongWrite` holds
a write for 6 s, and failed before the change.

**What else waits.** Opening a project that is up to date takes no write lock: it took
2 ms while another connection held one. The first opening after an upgrade that changes
the project's tables does take it, and the window does not answer until it has ended.
Closing a project and signing out do not wait for a save, which then still ends and is
stored. A repair replaces the file, so such a save could be lost. It now lets the saves
end first ([REL-54](../STATUS.md#known-defects)). Closing the window waits for running saves, as
before, so a save that waits can delay it by up to 30 s. That needs another program that
keeps the file locked, because each write measured here ended sooner. Connections that only
read, and the account, catalog and deletion records, still wait 5 s; none of them writes
charts.

**Where the time goes.** A new version of a 20.8 MB chart kept an encrypted project
locked for these times, in milliseconds (the last of three updates):

| Step | Mac | Ubuntu |
| --- | ---: | ---: |
| Read the stored chart, and check that it is not a protected WBS | 161 | 332 |
| Write the chart | 276 | 516 |
| Read it back | 137 | 259 |
| Make the audit entry's JSON | 162 | 414 |
| Hash the entry | 69 | 273 |
| Write the entry | 357 | 621 |
| Commit | 71 | 53 |

Writing and hashing take about 60%, so a shorter lock alone would not have fixed this.
Reading back and the JSON are the parts that could still go, and they
[went later that day](#a-lighter-chart-save-mr-0). A save no longer reads the
stored chart once more, before it takes the lock, only to check which project it is in.

**Limits.** A save still fails if the writes ahead of it take more than 30 s, or if another
program keeps the file locked that long. SQLite does not keep a queue, so a waiting save
can be overtaken. Windows was not measured, nor were charts above the window's limit,
such as an import can make.

### Audit event hashing (MR-0)

Every save, baseline and approval appends an audit event that holds the record
before and after the change. Its hash covers the event as one JSON object. Until
2026-12-28 `eventHash` built that object in memory several times over, which the
[A3.1 measurements](#a31-phase-measurements-2026-12-28) named as the next target.
It now encodes and hashes the texts in blocks of 32 KiB. The hashed bytes, the
stored rows and the file format are unchanged.

**Same hashes.** Two events have fixed hashes in `TestEventHashKnownAnswers`. A
Python program that follows the written rules calculated them, and the old code
gave the same. `TestEventHashDoesNotDependOnWhereBlocksEnd` compares the new code
with the old for characters and invalid bytes at every position around a block's
end. The old function was the same in all four tagged releases. No project file
written by one of them is in the repository; one was made for REL-53, below. Planted
faults were caught: no HTML escaping, a block cut inside a character, one
that steps back too little, the previous hash left out, two fields swapped, and a
return to one object in memory. The memory test does not reliably catch a block
that is merely too large.

**Memory.** Hashing two texts of 16 MiB allocated 231 MiB before and 83 to 180 KiB
now (`TestEventHashDoesNotCopyTheEvent`; more with the race detector, which
empties buffer pools). The steps of the
[inventory](memory-inventory.md#measurements) were repeated with its method and
fixture at 50,000 tasks with Go 1.27.5, at `354fa727` ("before") and `3682c0bc`
("now"). The cells give the range of the growth of the process in MB, from five
runs before and two after on the Mac, and two and two on Ubuntu.

| Step | Mac before | Mac now | Ubuntu before | Ubuntu now |
| --- | ---: | ---: | ---: | ---: |
| Save a chart, with Wails' copies | 322–409 | 337–367 | 415–445 | 371–382 |
| Save a chart, in Go only | 297–320 | 215–221 | 327–334 | 231–256 |
| Set a baseline | 248–343 | 212–238 | 269–330 | 228–250 |
| Check the audit history | 219–296 | 51–52 | 298–332 | 153–169 |
| Export the audit evidence | 217–330 | 293–295 | 389–420 | 370–380 |

The export did not improve measurably, and neither did a save with Wails' copies on
the Mac, where the ranges overlap. A save's highest Go heap stayed near
200 MB, because other steps of the save reach it too. The time that a save keeps
the project locked did not change measurably (1.0 s on the Mac, 2.0 to 2.1 s on
Ubuntu), so MI-8 was as before (fixed later that day, [below](#waiting-for-another-save-mi-8)).

A chart whose text is mostly quotation marks is the worst case, because each
layer of JSON makes them longer. One update of such a chart (34 MB) had these
highest values in MB, in the database package alone. The process values are the
highest of its whole life, which includes creating the chart:

| | Mac before | Mac now | Ubuntu before | Ubuntu now |
| --- | ---: | ---: | ---: | ---: |
| Go heap | 1503 | 732–877 | 1488 | 802–869 |
| Process | 2165–2276 | 1128–1406 | 2046–2050 | 1124–1309 |

In an allocation profile of creating and updating that chart, the audit entry now
takes 1343 of 2629 MB: 1147 MB for the sorted copies that are stored
(`canonicalJSON`), and most of the rest for passing them to SQLite. Another 927 MB
turns the chart into JSON before that. Encoding the sorted copy without its last
duplicate was tried and did not lower the peak, so it was left out. Storing less
in the audit history waits for DEC-AUDIT.

**Limits.** The hash relies on Go's JSON encoder for escaping. The encoder that Go
1.27 uses by default writes a byte that is not valid UTF-8 differently from the
one before it, and both write valid text alike (20,000 random texts, compared with
`GOEXPERIMENT=nojsonv2` of Go 1.27.5, not with Go 1.26). That can make an old
event look changed. It was so before this change:
[REL-53](../STATUS.md#known-defects).

**Older hashes (REL-53).** Since 2026-12-28 an event whose text is not valid UTF-8
may also match the older form ([decision](../review/older-audit-hash-owner-decision-2026-12-28.md)).
The code of v1.1.0-alpha.1, built with Go 1.27.5 and `GOEXPERIMENT=nojsonv2`, wrote
two projects. The ordinary one always verified. In the other, a signature path with
invalid bytes was given straight to `AppendAuditEvent`; it failed at that event
before the fix and verifies now. Its five events are in `audit_older_hash_test.go`.
Both forms of two more events come from the Python program. Six planted faults were
caught. No build with Go 1.26 and no real signed export was used. By reading, only
two other stored hashes over JSON are computed again later: the levelling digest,
whose names come from decoded JSON and so are valid UTF-8, and the WBS receipt, which
no part of the app calls yet.

| Requirement | State for this path |
| --- | --- |
| MEM-01 to MEM-05 | N/A for this change: it adds no work, queue or limit. Admission for saves is open (MI-5) |
| MEM-06 to MEM-10 | N/A for this change: no worker, retry or new stored state. The event is still committed with its data |
| MEM-11 | N/A: nothing visible changes |
| MEM-12 | Same bytes and hashes, as above. The installed app and Windows were not measured |

No budget or profile is approved, so this makes no qualification claim, and MR-0
stays open. The plan was reviewed by a separate model, not by an independent
human.

### A lighter chart save (MR-0)

After the hash, a save still turned each version of the chart into JSON, decoded it
and encoded it again to put its names in order. It read the stored chart back only
to describe it, and before all that it laid the whole chart out for the screen, only
to see whether that gives an error. Since 2026-12-28 it does none of these.

- **Audit text.** A chart, a baseline and a scenario's chart are encoded once, with
  the names in order. The stored bytes are the same, so older and newer entries can
  still be compared, and the file format is unchanged.
- **No reading back.** A save returns the text that it stored, with the project,
  creation time and version that the stored record keeps.
- **Validation.** A CPM or Gantt chart is only scheduled, which gives every error
  that its layout can give. An MSPDI import checks its schedule in the same way.
  Other kinds are still laid out.

**Measured** as [above](#audit-event-hashing-mr-0), with 50,000 tasks (10.8 MB), at
`b471d961` ("before") and `e0640845` ("now"), two runs each. Memory is the growth
of the process, or the highest Go heap above the start, in MB.

| | Mac before | Mac now | Ubuntu before | Ubuntu now |
| --- | ---: | ---: | ---: | ---: |
| Save a chart, whole time in Go | 1.9 s | 1.1 s | 6.0–6.1 s | 3.9 s |
| Time that it keeps the project locked | 1.0 s | 0.8 s | 2.0–2.1 s | 1.6 s |
| Save a chart, in Go only | 207–223 | 148–157 | 220–221 | 160–171 |
| Its Go heap | 191–193 | 145–146 | 190–192 | 145 |
| Save a chart, with Wails' copies | 352–362 | 281–319 | 384–388 | 300–325 |
| Set a baseline | 275–285 | 227–230 | 251–310 | 235–246 |

The Mac figures for a baseline were taken before the validation changed, which
setting a baseline does not use. The first two changes alone made the lock shorter
but left the heap of a save at 191 MB, because the layout reached that too.

On Ubuntu only, two runs each:

| | Before | Now |
| --- | ---: | ---: |
| Save 100,000 tasks (21.6 MB), whole time in Go | 13.0 s | 7.5–7.6 s |
| Time that it keeps the project locked | 3.9–4.0 s | 3.2 s |
| Save 100,000 tasks, in Go only | 505–518 MB | 344–357 MB |
| Save 100,000 tasks, with Wails' copies | 661–806 MB | 538–577 MB |
| Import an MSPDI file of 50,000 tasks | 316–317 MB | 251–261 MB |
| Time for that import | 8.0–8.2 s | 6.8–6.9 s |

One update of the chart that is mostly quotation marks (34 MB) had these highest
values in MB, in the database package alone:

| | Mac before | Mac now | Ubuntu before | Ubuntu now |
| --- | ---: | ---: | ---: | ---: |
| Go heap | 801–869 | 357 | 732–802 | 357 |
| Process | 1152–1258 | 735–825 | 1031–1123 | 647–735 |

**Same results.** The tests in `audit_record_test.go` compare what a save returns with
what is stored, and the audit text with the old form, for text with quotation marks,
control characters, bytes that are not valid UTF-8 and wrong values from the caller.
They passed on the old code too. One text is written out by hand. The validation was
compared with the layout for 1.47 million random schedules of up to six tasks, as CPM
and as Gantt: both accepted the same 0.49 million and refused the others for the same
reason, most of them as too long. Sixteen planted faults were caught.

| Requirement | State for this path |
| --- | --- |
| MEM-01 to MEM-05 | N/A for this change: it removes work and adds no queue or limit. Admission for saves is open (MI-5) |
| MEM-06 to MEM-10 | N/A for this change: no worker, retry or new stored state. The event is still committed with its data |
| MEM-11 | N/A: a save is faster, and nothing else is visible |
| MEM-12 | Same bytes, results and refusals, as above. The installed app and Windows were not measured |

No budget or profile is approved, so this makes no qualification claim, and MR-0
stays open. A separate model, not an independent human, reviewed the plan for the
first two changes and the finished work. The change to the validation was added after
that plan, when the measurement showed that the layout set the peak.

### One large task at a time (MI-5)

Until 2026-12-28 only simulations waited for each other. A levelling, an import and
a report could hold their memory together, and the simulation's limit did not count
them. The owner [decided](../review/heavy-work-memory-owner-decision-2026-12-28.md) that
large tasks share one limit and take turns, and that 1 GB stays free for saving.

- **Turn.** `heavyQueue` runs the tasks that the decision lists one at a time, in the
  order they were asked for. Each waits before it reads a chart, a document or an imported
  file, and holds no lock or transaction. It gives its turn up before a save dialog opens
  and before GnuPG can ask for a passphrase.
- **Same project.** A task that waited checks that the project and the session are the
  ones it was asked for in. Closing the project, signing out and closing the window
  end the wait. Nothing is written then.
- **What the user sees.** After half a second of waiting, a notice names what is in progress and
  what waits, with **Stop waiting**. Leaving the editor also ends the wait of a
  levelling, which would otherwise change the chart later.
- **Reserve.** Where the system says how much memory is free (Linux), a simulation
  leaves 1 GB of it alone. On an 8 GB computer the 25% share is the lower limit until
  less than about 4 GB is free; the reserve decides below 2 GB.

**Measured** with 50,000 tasks (10.8 MB): levelling, a report with a schedule audit, and
the schedule as ODT, asked for at the same moment, at `e0640845` ("before") and
`d72ae394` ("now"). Memory is the growth of the process in MB, two runs each.

| | Mac before | Mac now | Ubuntu before | Ubuntu now |
| --- | ---: | ---: | ---: | ---: |
| Highest memory | 838–934 | 482–491 | 1074–1122 | 365–366 |
| Highest Go heap | 745–799 | 298 | 879–924 | 282–297 |
| Time until all three are done | 2.2 s | 3.7 s | 7.6 s | 11.5–11.6 s |

Together they take longer now, as decided. One of them alone takes as long as before.

Since 2026-12-29 [every large task is held to the share](#the-memory-share-for-every-large-task-mr-1)
and leaves the reserve alone, not only the simulation. The table is as of 2026-12-28.

| Requirement | State for this path |
| --- | --- |
| MEM-01 | Partial: installed memory is read for the simulation only |
| MEM-02, MEM-03 | Partial: the tasks take turns under one share, but only the simulation is estimated and held to it. Opening and laying out charts, baselines, the timeline and portfolio pages, reports of one document, whole-file work and other copies of GoPMgr are not counted |
| MEM-04 | Partial: first come, first served, and each wait can be ended. Since 2026-12-30 [16 tasks can wait per copy](#native-queue-delivery-mem-04). Bytes and age remain open |
| MEM-05 | Partial: saving takes no turn, and a test saves while each task waits. Only the simulation leaves the reserve alone |
| MEM-06, MEM-08, MEM-09 | N/A: no worker, retry or stored job |
| MEM-07 | Partial: a turn is given up when the task has returned. Except for simulations and audits, a running task cannot be stopped |
| MEM-10 | Partial: project and session are checked after the wait. A change to the chart during the wait is used, because the chart is read afterwards |
| MEM-11 | Partial: waiting is shown and can be ended. The editor stays frozen while its levelling waits. The notice was seen in the app on macOS; see below for what was not |
| MEM-12 | Results are unchanged: a task computes as before once it has its turn. MEM-T cases were not run |

**Planted faults.** 36 faults were planted in the queue, the scope check, the reserve and
each of the 15 calls. The first run missed seven. Tests were added for five: a stop
that ignores the kind, a task of an earlier session, a turn kept after a refusal, a turn
held while GnuPG asks, and an audit that keeps waiting after its panel closed. The other
two hold the turn while a save dialog is open, which no test can open; see below.

A separate model, not an independent human, reviewed the plan and the finished work. The
second review led to one more correction: the Gantt editor could still ask for levelling
when the user left it during the refresh that comes first.

**In the app (macOS 27, unsigned local build, slowed on purpose, throwaway projects).**
With 1,000 tasks a levelling asked for during a simulation ran after it. With 2,000
tasks the notice named both tasks, and **Stop waiting** ended the wait while the
simulation went on to its result. Quitting during a simulation took about a second.

This check found a defect. A user who left the CPM editor while its levelling waited
could find the chart levelled afterwards. The simulation was stopped and the wait was
ended by two calls at once, and the backend may handle them in either order. The wait
now ends first (`CPMEditor.test.ts`, which failed before). At `840c546f` the same steps,
run once on a schedule that was not levelled, wrote nothing to the project's write-ahead
log and left the dates as they were. Levelling run on purpose afterwards changed both.

A last review found one more way in the CPM editor: when the user left while the edits
were being saved, levelling was still asked for afterwards. Its test had passed only
because its second save never ended. The test now lets every save end, failed, and
passes with the fix. This was tested in jsdom, not in the app.

NOT RUN in the app: a second task while a save dialog is open, because the dialog blocks
the page; the Gantt editor; and the windows on Ubuntu and Windows.

### The memory share for every large task (MR-1)

Until 2026-12-29 only simulations were held to the owner's share of memory. Now each large
task is estimated before it loads a chart or decodes a file, and is refused if it needs
more than it may use. The limits are [the owner's](../review/heavy-work-memory-owner-decision-2026-12-28.md),
with [imports and small tasks](../review/heavy-work-share-owner-decision-2026-12-29.md) decided
on 2026-12-29: 25% of installed memory; where the system says how much is free (Linux), at
most half of that and 1 GB less than it, but always 64 MB; 1 GiB where memory cannot be read.

**How a task is estimated.** `startHeavy` reads the computer's memory when the task has its
turn and asks the task's own check (`internal/desktop/heavy_memory.go`). SQLite counts a
chart's bytes, tasks, links and the days that its tasks book resources for, without loading
it. That took 0.15 s on the Mac and 0.31 s on Ubuntu for 50,000 tasks (10.3 MB). A chart whose
bytes alone are too many is not counted.

| Task | Base | per stored byte | per task | per link | per booked day |
| --- | ---: | ---: | ---: | ---: | ---: |
| Levelling | 10 MB | 20 | 2,500 | 550 | 25 |
| Preview of splitting | 10 MB | 7 | 2,200 | 450 | 25 |
| Schedule audit, alone or while a report is checked | 10 MB | 5 | 5,200 | 270 | 25 |
| Resource histogram | 10 MB | 6 | 2,500 | 300 | 0 |
| Schedule export, any format | 10 MB | 9 | 6,800 | 400 | 1 |
| Calendar export, for the largest schedule | 10 MB | 17 | 2,500 | 260 | 1 |
| Combined report, for each audit | 10 MB once | 16 | 10,000 | 0 | 100 |
| Combined report, for each linked chart | with the above | 16 | 3,400 | 100 | 8 |

All but levelling and the histogram were measured again and changed later the same day, when
[overbooked days were no longer kept](#overbooked-days-are-not-kept-mi-12).

A histogram is checked twice more, because its size is known only after scheduling: with 8
bytes for each value and 14 for each byte of its text, first with the shortest text that the
values can have, then with the real length. An [import](mspdi-import-limits.md#the-share-of-memory)
is counted from its file. A data file is taken at 16 bytes for each of its bytes, up to 200
MB, which the limits on rows, cells and text keep it under; a Parquet file is compressed and
always counts as 200 MB. The simulation keeps its [own estimate](#monte-carlo-memory-limit-mr-1-pilot-second-part-2026-12-26).

**Measured.** The growth of the process, one new process for each reading, on macOS 27 (Apple
M4, 32 GB) and Ubuntu 26.04 amd64. Twelve schedules: 10,000 and 50,000 ordinary tasks, the same
numbers imported, 10,000 with much text (14 MB), 10,000 of 90 days each, 50,000 with nothing but a
duration, 50,000 with four links each, and four with 4,000 or 5,000 tasks of 1,000 to 3,000
days. Seven import files with 10,000 to 300,000 tasks. The numbers above cover the
highest readings with a tenth to spare, rounded up.

- For schedules with ordinary durations the estimate is 1.1 to 2.8 times what was measured.
  An XML export needs less than the other formats and came to up to 5.2 with the first numbers.
- A histogram of 10,000 tasks came to 0.95 before its values are added. With them, the two
  histograms with the most values came to 1.2 and 1.5.
- Tasks of years are still estimated too high, by up to 17 times (275 with the first numbers).
  Such a schedule can be refused although it would fit: where 1 GiB is allowed, a report with
  its audit from about 10 million booked days, which is 2,500 tasks of 4,000 days, and
  the others from about 40 million.

**The largest schedule that is allowed,** by estimate, for ordinary tasks as above (about three links for every two tasks):

| Task | 8 GB computer | Memory not known |
| --- | ---: | ---: |
| Levelling | 265,000 | 132,000 |
| Preview of splitting | 445,000 | 221,000 |
| Schedule audit | 300,000 | 149,000 |
| Schedule export | 225,000 | 112,000 |
| Calendar export | 325,000 | 161,000 |
| Combined report on one chart | 299,000 | 148,000 |
| Combined report with one audit | 141,000 | 70,000 |

No 8 GB computer was measured; the figures apply its share to the estimates.

**Less memory in the first place.** Four findings were fixed on the way:

- Levelling kept a number for every resource on every day up to the last booking. It now
  keeps 32-day pages for the days that are booked. 50,000 tasks on 5,000 resources took
  2.4 GB and now take 341 MB; the preview of splitting went from 2.2 GB to 0.24 GB. The levelled dates of 3,000
  random schedules are the same before and after, and so is the speed.
- An export of the schedule loaded every CPM chart to use the newest. A histogram loaded
  every bar chart to find its old one. A calendar export held every chart at once.
  Each now loads only what it uses.

**What the user sees.** The message names what was not done, what it needs, what it may use,
and what helps: "the schedule was not levelled: it needs about 2600 MB of memory, more than the 2147 MB
allowed on this computer. Split it into smaller charts, or use a computer with more memory". It
appears where the task's other errors do.

| Requirement | State for this path |
| --- | --- |
| MEM-01 | Partial: installed memory, and on Linux what is free and, since the [change below](#a-memory-limit-set-for-gopmgr-counts-mem-01), a container's limit. [Open copies take turns](#open-copies-of-gopmgr-take-turns-mem-01) since the same day. Windows is [read since the same day](#the-memory-of-a-windows-computer-is-read-mem-01) |
| MEM-02, MEM-03 | Partial: every large task is estimated before it loads and held to one share. Opening and laying out charts, baselines, the timeline and portfolio pages, reports of one document and whole-file work are not |
| MEM-04 | Partial: a task that is too large is refused with the reason and is not left waiting |
| MEM-05 | Partial: every large task leaves 1 GB for saving where the system says what is free, except tasks of up to 64 MB |
| MEM-06, MEM-08, MEM-09 | N/A: no worker, retry or stored job |
| MEM-07 | Partial: a refusal holds nothing and gives up its turn |
| MEM-10 | Unchanged: project and session are checked after the wait |
| MEM-11 | Partial: a refusal is shown, seen in the built application on Ubuntu ([2026-12-29 run](large-task-acceptance-run-2026-12-29.md)) |
| MEM-12 | Results are unchanged. MEM-T cases were not run |

**Tests and planted faults.** `heavy_memory_test.go` starts all 15 calls with too little memory
on a chart and a file that cannot be decoded, so an answer about their contents would show
that they were read. It also compares each estimate with the Go heap of a run of 3,000 tasks,
which finds a large change and not a small one. 26 faults were planted in the limit, the
estimates, the checks of each task and the queries. Two were missed at first: a calendar
that asks about its newest chart only, and a histogram found among charts of another kind.
Both tests were extended and now catch them.

**Not covered.** The estimate is not a hard limit: memory can be taken by other programs after
the reading. A chart that names its list "Nodes" is counted by its bytes only. Charter
documents that a calendar export reads are not counted. The list of what one task keeps was
measured, not proved.

### A memory limit set for GoPMgr counts (MEM-01)

Linux can limit the memory of a group of programs. A container and a systemd unit are such
control groups. When a group passes its limit, the kernel ends its programs, however much memory the
computer has. GoPMgr read only the memory of the whole computer. In a container of 512 MiB on a
computer of 32 GB it allowed one task 8 GB. A program that is ended this way loses the edits that are not saved yet.

**Since 2026-12-29** `internal/sysmem` reads the groups that GoPMgr is in, up to the topmost that it can
see. The lowest `memory.max` or `memory.high` (above which the kernel slows the programs down) takes the place
of installed memory if it is lower. What is free is the least of what the computer says and what each limit
leaves. The contents of files, which the kernel drops when memory is needed, count as free, as in the
kernel's own figure for the computer. Every large task and the import measurement use this reading.

The owner's 25%, 50% and 1 GB are unchanged; that they apply to such a limit in place of installed memory
was the author's reading of the [decision](../review/heavy-work-memory-owner-decision-2026-12-28.md) and of
MEM-01, which the owner [confirmed](../review/memory-readings-owner-confirmation-2026-12-29.md) on 2026-12-29. It never allows more than before. Where a limit is there but cannot be read, a task may use at most
1 GiB, or less if any readable bound requires it.

**Partial readings (MR-1, 2026-12-29).** A failed read used to discard even a known limit.
For example, a 2 GB group with unreadable usage on a 32 GB host could allow 1 GiB
instead of at most 500 MB. `Info.within` now keeps the lowest readable ceiling and
free space across groups and returns the error. Without usage, the ceiling alone
does not establish free space. Invalid cache figures earn no credit for reclaimable pages.
`TestAControlGroupLowersTheMemoryThatIsRead` uses synthetic files for these failures,
including both parent and child errors. These checks cover MEM-01 inputs to MEM-02.
They do not measure memory pressure or qualify MEM-T01. No job, queue, save or
recovery behavior changes beyond the admission inputs.

**What the user sees.** "the schedule was not levelled: it needs about 443 MB of memory, more than the 131 MB
allowed. This computer limits GoPMgr to 524 MB. Split it into smaller charts, or raise that memory limit". The
import measurement now says "Total memory" where it said "Installed memory".

**Measured** on Ubuntu 26.04 amd64 with 32.5 GB, by the reader before (`857c5f8e`) and after (`cb082b43`):

| GoPMgr runs in | Before, total | After, total / free |
| --- | ---: | ---: |
| No limited group | 32,517 MB | 32,517 / 29,978 MB |
| A systemd scope, `MemoryMax=2G` | 32,517 MB | 2,147 / 2,146 MB |
| A systemd scope, `MemoryHigh=1G` | 32,517 MB | 1,074 / 1,072 MB |
| Docker, 512 MiB, with its own view of the groups or the computer's | 32,517 MB | 537 / 535 MB |
| Docker without a limit | 32,517 MB | 32,517 / 29,964 MB |
| A slice of 3 GiB, its scope without a limit | not run | 3,221 / 3,219 MB |
| The same, while another program in the slice holds 1 GB | not run | 3,221 / 2,214 MB |
| A scope of 2 GiB, after writing and reading a file of 1.5 GB | not run | 2,147 / 2,104 MB |

A project with 100,000 tasks was levelled in scopes of 400 MiB and 500 MiB without swap, three times with
each version, by a test program that calls the methods of `App`. Before, the kernel ended the program all
six times, after the project was open and levelling had begun. After, levelling was refused all six times and
the program went on. Signing in and opening a project take no turn and have no limit of their own.

| Requirement | State for this path |
| --- | --- |
| MEM-01 | Partial: installed memory, a control group's limit, and what is free on Linux. Windows is [read since the same day](#the-memory-of-a-windows-computer-is-read-mem-01), and [open copies take turns](#open-copies-of-gopmgr-take-turns-mem-01). Not version 1 of control groups, limits set with `ulimit`, or a limit outside a container that the container cannot see |
| MEM-02, MEM-03, MEM-05 | Partial, as before, now against the lower limit. The web view's processes count as used when they are in the same group |
| MEM-04, MEM-11 | Partial: the refusal names the limit, seen in the built application on Ubuntu, also when the limit changed while it was open ([2026-12-29 run](large-task-acceptance-run-2026-12-29.md)) |
| MEM-06 to MEM-10 | Unchanged |
| MEM-12 | Results are unchanged. No independent human review |

The run covers part of MEM-T01. **Tests and planted faults:** `group_test.go` reads 17 layouts of groups with
figures worked out by hand, on every system. 22 faults were planted in the reading, the limit and the messages,
and all were caught. That the Linux reader calls it is shown by the table above, not by an automatic test: the
computers that run the tests set no limit.

### Combined report admission (MEM-03)

On 2026-12-30, `memoryLimit.admitReport` changed to check the remaining
allowance before loading each document. Previously the estimate itself
loaded and parsed oversized documents. For UTF-8 project databases a single
query measures stored bytes and returns the body only if its estimated
cost fits. Each occurrence counts. Linked chart IDs still count once.
Chart inspection uses the remaining allowance too. A refusal now explains
that the estimate stops at the first overrun. Missing documents still
reach the existing report diagnostics.

`TestReportChecksRemainingBytesBeforeLoading` uses a repeated small section
and a 4 MiB multibyte document. Preflight and export accepted the exact
budget. One byte short, each previously allocated about 12.6 MB in Go
before refusing. Both now refuse below the 2 MiB test ceiling.
`TestLargeTasksCountTheChartsTheyLoad` checks linked charts and audits.
These checks cover part of MEM-T03. They do not bound native SQLite
allocations, freeze later edits or qualify the entire rendering path.

### Native queue delivery (MEM-04)

On 2026-12-30 the owner approved 16 waiting places per copy. In
`heavyQueue.add` the count and insertion share a mutex. A task checking
or waiting for the shared lock counts. A running task does not. A cancelled
entry frees its place on removal, so an immediate retry may still be refused.
Saving remains independent. `TestHeavyWaitingLimit` checks that refusal
leaves the revision unchanged and a freed place can be reused.

On 2026-12-30 the opt-in `TestNativeProductionBridge` passed under the race
detector on macOS 27.3.1 arm64 and Ubuntu 26.04.1 amd64 (Xvfb, private D-Bus).
The parent holds the shared lock while a disposable Wails child calls schedule
audit, split preview and histogram through generated bindings. The webview
checks successive FIFO lists, increasing revisions and no local running task.
The 17th call must receive retry guidance. **Stop waiting** must return
the stop error to all 16 callers and deliver an
empty list. Without contention the first event reported a running audit and
the missing chart reached lookup, failing the check.

Build fresh assets from the repository root and run on macOS:

```sh
assets=$(mktemp -d)
(cd frontend && node_modules/.bin/vite build ../internal/desktop/testdata --config vite.native.config.ts --outDir "$assets")
GOPMGR_NATIVE_WIRE_ASSETS="$assets" python3 scripts/native-go-env.py go -- go test -race ./internal/desktop -run '^TestNativeProductionBridge$' -count=1 -v
```

On Ubuntu use the same assets and environment variable with
`dbus-run-session -- xvfb-run -a go test -race ./internal/desktop -run '^TestNativeProductionBridge$' -count=1 -v`.

**Sizing diagnostic before the limit.** With production code at `52255edd`, a disposable variant
cycled those three calls, waiting for each event before dispatching the next.
Three native runs per host without the race detector gave the following ranges.
Bytes sum UTF-8 JSON re-encoded from event data in the webview during enqueue.
Heap and stack are changes in Go process HeapAlloc and StackInuse after GC
from the pre-queue sample, rounded to decimal kB across both hosts.

| Waiting | Cumulative bytes | Heap kB | Stack kB |
| ---: | ---: | ---: | ---: |
| 16 | 2,698 | 119–144 | 197–295 |
| 64 | 33,858 | 523–571 | 1,081–1,343 |
| 256 | 504,255 | 2,198–2,264 | 4,129–4,686 |

These figures include runtime noise and exclude webview memory, transport
overhead and large input payloads. They establish neither peak RSS nor a safe
queue limit. This exercises parts of MEM-04, MEM-07 and MEM-11. At that point installed UI,
Windows, byte limits, expiry and upstream payload retention remained open.

### Waiting input budget (MEM-04)

On 2026-12-31 the owner approved 8 MiB in aggregate per copy alongside
the 16 waiting places. All 15 entry paths supply a byte count to the queue.
It counts decoded UTF-8 fields in the inventory below, including selected
destinations and signing arguments, plus section array capacity and each
present audit struct. Only the count enters the queue metadata.

Under the queue lock, `heavyQueue.add` subtracts existing waiting charges
from the remaining allowance. A head awaiting a shared turn counts until
it runs. Cancellation releases capacity on removal. An exact fit is allowed.
A single request over 8 MiB must be reduced even at an idle queue because
it must enter before taking the turn. Other callers exceeding the remaining
space can retry once work starts or leaves. Neither refusal publishes a
revision or truncates inputs.

`TestWaitingInputBudget` caught an extra simulation byte admitted after
two audits filled the allowance. `TestHeavyWaitingLimit` caught temporary
retry advice for an impossible request at full count.
`TestAWaitForAnotherCopyCanBeEnded` checks the shared head.

On 2026-12-31 the [native bridge test](#native-queue-delivery-mem-04)
passed with the race detector on macOS and Ubuntu using production code
at `2280ed22`. Before filling the 16 places, it queues an audit with a
4 MiB ASCII profile under another process's lock. A second identical call
exceeds the aggregate allowance once chart IDs count. An 8 MiB profile
plus its chart ID exceeds the individual allowance. The webview must
receive retry and reduction guidance respectively. After cancellation
and idle, the same 4 MiB request must queue again and stop cleanly.

On macOS, substituting the count error for temporary pressure and the
temporary error for individual oversize each failed its own assertion.
The prior count-only bundle failed the new completion event check.
The synthetic inputs never reach audit validation or execution.

On 2026-12-31 a check that finished after a section edit still announced
readiness for the earlier inputs. ReportComposer now clears findings on
section or option changes and ignores late success and refusal. A second
check stays disabled until the first settles. Removing the last section
also clears the prompt to rerun. Title and subtitle do not enter preflight.

`ReportComposer.test.ts` reproduced the stale success and the obsolete
prompt. It checks both byte-limit alerts, preservation of section text
and the revised retry payload. A disposable 900 × 720 headless Chrome
fixture showed both messages without horizontal overflow and completed
a retry. Both frontend checks simulated the desktop API.

The native test now mounts ReportComposer against the real desktop API
with a disposable charter. A waiting audit fills the 8 MiB allowance.
The composer must display retry guidance in an alert with positive height
and no horizontal overflow, retain the intro, and enqueue a report check
once the audit stops. Stopping the check must leave the input and retry
available. The parent holds the shared lock throughout.

On 2026-12-31 the race runs above passed on macOS and Ubuntu. The old
bundle failed the new completion event check. Hiding the alert in a
disposable build failed the visibility assertion. An Ubuntu Xvfb variant
used eight Tab presses and Enter to activate the first check, requiring
a trusted click on the focused button. The regular fixture uses DOM clicks.
These runs do not qualify installed navigation, screen readers, successful
report execution or, at that point, individual oversize guidance.

The follow-up native race runs on both hosts passed with six distinct
section intros of 480,000 euro signs each plus short prefixes. Together
they exceed 8 MiB in UTF-8. The test checks every field before submission
and after visible reduction guidance. Shortening one intro clears the
alert and permits queue admission. Cancellation preserves all six values.
A disposable build that cleared descriptions on refusal failed this check.
Use multiple fields because Ubuntu WebKit retained only 524,288 characters
of a single 8 MiB ASCII intro. The single-field macOS run timed out at
40 seconds and its cause remains unresolved.

MEM-T04 remains partial. Expiry needs a separate decision. This budget
excludes bridge decoding and buffers, allocator overhead, application state,
running work and work before enqueue. It cannot bound total memory. Installed
application presentation remains unverified.

### Waiting request memory (MEM-04)

On 2026-12-30, 16 waiting calls retained about 16 MiB when each supplied
a 1 MiB string. The queue stores small task records, but the blocked Go
callers keep their arguments live. `App.startHeavy` waits before running
the admission checks. The count limit alone cannot bound these bytes.

Run the opt-in diagnostic alone with Go 1.27.5 on the host under test.
The two 1 MiB cases now use seven waiting calls because an eighth with
metadata exceeds the allowance. The table preserves the original 16-call runs.

```sh
GOPMGR_MEASURE_WAITING=1 python3 scripts/native-go-env.py go -- go test ./internal/desktop -run '^TestWaitingPayloadMemory$' -count=3 -v
```

The table gives the range of Go HeapAlloc changes in bytes after GC relative
to a running report turn with no waiters. It combines three runs each on
macOS arm64 and Ubuntu amd64 without the race detector, using production
code at `fd18aded`. Each caller allocated its own strings.

| Input per caller | Waiting | After cancellation and join |
| --- | ---: | ---: |
| Audit profile, 16 bytes | -10,752 to 1,960 | -19,864 to -6,656 |
| Audit profile, 1 MiB | 16,766,672 to 16,777,472 | -19,152 to -7,960 |
| Report preflight, one 16-byte description | -9,472 to -4,776 | -19,296 to -14,864 |
| Report preflight, one 1 MiB description | 16,766,512 to 16,780,480 | -20,288 to -6,072 |
| Report preflight, 4,096 sections with 16-byte descriptions | 4,701,032 to 4,716,104 | -26,120 to -11,048 |

The synthetic profile keys and missing document IDs exercise waiting before
validation. These are direct Go calls. Negative deltas reflect other heap
changes. The results do not establish exact reclamation, peak RSS, Wails
decoding cost or typical user input sizes. Future byte accounting needs to
cover section storage as well as strings. Byte limits and expiry still needed
owner decisions at the time. MEM-T04 remains partial.

### Exportable drafts (MEM-04)

On 2026-12-30 we repeated the measurement with synthetic custom drafts
using production code at `1b6385f1`. Run the command above with
`-run '^TestWaitingPayloadMemory$/^draft-'`. Each fixture must pass
preflight, produce a nonempty file and list exactly the requested charter
documents in its manifest. Omitting one of 16 documents from the export
made the check fail. The export happens before the baseline. Each of 16
waiting preflight calls holds its own copy of the sections and strings.

Go heap changes in bytes across three runs each on macOS arm64 and Ubuntu
amd64 include process noise. These direct Go examples do not establish
a typical or maximum report size, a Wails memory bound or a safe byte limit.

| Sections per caller | Waiting | After cancellation and join |
| --- | ---: | ---: |
| 1 | 11,480 to 14,992 | -408 to 3,232 |
| 16 | 61,400 to 65,136 | -160 to 3,584 |
| 64 | 221,144 to 221,816 | -408 to 512 |
| 256 | 860,368 to 862,496 | -408 to 1,968 |

### Inputs held across a wait (MEM-04)

On 2026-12-30 the 15 call paths in `heavyCalls` had the following inputs to
consider for byte accounting. This inventory comes from the Go callers.
Only the audit and preflight samples above have measured heap deltas.

| Paths | Variable inputs to consider |
| --- | --- |
| Monte Carlo, risk report, levelling, split preview, histogram, schedule audit | Chart ID. Levelling also takes a strategy and audit takes a reporting date and profile. Both simulation paths enter the queue directly. |
| Table and schedule imports | Selected path and, for schedule import, the target data directory. Import flags have fixed size. |
| Calendar export, schedule report export, capacity measurement | No variable user text in the public arguments. Account separately for application state and paths. |
| Combined preflight, draft export, PAdES export, GnuPG export | Section backing array, document IDs, titles, descriptions and optional audit objects with chart ID, date and profile. Include applicable profile and mode strings, report title, subtitle, destinations, certificate path and password or key ID. Never log credentials or input contents. |

Both signed exports used to copy and JSON-encode all sections for the
checkpoint ID before waiting. They now do so after `startHeavy` grants
the turn and accepts the estimate. The ID format and signing order are
unchanged. With a disposable Go overlay tracing `combinedReportCheckpointID`,
`TestHeavyTasksWaitForTheirTurn` reached it for both signed calls before
the fix. Replacing that function body with a panic at entry failed the
blocked-call test before the fix and passed after it.

This avoids checkpoint work for cancelled waits and refused requests.
Argument decoding, project lookup and destination selection can still
precede admission. No maximum legitimate report size follows from these
samples. A byte policy must account for both retained arguments and
pre-admission work without silently shortening reports.

### Open copies of GoPMgr take turns (MEM-01)

Each open copy ran one large task at a time and gave it 25% of the memory, so two copies could
use twice the share. The owner [decided](../review/shared-memory-owner-decisions-2026-12-29.md) on
2026-12-29 that all open copies share one turn.

- **Turn.** The task whose turn it is in its own window also takes a lock on the file `large-task.lock`
  in the data folder (`internal/filelock`: `flock`, on Windows `LockFileEx`). If another copy has it,
  the task asks again every 100 ms. The system gives the lock back when a copy ends, also after a crash.
- **Memory.** Go keeps the memory of a finished task for the next one, and another copy cannot use it.
  With the lock alone two copies were as large as without it (table). GoPMgr now gives the memory back to
  the system before it passes the turn on.
- **What the user sees.** The notice says "In progress: A task in another open copy of GoPMgr". **Stop
  waiting**, closing the project, signing out and closing the window end the wait.
- **If the file cannot be locked,** as on some network drives, large tasks go on as before, one at a time in
  each copy, and the log says so. A turn that never comes would stop the work. The owner
  [confirmed](../review/memory-readings-owner-confirmation-2026-12-29.md) this choice on 2026-12-29.

**Stopping a batch (MR-1, 2026-12-30).** A single stop used to send the window
one waiting list per cancelled caller, still listing other stopped tasks.
The first caller to leave now removes cancelled followers together. Each caller
cleans up its own context. Only the head can release its turn.
`TestStopWaitingPublishesSurvivorsTogether` stopped three audits behind a running
report. It caught two stale updates before the fix. The single update now lists
the histogram and levelling in order. Concurrent arrivals or a change of head
can produce separate updates.

In a macOS arm64 diagnostic, hold a report turn, enqueue 256 schedule audits
one by one, then call `StopWaitingWork("")` before releasing the report.
Sum the lengths of JSON-encoded `HeavyWorkWire` callbacks during cancellation
only. At `218f6717` the queue sent 256 updates (566,913 bytes). After the fix
it sent one (48 bytes), also in three runs through `App.AuditSchedule`.
The 256 enqueue updates still totalled 571,158 bytes. These are Go payloads.
See the [subsequent native and count checks](#native-queue-delivery-mem-04) for MEM-04, MEM-07 and MEM-11.

**Stopping during handoff (MR-1, 2026-12-29).** The first local caller used to count
as running before it checked the shared lock. A stop could miss it. Now the queue
keeps that caller cancellable until it grants the turn. The grant and **Stop waiting**
use the same mutex. The file operation and window notification run outside it.
The window keeps its previous state until the check resolves, which can delay an
update on slow storage.

On macOS, `TestAWaitForAnotherCopyCanBeEnded` caught four premature running events
with a real lock held by another queue. `TestStopWaitingDuringSharedHandoff`
caught a missed stop between local promotion and the lock check. Both passed after
the repair. These tests cover parts of MEM-04, MEM-07 and MEM-11. They do not
exercise a packaged window or interrupt a blocked filesystem call. At that point queue size
and expiry remained open.

**Measured** with 50,000 tasks: two copies start the same task at the same moment, in test programs that call the
methods of `App`. Memory is the growth of both processes together, in MB. Mac: two to four runs. Ubuntu
26.04 amd64: two runs. "One copy" is the same task in a single copy.

| | One copy | Two, without the turn | Two, lock only | Two, now |
| --- | ---: | ---: | ---: | ---: |
| Levelling, Mac | 335–361 | 677–680 | 684–685 | 490–603 |
| Schedule audit report, Mac | 445–478 | 891–929 | 940 (one run) | 510–576 |
| Levelling, Ubuntu | 299–302 | 565–586 | not run | 275–312 |
| Schedule audit report, Ubuntu | 426–428 | 833–840 | not run | 404–442 |
| Time until all are done, Mac | 2.1–2.2 s | 2.3–2.6 s | 4.3–4.7 s | 4.3–4.7 s |
| Time until all are done, Ubuntu | 6.4–7.2 s | 6.9–9.6 s | not run | 12.8–14.8 s |

On Ubuntu two copies now need what one does. On the Mac they need up to 250 MB more, and two tasks that are
started together take about twice as long as before.

The first copy still held 78–286 MB on the Mac and about 100 MB on Ubuntu when the second one started. The answer
of a task is made into text for the window after its turn, and that is not counted.

| Requirement | State for this path |
| --- | --- |
| MEM-01 | Partial, as above, and now with other open copies that use the same data folder. Windows memory is [read since the same day](#the-memory-of-a-windows-computer-is-read-mem-01). Not older versions of GoPMgr, which do not know the lock, or copies of other users of the computer |
| MEM-02, MEM-03 | Partial: one large task at a time in all copies. The answer on its way to the window, and the paths outside the turn, are not counted |
| MEM-04 | Partial: the order is kept within a copy, not between copies. A copy that is suspended while it works keeps the turn; the others can stop waiting |
| MEM-05 | Partial, as before: saving takes no turn, in any copy |
| MEM-07 | Partial: the turn is given up when the task has returned or its copy has ended |
| MEM-11 | Partial: the notice was tested as a component and seen in the built application on macOS, as below, and on Ubuntu with a second GoPMgr at work ([2026-12-29 run](large-task-acceptance-run-2026-12-29.md)). NOT RUN on Windows |
| MEM-06, MEM-08 to MEM-10, MEM-12 | Unchanged. No independent human review |

MEM-T01 asks that two copies cannot both count on the same memory. The tests show that two copies do not run large
tasks at one time, and the table how much memory still overlaps when the turn passes. The run on Ubuntu saw the same with two open copies. The case as a whole has not passed. A data folder on a network drive can make two computers wait for each other.

**Tests and planted faults.** `heavy_shared_test.go` starts two copies with `NewApp` on one data folder, and
ends a wait in each way. `filelock_test.go` kills a process that holds the lock. 15 faults were planted, such as a
lock that is not given back, a path of its own for each copy, and memory that is kept. All were caught, three of
them because a test then waits until its time limit. No fault was planted in the Windows half of the lock.

**Built application.** On 2026-12-29 the application built from `235a1fcd` ran on macOS 27 arm64 with throwaway data,
while a small script held the lock in place of a second copy. **Measure this computer** waited, and the notice named
"A task in another open copy of GoPMgr". When the script gave the lock back, the measurement ran, and the script then had
to wait 5.0 s for it. **Stop waiting** ended a second wait, with the reason in the same panel. While the task waited, the
panel already said "Measuring this computer", and the notice covered part of the page below it; both were [corrected the same day](../STATUS.md) (REL-63). A second copy's process
also started on the same data folder; its window was not looked at.

### The memory of a Windows computer is read (MEM-01)

GoPMgr did not read memory on Windows, so every large task there had 1 GiB, on a small computer and on a large
one, and **Measure this computer** was off. The owner [decided](../review/shared-memory-owner-decisions-2026-12-29.md)
on 2026-12-29 that a small C function reads it.

- **What is read.** `GlobalMemoryStatusEx` gives the physical memory, how much of it is free without writing anything
  to disk first, and how much Windows still promises to programs (the commit limit).
- **What counts as free** is the lower of the last two. Windows refuses memory beyond its promise even while
  physical memory is free, and Go then ends the program. The owner
  [confirmed](../review/memory-readings-owner-confirmation-2026-12-29.md) this reading of "free" in the
  [decision of 2026-12-28](../review/heavy-work-memory-owner-decision-2026-12-28.md), whose rules now apply as on Linux.
- **What the user sees.** A large task may use 25% of the memory, at most half of what is free, and leaves 1 GB for
  saving. **Measure this computer** is available.

| Computer | Before | Now |
| --- | ---: | ---: |
| 8 GB, 3 GB free | 1,074 MB | 1,500 MB |
| 8 GB, 1.5 GB free | 1,074 MB | 500 MB |
| 16 GB, 10 GB free | 1,074 MB | 4,000 MB |
| 4 GB, 3 GB free | 1,074 MB | 1,000 MB |

These figures are worked out from the rules, not measured. A computer with little memory or little free allows
less than before.

| Requirement | State for this path |
| --- | --- |
| MEM-01 | Partial: installed and free memory on Windows. Not a limit on physical memory that Windows sets for a group of programs (a job), as in a container |
| MEM-02, MEM-03, MEM-05 | Partial, as before, on Windows now against the real memory. The estimates come from macOS and Ubuntu; on Windows only tasks of 3,000 items were compared with them |
| MEM-04, MEM-11 | NOT RUN in the built application on Windows |
| MEM-06 to MEM-10 | Unchanged |
| MEM-12 | Results are unchanged. No independent human review |

**Tests.** `TestReadAgreesWithWindows` compares the reading with what PowerShell gets from Windows through another
interface. It runs in CI on Windows Server 2025, as does `TestRunCapacitySampleMeasures`, which makes a real
import measurement of a small schedule and deletes its file. On the run for the merged
change both reported 17,174 MB installed, and 13,893 and 13,833 MB free. The commit limit left 16,647 MB, so it did not decide
the result there. The full measurement and its button were NOT RUN on Windows. No failing run and no planted faults were seen on Windows. MEM-T01 is NOT RUN as an acceptance case.

### Imports, histograms and levelling keep a chart small enough to save (MI-4)

An editor saves its chart in one call, and Wails refuses a call of more than 64 MiB. Until
2026-12-29 an import, a resource histogram or levelling could store a chart past that. It
opened, but none of its edits could be saved. The owner set
[the largest chart](../review/heavy-work-memory-owner-decision-2026-12-28.md) to what one save
can send, until a larger transfer exists.

**The rule.** Before the program stores a chart that one of these three tasks made or changed,
it counts the bytes that the editor's save of it would send (`internal/desktop/chart_size.go`).
Above 63 MiB (66 MB) the task is refused and stores nothing. The last MiB is kept for edits;
that amount is an engineering choice, not the owner's. Levelling still changes a chart that was
already past 64 MiB, because it takes nothing from it.

**The count.** The window writes a chart's data, which is JSON, as a text inside another JSON
text, so a quote in a task name takes four bytes. The number of tasks therefore cannot predict
the size. A chart built up to the limit was read back, and the call for it written by Node
24.18: 66,057,750 bytes, 362 more than the count. For an import of 40,000 tasks with links,
assignments and levelling delays the call had 9,632,522 bytes, also 362 more. The CPM, Gantt and
bar chart editors were opened on charts of 300 tasks that the backend wrote, and one value was
edited: they sent as many bytes as were stored, or two fewer. The rest of the
call is counted with the kept MiB. `<`, `>` and `&` in a name are counted at 7 bytes, as Go
stores them, and an editor sends 1, so a schedule with millions of them can be refused too early.

**What stays open.** A chart that is already larger is opened, restored and copied as before,
and its editor still explains why it cannot save. An editor can itself bring a chart to the
limit; that save is refused and the edits stay in the window. The [larger transfer](../design/chart-save-transfer.md)
needs its MR-3 approvals. A **scenario copy** takes what its chart takes since the
[change below](#scenario-copies-take-what-their-chart-takes-mi-4-mi-13), so it needs no check of
its own. The risk matrix made from a risk register is not checked: it holds
the register's own texts, which came through the same call.

| Requirement | State for this path |
| --- | --- |
| MEM-01, MEM-05 | N/A: the size does not depend on the computer |
| MEM-02, MEM-03 | Partial: the bytes of the later save are counted before the chart is stored, after it was built |
| MEM-04, MEM-11 | Partial: refused with the reason and what helps. NOT RUN in the built application |
| MEM-06, MEM-08 | N/A: no worker or retry |
| MEM-07, MEM-09 | Partial: a refusal stores no chart, keeps the chart before levelling and does not set the project's start date |
| MEM-10 | Unchanged |
| MEM-12 | Charts under the limit are stored as before. MEM-T cases were not run |

**Tests and planted faults.** `chart_size_test.go` compares the count with sizes from Node for
quotes, control characters and other scripts, checks the limit byte by byte, and runs each of the
three tasks on a chart past it. All three stored the chart before the change. 10 faults were planted in the
count, the limit and the three checks, and all were caught.

### Scenario copies take what their chart takes (MI-4, MI-13)

Until 2026-12-29 the save of a scenario copy also sent the baseline that the copy was made with,
which the backend ignores, and the data with the indentation of its text box. Project Settings
loaded the data and the baseline of every copy of every scenario to list their titles. A save
without a change wrote the copy and its baseline into the audit history twice.

Now the window drops the baseline and the indentation, the list holds titles only, a copy is
loaded when it is edited, and a save without a change is not recorded, as for charts. One
schedule of 10,000 tasks with an assignment each (2.2 MB) and its baseline (3.4 MB):

| Path | Before | After |
| --- | ---: | ---: |
| One save of the copy | 7.55 MB | 2.43 MB |
| The list of five copies in Project Settings | 31.3 MB | 1 KB |

These are the bytes of the call and of the answer, computed from what the backend returned. The
memory of the window was not measured. Only the spaces between the parts of the text change:
`JSON.parse`, used until then, can round a number of more than 15 digits and moves keys that look
like a number, so opening and saving a copy could change it. A copy that is still too large to
save says what to do, as a chart does.

| Requirement | State for this path |
| --- | --- |
| MEM-01, MEM-05 | Unchanged: opening and editing a copy takes no turn and has no limit |
| MEM-02, MEM-03 | N/A: nothing is estimated |
| MEM-04, MEM-11 | Partial: a refused save keeps the text and says what to do. NOT RUN in the built application |
| MEM-06, MEM-08, MEM-09 | N/A: no worker, retry or stored job |
| MEM-07, MEM-10 | Unchanged |
| MEM-12 | Stored data is kept as written, except its spaces. The audit format is unchanged. MEM-T cases were not run |

`json-text.test.ts`, `ScenarioChartEditor.test.ts`, `ProjectSettings.test.ts` and
`TestSaveScenarioChartDoesNotRecordAnUnchangedCopy` hold these.

### Overbooked days are not kept (MI-12)

Finding overbooked resources made a record for each resource on each overbooked day: the
day, the demand, the capacity and the tasks. Opening a chart needs only a mark on each
overbooked task, an audit the resources of each task, and the preview of splitting the names of
the resources. Nothing read the rest. A few thousand tasks that overbook people for years
have millions of such days, and opening their chart takes no turn and has no limit.

Since 2026-12-29 `kernel.DetectOverallocations` marks the tasks and hands each day to its
caller, which keeps what it needs. The growth of the process on the Mac, one new process for
each reading (4,000 tasks, 12 million booked days):

| Task | Before | After |
| --- | ---: | ---: |
| Open and lay out the chart | 2,935 MB, 1.1 s | 12 MB, 0.3 s |
| Schedule audit | 2,658 MB | 25 MB |
| Calendar export | 2,650 MB | 16 MB |
| Preview of splitting | 2,319 MB | 241 MB |
| Combined report with the audit | 2,504 MB | 75 MB |

On Ubuntu 26.04 amd64 the same chart took 18 MB to open and 17 to 231 MB for the others; it was
not measured there before the change. An ordinary schedule of 50,000 tasks takes about as much as
before, because few of its days are overbooked.

**Estimates.** They counted these records, and large schedules would have stayed refused. The five
tasks were measured again on the twelve schedules and both computers, and
[their numbers](#the-memory-share-for-every-large-task-mr-1) cover the highest readings with a tenth to spare.

**Results are unchanged.** The hand-worked cases, the frozen earlier detector and the two other
reference detectors compare every record and mark as before. `TestOverbookedDaysAreNotKept` checks the
memory of a schedule of 18,000 overbooked days. 9 faults were planted. Four were missed at first,
in how the audit and the preview name each resource once, which no test had covered; two tests
now do.

| Requirement | State for this path |
| --- | --- |
| MEM-02, MEM-03 | Partial: opening and laying out a chart still has no limit, but overbooked days no longer add to it |
| MEM-04 | Partial: fewer long schedules are refused |
| MEM-01, MEM-05 to MEM-11 | Unchanged |
| MEM-12 | Results are unchanged. MEM-T cases were not run |

### Finding a drawing's items by ID (MI-9, MI-10)

Opening 10,000 tasks in the CPM editor needed more than 12 GB in the web view. For each
of its two ends, a link searched the list of all tasks. That list was `$state`, so Svelte
recorded every task that each link had read, and memory grew with links times tasks. The
Gantt editor did this for bars, table rows and link names, and four other editors for
their links.

Since 2026-12-28 each drawing builds one index by ID and takes both ends from it. A layout
is only ever replaced whole, so it is held in `$state.raw`. The drawing itself is the same.

**Measured** in a page that mounts the real editors with a stand-in for the backend, in a
WKWebView on the reference computer (macOS 27), before at `04b807b2` and now at
`e1097cfa`. Highest memory of the web process in MiB and the time until the drawing was
there, three runs each. The 10,000 tasks before were opened once, while other work ran, and
stopped at the limit of the measurement. The page is not in the repository.

| | Before | Now |
| --- | ---: | ---: |
| CPM, 1,000 tasks | 481–503, 0.5 s | 214–233, 0.2–0.3 s |
| CPM, 2,000 tasks | 1,055–1,071, 1.5–1.6 s | 378–403, 0.3–0.5 s |
| CPM, 10,000 tasks | stopped at 6,000 | 1,198–1,208, 1.4–2.1 s |
| Gantt, 1,000 tasks | 818–827, 1.0 s | 352–356, 0.4–0.6 s |
| Gantt, 2,000 tasks | 1,742–2,357, 3.4–3.7 s | 597–621, 0.8–1.0 s |
| Gantt, 10,000 tasks | not run | 2,252–2,317, 4.8–8.5 s |

One run at 2,000 tasks with the index alone gave 423 MiB for CPM and 612 for Gantt, so the
index makes most of the difference and `$state.raw` little.

**In the app** (unsigned local build at normal speed, throwaway projects, one run each), the
CPM editor's web process, after opening and at its highest:

| | Before | Now |
| --- | ---: | ---: |
| 2,000 tasks | 837 MB, 1,094 MB | 271 MB, 365 MB |
| 10,000 tasks | over 12 GB, not drawn after 45 s (earlier run, slowed) | 1,081 MB, 1,144 MB, drawn |

`drawing-lookups.test.ts` opens a chart in each of the six editors and counts how often an
item's ID is read: four times the items may not take six times the reads. All six failed
before. It cannot see a search through the editor's own document, which is how the Gantt
table and link names searched; for those the measurement is the evidence.

| Requirement | State for this path |
| --- | --- |
| MEM-01 to MEM-05 | N/A for this change: it removes work and adds no queue or limit. Opening a chart is not admitted or counted |
| MEM-06 to MEM-10 | N/A: no worker, retry or stored state |
| MEM-11 | A large schedule opens sooner. Nothing else is visible |
| MEM-12 | No MEM-T case was run |

NOT RUN: the app with a Gantt chart, the web views on Ubuntu and Windows, and an 8 GB
computer. **Open:** the drawings still contain what is out of view (for CPM, PERT and
network see the next section), and the Gantt editor builds every row, link and bar. A separate model, not an independent human, reviewed the plan.

### Drawing the visible part of a diagram (MI-9)

The CPM, PERT and network editors share one drawing. With items found by ID it still held
every task and link: 83,356 page elements for 10,000 tasks. Since 2026-12-28 it holds only
what lies in the window or within one window of it on each side, and follows scrolling in
steps of half a window. The first and the last task, the selected one, and the focused one
with its two neighbours are always there, so Tab and Shift+Tab reach every task in order.

**Measured** in the same page on the same computer, now at `5161f796`, three runs each
except where the table says one. Highest memory of the web process in MiB:

| CPM | Items by ID | Visible part |
| --- | ---: | ---: |
| 2,000 tasks, opened | 378–403 | 222–226, 0.2 s |
| 10,000 tasks, opened | 1,198–1,208 | 446–470, 0.6 s |
| 10,000 tasks, scrolled from corner to corner and back | 2,125 (one run) | 986–1,015 |
| 50,000 tasks, opened | not run | 1,817, 2.7 s (one run) |

While the page scrolled, the drawing never held more than 4,037 elements.

**In the app** (unsigned local build, macOS 27, throwaway project with 10,000 tasks) the web
process took 344 MB after opening in one run and 250 MB in another, instead of 1,081. After
the steps below it had reached 707 MB and was back at 174. Seen there: tasks and links
appear after a jump far down and to the far right; Tab and Shift+Tab move from task to task
and scroll to them; Connect, a jump down and a click stored the link; a clicked task is
marked; after two clicks on a task, **+ Node** keeps the new task selected (REL-58).

`LayeredDiagram.test.ts` covers what is drawn, scrolling, the tab order and links that cross
the window. Of 13 planted faults the tests caught 11. The other two left out the comparison
of the area's left or top edge, which moves together with its right or bottom edge unless a
resize happens to cancel the move out.

| Requirement | State for this path |
| --- | --- |
| MEM-01 to MEM-05 | N/A for this change: it adds no queue or limit. Opening a chart is not admitted or counted |
| MEM-06 to MEM-10 | N/A: no worker, retry or stored state |
| MEM-11 | Partly: **a screen reader that browses the diagram finds only the tasks that are drawn.** The user guide says so. No screen reader was run |
| MEM-12 | No MEM-T case was run |

NOT RUN: PERT and network charts in the app, the web views on Ubuntu and Windows, and an
8 GB computer. **Open:** the memory for 50,000 tasks, and an agreed limit for an open chart.
A separate model, not an independent human, reviewed the plan and the code.

**Correction, 2026-12-29 (REL-60).** This change broke the diagram of every chart without links, because
the backend sent `null` for an empty list of links. The tests, the measurements and the check in
the app had used charts with links, or lists written by hand. The nine drawing editors were then
opened on layouts that the backend wrote for charts with no tasks, with one task and with a stored
`null`: 9 of 27 failed with the layouts from before the fix, and none after it. In the app, a CPM and
a Gantt chart without links are drawn, and a first task can be added to an empty Gantt chart.

### Drawing the visible part of the Gantt editor (MI-10)

The Gantt editor built a table row, a bar and a list entry for every task and link: 239,215
page elements for 10,000 tasks. Since 2026-12-29 its table, its bars and its list of links hold
only what is in the window or within one window of it, as the CPM diagram does. The first and
last row, and the focused one with its two neighbours, are always there. The table tells
assistive technology how many rows it has and the number of each row.

The two lists for a new link still hold every task. Their tasks are now in a group, because
WebKit goes through a whole list again for each option that is added to it directly: 10,000
took 3.8 s, and 0.03 s in a group.

**Measured** in the page used for MI-9, on the reference computer at `741d346b`, two runs each
except where the table says one. Highest memory of the web process in MiB, and the time until
the chart was there:

| Gantt | Everything built (`538eeb5a`) | Visible part |
| --- | ---: | ---: |
| 1,000 tasks, opened | 352–356 | 118, 0.2 s |
| 2,000 tasks, opened | 597–621 | 161–163, 0.2 s |
| 10,000 tasks, opened | 2,348 (one run), 6.3 s | 401–402, 0.9 s |
| 10,000 tasks, scrolled from corner to corner and back | not run | 1,484–1,568 |
| 50,000 tasks, opened | not run | 1,378–1,379, 10.9 s |

The page held 21,297 elements for 10,000 tasks, of which about 20,000 are the options of the
two lists.

**In the app** (unsigned local build, macOS 27, throwaway project), highest memory of the web
process, one run each except where the table says two:

| Gantt | Everything built | Visible part |
| --- | ---: | ---: |
| 10,000 tasks, opened | 17 GB after about half a minute, not drawn, stopped | 258 and 280 MB (two runs) |
| 10,000 tasks, after the steps below | not reached | 404 and 426 MB (two runs) |
| 50,000 tasks, opened after the 10,000 | not run | 741 MB |

Why the old editor needed so much more in the app than in the measuring page was not examined.
The app was read through its accessibility tree meanwhile, and the page was not.

Seen in the app with 10,000 tasks: names, bars and link lines side by side after dragging the
scroll bar to about row 370; names further down, at about rows 2,380 and 5,290; the list of
links at the end; a changed name at about row 2,380, and one near the top that was still there
after reopening; Tab from a box that was scrolled out of view goes to the
next box and scrolls to it; a list for a new link opens, takes typed letters, and the new link
is stored. In the measuring page, at four places between the first and the last row, every
visible row had its bar within 2 px of its middle, and the table was as high as all its rows.

`GanttEditor.test.ts` and `GanttBars.test.ts` cover what is built, scrolling, editing after
scrolling and the tab order. Of 27 planted faults the tests caught 26 at first. The other one
deleted the wrong link when a gap stood before it; a test now does that.

| Requirement | State for this path |
| --- | --- |
| MEM-01 to MEM-05 | N/A for this change: it adds no queue or limit. Opening a chart is not admitted or counted |
| MEM-06 to MEM-10 | N/A: no worker, retry or stored state |
| MEM-11 | Partly: **a screen reader that browses the editor finds only the rows and links that are built.** The user guide says so. No screen reader was run |
| MEM-12 | No MEM-T case was run |

NOT RUN: the web views on Ubuntu and Windows, and an 8 GB computer. **Open:** the memory for
50,000 tasks and an agreed limit for an open chart. The activity, cause and effect, WBS and
workflow editors still build everything, which was
[measured the same day](#the-diagram-editors-that-build-everything-mi-10).

### The diagram editors that build everything (MI-10)

The activity, workflow, WBS, cause and effect and fishbone editors build every item. They were
measured on 2026-12-29 to decide whether they should build only the visible part, as the CPM and
Gantt editors do. **They stay as they are**, for two reasons:

- With 2,000 items they need about what the Gantt editor needs for 2,000 tasks with only its
  visible part built (161–163 MiB).
- The higher figures come from scrolling, and building less would lower them little. The same
  drawings with all but about 20 of their parts removed reached between 88% and nearly 100% of
  the same peak.

Building only the visible part would also have a price: a screen reader finds only what is built.

**Sizes.** The items of these charts are typed one by one: no import or generator makes them, and
the templates create them empty or with one item. No real projects were surveyed. The sizes from
200 to 1,000 stand for large hand-made charts, and 2,000 and 10,000 are there to show the trend.

**Measured** in a page that mounts the real editors with a stubbed backend, on the reference
computer at `54c0cd1b` (fishbone with the change below). The charts are made up and were laid out
by the real `charts.Layout`. Highest memory of the web process in MiB, two runs each. "Opened"
includes selecting and changing an item. "Scrolled" is one pass from end to end, a window at a
time, in 0.2 to 5 s:

| Items | 200, opened | scrolled | 500, opened | scrolled | 1,000, opened | scrolled | 2,000, opened | scrolled |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| WBS | 57 | 142 | 82 | 299–304 | 113–114 | 351–354 | 156–158 | 412–414 |
| Cause and effect | 79–81 | 157–158 | 94–97 | 365–367 | 123–124 | 727–728 | 145–147 | 910–913 |
| Workflow | 71–72 | 136–137 | 96 | 302–303 | 116–117 | 456–457 | 157–158 | 507 |
| Activity | 86–87 | 225 | 115–116 | 515–520 | 134 | 785–792 | 186–190 | 849–854 |
| Fishbone | 90–92 | 164 | 111–114 | 360–361 | 124–125 | 671–677 | 175–176 | 975–979 |

About three seconds after scrolling, every one was at or below what it took to open. Opening took
up to 0.2 s, and no frame took longer than 63 ms while an edit was laid out again. With 10,000
items, one run each, opening took 437–663 MiB and 0.4–0.8 s.

**What scrolling costs.** The parts were removed from the page after opening, so the editor still
held its data. One run each with the parts removed, highest memory in MiB:

| Drawing | As built | All but about 20 parts removed |
| --- | ---: | ---: |
| WBS, 500 items | 299–312 | 285 |
| WBS, 2,000 items | 412–415 | 367 |
| Cause and effect, 500 items | 365–367 | 358 |
| Workflow, 500 items | 302–303 | 299 |
| Activity, 500 items | 515–521 | 518 |
| Activity, 2,000 items | 849–855 | 830 |
| Fishbone, 500 items | 356–361 | 349 |

So this memory mostly follows the area that passes by and not the items on it.

**Since REL-61** the diagram scrolls in an area of its own beside the panel, not with the whole
page. Scrolling through a tall diagram then takes about half as much, and through a wide one (WBS)
about the same. Same measuring page, highest memory in MiB; two runs for the activity diagrams with
500 and 2,000 items, one for the others:

| Drawing | Page scrolls (above) | Diagram scrolls | Diagram scrolls, all but about 20 parts removed |
| --- | ---: | ---: | ---: |
| Activity, 500 items | 515–520 | 272–273 | 272 |
| Activity, 1,000 items | 785–792 | 415 | not run |
| Activity, 2,000 items | 849–854 | 472–473 | 449 |
| Cause and effect, 1,000 items | 727–728 | 412 | not run |
| Workflow, 1,000 items | 456–457 | 341 | not run |
| WBS, 1,000 items | 351–354 | 343 | not run |

The fishbone editor has no such figure: what was tall there is the list of causes in the panel,
which now scrolls on its own and was not scrolled in this run.

The Gantt editor still scrolls with the page. In an area of its own it lost rows in the app: when
its scroll bar was dragged quickly and let go while moving, WebKit showed the new place but told the
page the one before it (2 of 5 drags), so the rows for the place shown were not built. With the
page scrolling, 15 such drags left no row out.

The editors with an area of their own were dragged in the same way in the app, and showed no such
fault:

- CPM, 6,000 tasks, which also builds only the visible part: no item was missing after 22 drags
  downward and 6 sideways, and in the 22 the reported and the shown place agreed.
- Activity, 500 items: after 13 drags that ended far down, a click on an item selected the item
  shown there. The other 8 ended near the top or were followed by a click on an empty place.

**In the app** (unsigned local build with the change below, macOS 27, throwaway project), memory
of the web process in MB, one run each:

| Chart | Open, at rest | Highest while the scroll bar was dragged | At rest after it |
| --- | ---: | ---: | ---: |
| Activity, 500 items | 81 | 192 | 82 |
| Activity, 2,000 items | 157 | 401 | 166 |
| WBS, 2,000 items | 202 | not known, at most 401 | 142, in a narrower window |

Opening needed about what it needs in the page, which the old Gantt editor did not, and reading
the window through its accessibility tree did not change that. The scrolling figures cannot be
compared with those of the page: the bar was dragged to the end and back to the middle in about
twelve steps, so most of the drawing was never on the screen.

**Changed:** the fishbone editor followed every value of its layout, which it only replaces whole.
It no longer does (`$state.raw`), as in the other four. Opening 2,000 items went from 209–210 to
175–176 MiB. No test was added: nothing that a user can see changed, and `FishboneEditor.test.ts`
still covers the drawing.

MEM-01 to MEM-12 are as for the Gantt editor above, except MEM-11: here everything is built, so
a screen reader can reach it. No screen reader was run.

NOT RUN: the web views on Ubuntu and Windows, an 8 GB computer, and the cause and effect,
workflow and fishbone editors in the app.

### Password settings (MI-6)

Since 2026-12-28, `auth.VerifyPassword` refuses a stored hash that asks for
more memory, passes, threads or key length than GoPMgr has ever written
(64 MiB, 3, 4 and 32 bytes, unchanged since the first commit). One check
therefore uses at most the 64 MiB that a new hash uses. All callers go through
this function: sign-in, first sign-in, password change, new recovery codes and
a reset with a recovery code. Keys that encrypt data use fixed settings.

Each limit has a test row one step above it that must be refused with no
Argon2id work, and removing any one limit fails the test. No memory was
measured, and nothing limits how many checks run at once. No profile or budget
is approved, so this makes no qualification claim. The plan and the change were
reviewed by a separate model, not by an independent human.

### Metadata-only chart lists (MI-3)

Dashboard, Chart Picker, Report Composer and scenario source selection use
`ListChartSummaries`. It selects chart ID, title, kind and the existing
updated timestamp, scoped to the open project. It preserves server-side
kind filtering and chronological ordering for current and legacy databases.
The full-chart endpoint still supplies data and configuration to its callers.
The baseline reads are covered below.

The SQLite fixture verifies ordering and isolation in both schema shapes. It
also proves metadata stays readable when a nullable body would fail a full
row scan. The App test checks that the open project's chart is listed and
another project's charts in the same file stay out. The signed-out method
sweep and four rendered component suites cover endpoint routing, selection
and stale responses. The generated bindings and code map include the new
method.

An encrypted project probe with eight 1 MiB chart bodies on macOS 27.3.1
arm64 and Go 1.27.5 encoded 8,390,945 bytes through the full endpoint and
1,001 bytes through the summary endpoint. IDs, metadata and list order
matched. This compares JSON payload sizes at the Go boundary. It leaves
SQLite page I/O, installed-webview latency, and process peak memory unmeasured.

### Document lists and the administrator's view (MI-13, 2026-12-29)

The Dashboard and the report composer read the text of every document to show titles, kinds,
versions and states. They now use `ListDocumentSummaries`, which reads those columns only. The
administrator's view of another account's project loaded every chart, histograms included, to show
the schedules, and every document's text to list titles. It now reads the two lists and then one
schedule at a time.

`TestListDocumentSummariesKeepProjectKindAndTimestampOrder` checks project, kind and order in
both schema shapes, with a document whose text is missing. `TestAdminViewLoadsOnlyWhatItShows`
views a project with a 4 MiB histogram and a 4 MiB document, and each view must allocate less than half
of either. With 24 MiB each view had allocated 25 MB before the change. Six faults were planted and caught. The web view was not measured.

`ListCharts`, `ListScheduleBaselines` and `ListDocuments` are no longer methods of the app: no
window called the first two, and the third has no caller left. The tests that used them read the same records
through the methods that remain.

### Scoped baseline reads (MI-3)

CPM and Gantt use the count for the chart they display. The picker and
schedule audit use ID, name and timestamp only. The combined report takes
availability and provenance from the same project-scoped metadata result.
Default comparison loads one body. The picker and default comparison sort
by stored timestamp descending, with ascending row ID for ties. Explicit
selection and the existing full-body list retain their contracts. Older
writable projects use the existing timestamp retrofit.

The database fixture checks ownership, missing rows, timestamp ties and
unreadable bodies. App fixtures exercise the project boundary and combined
report provenance. Both rendered editors reproduced a comparison against
the new route ID while still showing the old chart. The corrected editors
scope count, picker, creation and comparison to the loaded chart. Stale
count responses are covered separately. The independent reviews also checked
ordering, SQL errors and chart lifecycle. The layered shell registers autosave
before its first layout, rebases the clean snapshot only for an accepted
initial layout, and discards layout responses after unmount. Real-autosave
regressions caught both an unwanted write after normalization and an
autosave entry restored after unmount.

In a local encrypted fixture with eight 1 MiB baseline bodies, the legacy
Go JSON response measured 8,390,648 bytes, metadata measured 912 bytes, and
the count measured 1 byte. These measurements cover response size.
Packaged WebView behavior, disk I/O, peak memory, and application-wide
memory admission still require their own evidence.

### Streamed audit repair evidence (MI-2)

The existing audit repair export now writes each event directly to the
private staging file. One ordered SQL cursor supplies the raw rows and their
verification result. Verification records the first invalid event and retains
the last valid hash. The export continues through later rows. A later scan or
staging write error prevents publication through the existing private no-replace
export path. Existing JSON fields and meanings are preserved. The verification
object is written after the events array.

The project and session are checked after destination selection and again
after serialization, before the publisher syncs and publishes the file. The cursor stays open during
output, so a slow destination can
extend SQLite's read snapshot and retain WAL pages during concurrent saves.
The application lock is released before choosing the destination, scanning
or writing. The shared destination preference and filesystem publication
retain their existing behavior.

The focused tests cover destination selection before an unreadable row,
discarding staged output after a late scan failure, and keeping rows after
the first invalid event. Run
`python3 scripts/native-go-env.py go -- go test -race ./internal/db ./internal/desktop -run 'Test(AuditRepairEvidence|ExportAuditRepairEvidence|ListAuditEvents|VerifyAuditChain)' -count=1`.

A macOS race probe appended an event while the cursor was reading. The
export callback saw the two original row IDs, and verification retained the
second event's terminal hash. A subsequent read saw all three events.

A paired macOS 27.3.1 arm64 probe with Go 1.27.5 exported 64 rows containing
1 MiB each, in addition to the project's initial event. The injected rows start at sequence 1000,
so verification stops at the first gap while the export still writes the full damaged history. Both
outputs measured 67,144,677 bytes. Peak process RSS measured by
`/usr/bin/time -l` was
449,347,584 bytes before the change and 179,765,248 bytes with streaming.
Each run includes fixture setup. These measurements exercise one workload.
Memory still depends on the largest row and its encoding, plus SQLite's
cache. No new global admission, disk reservation, cancellation deadline,
native dialog qualification, or workload capacity is established here.

### Large project archive restore (PROJ-07)

Backup could report success while restore refused any project snapshot over
1 GiB. The restore path now checks the destination's available space before
decoding the selected project. If the query fails, restore retains the 1 GiB
ceiling. The combined-entry allowance still charges up to 1 GiB for the selected
project and charges all other entries in full. Metadata and certificate limits
remain in force. The space reading describes one instant. It does not reserve
disk space or include later database migration writes.

The database-layer tests check a 1,073,741,825-byte synthetic snapshot
against an independently computed digest, rejection before decoding when
its declared size cannot fit, and the combined limit on an archive with both
project entry names. Run them with
`GOPMGR_TEST_LARGE_RESTORE=1 python3 scripts/native-go-env.py go -- go test ./internal/db -run TestRestoreArchivalBundle -count=1`.
The opt-in test needs more than 1 GiB of available disk space. This suite
also includes existing CRC/decoded-size, digest, and publication tests.
With Go 1.27.5, the focused suite passed on macOS 27.3.1 arm64 and Ubuntu
26.04.1 amd64. The large restore failed with the old fixed ceiling, the
insufficient-space case failed with the old generic size error, and the
combined-limit test failed when the selected project's charge was omitted.
The macOS race run also exercised desktop restore tests. The Windows
space-query helper cross-compiled for amd64. Its runtime path is unverified.

The desktop service test uses the normal encrypted project writer and
backup path, with 36 chart saves. On macOS 27.3.1 the former limit refused
the 1,233,784,832-byte snapshot and left the projects directory empty.
With the restore-space check, the same-size project appeared in the picker
list, opened under the same account, and retained its encryption, project ID,
and final chart revision and contents on macOS 27.3.1 arm64 and Ubuntu
26.04.1 amd64 with Go 1.27.5. Run with
`GOPMGR_TEST_LARGE_RESTORE=1 python3 scripts/native-go-env.py go -- go test ./internal/desktop -run '^TestRestoreLargeEncryptedProject$' -count=1 -v`.
Use a disk-backed temporary directory with at least 6 GiB free.

A macOS 27.3.1 test used a 96 MiB HFS+ disk image. A separate writer filled
the volume after restore created its staging file. The destination write
returned ENOSPC. Restore left neither the destination nor its staging file
and left the other writer's file at its original size. After removing that file, the same
archive restored byte-for-byte. The original implementation passed those
checks but failed the test's recovery-message assertion. It now tells the
user to free disk space and retry. A separate run that disabled staging
cleanup failed because the partial file remained.

To reproduce, mount a disposable disk image of at most 128 MiB with at least
8 MiB free. Keep the archive and Go temporary directory on the host volume.
Run `GOPMGR_TEST_RESTORE_VOLUME=/path/to/mount python3 scripts/native-go-env.py go -- go test ./internal/db -run '^TestRestoreArchivalBundleCanRetryAfterDestinationFills$' -count=1 -v`.
The test fills the disposable volume and removes its own temporary files.

The encrypted fixture has the current SQLCipher schema. Packaged UI,
migration of a large older project, other filesystems' late disk-full
behavior, and application-wide MEM acceptance remain open.

### MI-4 import-to-save boundary (2026-12-27)

The source revision was `f75fbbdab43897181bf6d2e63e29f015e3845541`, with
Go 1.27.5 and Wails Go and JavaScript runtime 3.1.0. A disposable project
imported a 17,797,885-byte MSPDI file through the production file import
with a synthetic picker. The default task limit accepted 10,000 independent
tasks. Each name contained 1,700 literal ASCII quotes to exercise nested
JSON escaping. This fixture establishes that import and save limits can
disagree. The inventory's original task-count estimate remains unmeasured.

| Check | Local result |
| --- | --- |
| Import and backend chart read | All 10,000 tasks were present, the last label matched its source, and chart JSON measured 34,477,812 bytes. |
| Ordinary HTTP limit | A 67,108,864-byte body reached JSON validation. Adding one byte returned HTTP 413 before parsing. |
| Pinned JavaScript runtime to Go HTTP handler | A small control reached binding lookup. The handler returned HTTP 422 with “assembled body too large” on chunk 129 of the edit. The client had sent 67,633,152 bytes through that chunk and stopped on refusal. The harness left the App service unregistered. |
| Stored state | A separate small chart saved and read back through the App methods. After refusal, an in-process reread returned the original imported chart byte for byte with revision 1. |

The probe returned the same byte counts and outcomes on macOS 27.3.1 arm64
and Ubuntu 26.04.1 amd64, with Node and the Wails HTTP handler on loopback. That loopback test did not exercise a native window or reopen the database. The probe measured request bytes for
part of MEM-02 and confirmed the stored revision and content for part of
MEM-09 and MEM-12. Full envelope, recovery and qualification cases remain
open.

On 2026-12-27, `saveVersionedChart` began translating the two known
Wails size errors into guidance to keep the editor open and copy changes
elsewhere. In `frontend`, run `npx vitest run src/lib/chart-conflict.test.ts`.
With SaveChart rejecting once for each error in separate cases, the real
autosave registry reports failure, keeps the editor dirty without a conflict
and retries the latest content. The simulated retry accepts a small edit.
This adds MEM-09 failure handling evidence. It does not establish that the
original oversized chart can be saved or that a draft survives closing.

A follow-up on 2026-12-27 found that Gantt converted the refusal to
`false`, leaving Save and Continue with a generic error. Registered saves
now propagate the failed write's error after updating the inline alert.
Run `npx vitest run GanttEditor.test.ts` in `frontend`. The mounted editor
test adds a task, observes the inline warning and pending navigation error,
then checks that retry submits both tasks and allows navigation. It uses
real autosave and navigation state with a simulated desktop bridge.

The dashboard opens MSPDI imports in CPM. On 2026-12-27, the shared
layered editor began forwarding `ChartTooLargeError` to autosave so that
Save and Continue retains the same guidance as the inline alert. Direct
writes still return a boolean. Run `npx vitest run failed-save.test.ts`
in `frontend`. With a simulated bridge, the mounted CPM test adds a node,
checks the refused navigation, cancels navigation and verifies the pending
node reaches the next successful save. Packaged checks should start in CPM.

#### Native transport and fresh-process readback (2026-12-27)

A diagnostic built from `d42c29e0` used a Wails window with local JavaScript
and registered App methods on macOS 27.3.1 and Ubuntu 26.04.1 (Xvfb,
WebKitGTK 2.52.6). To repeat, import the quote-heavy fixture above into a
disposable project, retain the returned chart and create a separate one-node
control. From the window, use the pinned runtime's ByName to read and rename
the control, then read the imported chart, append ` edited` to the first
node label and submit the reserialized chart through App.SaveChart.

Both windows returned the updated control and reported
`Invalid runtime call: assembled body too large` for the large edit. After
process exit, a separate process opened the same database. On both hosts
the entire imported chart matched the pre-edit record at revision 1
(34,477,812 data bytes). The control matched the expected rename at
revision 2, excluding its generated update time.

Ubuntu logged a session-bus warning. Only Ubuntu emitted the explicit
database-close marker. The readback establishes persisted state after exit,
without establishing graceful shutdown on macOS. The diagnostic used a
custom entry point and bypassed the application lifecycle middleware and
editor UI. Packaged navigation, draft retention, crash recovery and a
successful oversized save remain open.

The arithmetic model shows the retained quote bytes alone exceed the
request limit with four wire bytes per quote and a nonnegative remainder.
Rocq kernel-checked the model. Removing the outer escaping cost invalidated
the proof. The runtime probe independently measured the transmitted prefix.

#### A3.1 changed-update experiment

On 2026-12-27, disposable copies of `b1d02dc2` exercised a title edit
on the small control and the quote-heavy chart above. The harness seeded
a plain project at revision 1 and kept a temporary key in the parent.
Separate processes rejected an AES-GCM checkpoint marked incomplete
(half the input) and a bit flip in a sealed checkpoint. Recovery of the
intact seal returned the exact serialized edit.

The instrumented Go save inserted an operation, chart ID and revision
receipt inside the audited transaction. Exiting immediately before commit
left the original chart and zero update events or receipts on fresh open.
Exiting after commit before reply yielded the edited chart at revision 2,
one matching receipt and one update event. The reader checked selected
before fields and the full decoded after record. Omitting the receipt on
the small macOS control correctly failed with one event and zero receipts.

All figures are bytes from one run per case. RSS is the largest child
high-water mark across phases, excluding the parent. Files sum logical
lengths in the project directory including the checkpoint just after
the post-commit exit, before readback.

| Host | Snapshot | Maximum child RSS | Files |
| --- | ---: | ---: | ---: |
| macOS | 1,340 | 19,890,176 | 542,360 |
| macOS | 68,579,079 | 2,326,757,376 | 482,704,523 |
| Ubuntu | 1,340 | 160,415,744 | 542,360 |
| Ubuntu | 68,579,079 | 2,051,547,136 | 482,704,523 |

This whole-buffer baseline provides partial MEM-02 and MEM-09 evidence.
It sets no budget. Measure staging, audit serialization, commit and readback
separately before selecting bounds. Whole-app peak memory, peak disk use,
encrypted projects, durable key custody, power loss, create, replay,
concurrency and the packaged editor remain unqualified.

#### A3.1 phase measurements (2026-12-28)

On source `3cbba557` with Go 1.27.5, two runs per host and size repeated
the disposable experiment above. All retained the exit and fresh-open
checks. The table gives the two large runs in order, in decimal MB.
Each cell reports cumulative process RSS high-water marks at that point
(Getrusage self). Seal, recovery before the committed update, the writer
and fresh verification run in separate children.

| Phase | macOS arm64 | Ubuntu amd64 |
| --- | ---: | ---: |
| Seal | 296.2 / 296.0 | 264.8 / 264.9 |
| Recover | 225.7 / 225.7 | 505.2 / 505.2 |
| Writer before chart audit JSON | 460.1 / 461.3 | 539.7 / 539.6 |
| Writer after chart audit JSON | 525.8 / 527.1 | 539.7 / 539.6 |
| Writer after audit append | 2329.9 / 2072.3 | 2050.8 / 2050.5 |
| Writer after commit | 2329.9 / 2072.4 | 2050.8 / 2050.5 |
| Fresh chart read | 85.1 / 84.9 | 539.7 / 539.6 |
| After audit and receipt checks | 532.4 / 532.8 | 539.7 / 539.6 |

Linux readings can include pre-exec parent memory. Even the small control
loads both fixtures in the parent. Short children escaped some process
samples (5 to 11 of 11 observed). Summing parent and child RSS can count
shared pages twice. These samples cannot establish a whole-app budget.

The committed update allocated 2487 to 2771 MB of Go heap cumulatively
during `appendAuditEventTx` across the four large runs (TotalAlloc deltas,
excluding native allocations). Two additional macOS runs isolated the
largest allocation interval inside that call. In both, the high-water
mark rose from 912 to 2055 MB across `eventHash`, with 1732 MB allocated,
then reached 2330 MB after insertion. This includes payload serialization
and concatenation. Compare incremental hashing against the existing exact
audit bytes and historical chain fixtures before considering adoption.
Production saves and the MR-3 gates remain unchanged.

### KRN-05 histogram point colors (2026-12-04)

The owner approved scalar point fill and stroke colors for unflagged layouts
on the Cartesian configuration path. Previously, each series sent Chart.js
two arrays of repeated colors. A layout with flags still uses indexed colors
for every series. Pie and Pareto use their existing configuration paths.

The paired macOS desktop diagnostic recorded at `a63e1dfc` compared 18
array/scalar pairs with animation disabled. At 128 resources × 720 days,
the median paired reduction from mount to `afterRender` was 123 ms.
It compared series data, resolved point colors and canvas pixels. This
measurement applies to the diagnostic fixture and build.

The production configuration tests cover missing and empty flags, mixed
bars and lines, area fills and indexed colors in flagged layouts. A local
Chart.js comparison against the original configuration at `0f958f9b`
matched the full canvas and resolved point and hover colors across six layouts
and both theme palettes in Chromium and macOS WKWebView. Both renderers
also displayed the flagged point's reason in its tooltip.

KRN-05 remains open. The backend still builds schedule-wide series and the
frontend still draws every resource-day.

#### Native histogram memory diagnostic (2026-12-04)

A local Wails bundle derived from `145f838f9eb36a4ea0309ad7aa90e6582e908436`
ran on an Apple M4 with 32 GB RAM, macOS 27.2.1 and Go 1.27.4. The scratch
entry point drove the existing Save, Generate and Layout bindings and
mounted the production `StatsChart` with its normal animation. The Go
patch only logged phase markers. The renderer and configuration builder
matched the base commit. The bundle was ad hoc signed and ran through
`scripts/launch-isolated-native.sh` in three fresh profiles.

Each run verified a 128-resource × 720-day synthetic schedule, all 256
demand and capacity series, the 392,307-byte saved payload and 394,036-byte
layout payload. The visible 960 × 380 canvas at DPR 1 rendered with scalar
point colors. The window started focused in all three runs and had lost
keyboard focus by `afterRender` in run 13.

The sampler queried macOS `proc_pid_rusage` for physical footprint. It
summed the app and three newly observed WebKit processes (WebContent, GPU
and Networking) at each complete sample. Attribution used a stable
prelaunch inventory, process start identifiers and return to the original
inventory after cleanup. The sum is a process accounting metric. Shared
memory and services outside these four processes prevent interpreting it
as unique system RAM. The pre-generation baseline is the median of the
one-second sample window after the source chart was saved.

| Run | Baseline sum (MiB) | Peak sum (MiB) | WebContent at peak (MiB) | Peak phase | Samples / longest gap |
| --- | ---: | ---: | ---: | --- | --- |
| 13 | 314.4 | 928.3 | 627.6 | Render | 549 / 39.3 ms |
| 14 | 313.1 | 1,011.1 | 702.4 | After render through close | 588 / 44.9 ms |
| 15 | 260.6 | 1,059.4 | 757.4 | After render through close | 578 / 57.9 ms |

WebContent accounted for 67.6–71.5% of the observed peaks. All three peaks
occurred after chart mount. Generation and layout had only one to three
complete samples per phase, so those intervals can hide shorter spikes.
Memory pressure, other platforms, an unmodified installed build and full
MEM-T02/MEM-T12 qualification were outside this diagnostic. The values
do not establish a capacity limit or isolate animation's contribution.

The bundle was built with `make build` and verified with
`codesign --verify --deep --strict`. The executable hash was
`a0be75d5dbb55e1dfa6e70ad522ea6c8df3ea284ce049cb4e6277ae7ee8c5e1d`.
Earlier attempts were excluded for a focus requirement or a sampling gap
above 120 ms. The final sampler inventories helper processes separately
from the footprint loop and records focus separately from visibility.

| Retained diagnostic artifact | SHA-256 |
| --- | --- |
| `diagnostic.patch` | `3ec668f0aa6136aa0c83ccadb220cf9b114580ef23ea9124c76d53855603e0bc` |
| `capture.py` | `1237d1f9d4b602b2232b2024f8019947db75eda9777f7a97d2193d0a0fae41f8` |
| `activate.swift` | `330a473c1371d3d1d31dc64df798c0841c20e984e738b9cceb057e697bbf0cbd` |
| `run-13.json` | `ad1a9dc048417654637a989e21bcd8c124fd73a65e27bd6bf035a1c092e42d03` |
| `run-14.json` | `28fa84652e8f3c7168eb6dbd9c094ebcbf374a9acb16591d6b202527f0b4d41f` |
| `run-15.json` | `9ec81e1f45ab3903c36c5bee73b4cca91a4d861bd90e1e6ccf4014a8c0bf6a75` |

#### Paired histogram animation memory diagnostic (2026-12-04)

A single ad hoc signed macOS arm64 diagnostic bundle, derived from
`e83e87819e05502816b11f7230ef946141264dec`, ran both animation modes on
the same Apple M4 with 32 GB RAM and macOS 27.2.1. The scratch renderer
set Chart.js `animation: false` for the disabled arm. The enabled arm
kept its normal settings. Both used scalar point colors, the same
128-resource × 720-day fixture, and a new isolated app and WebKit
process set for each launch. The four pair orders were enabled first,
disabled first, enabled first, and disabled first.

The sampler used the same physical-footprint metric as the preceding
diagnostic. Each arm measured the first ten seconds from mount,
including any time after `afterRender`. This gives both arms the same
opportunity to reach an observed peak. The baseline was the median
sample in the second before histogram generation. The eight runs had
464–473 complete samples in the observation window, with a longest
capture gap of 64.8 ms. Two earlier launches failed the visibility
check and were excluded. Run 15 lost keyboard focus while remaining
visible. All eight accepted runs verified the complete layout and the
same final canvas SHA-256 after sampling ended.

| Runs (enabled / disabled) | Peak enabled (MiB) | Peak disabled (MiB) | Paired reduction (MiB) | Reduction above baseline (MiB) | Render time reduction (ms) |
| --- | ---: | ---: | ---: | ---: | ---: |
| 1 / 2 | 1,078.6 | 761.8 | 316.8 | 316.8 | 3,939 |
| 10 / 9 | 1,006.1 | 760.4 | 245.7 | 193.3 | 4,055 |
| 15 / 16 | 1,010.6 | 822.4 | 188.2 | 188.0 | 3,829 |
| 18 / 17 | 1,103.8 | 767.1 | 336.7 | 274.0 | 4,297 |
| Median paired reduction | | | 281.2 | 233.7 | 3,997 |

WebContent footprint at the aggregate peak dropped in every pair.
Even with animation disabled, the sampled aggregate still reached
760.4–822.4 MiB. These measurements characterize the tested fixture
on one machine and are distinct from system RAM, memory-pressure tests,
an unmodified installed build, or MEM-T02/MEM-T12 qualification.
They do not establish a chart size threshold or a capacity limit.

`make build`, `codesign --verify --deep --strict`, and Svelte checking
passed for the diagnostic. The executable hash was
`bdb994505cfa72f4ca277fd3b205bf1d0b010f27397d5a9e389cfa28b0d08420`.
The retained summary contains the eight trace hashes and the paired
calculations. The final four launches added a two-second pause before
prelaunch inventory to let the session settle. Sampling and acceptance
checks were the same for all eight launches.
Recomputing with eight- and nine-second windows gave the same peak
reductions. The analyzer rejected modified traces with a mismatched
canvas digest, animation mode, or process identity.

| Retained diagnostic artifact | SHA-256 |
| --- | --- |
| `diagnostic.patch` | `7ad25e9ebcdc7a0c16a6bcfd2a2c254b7880b38adb1f6738b973545a79557830` |
| `capture-initial.py` | `8ef18888b8b9d1702507a2a897084507e349f0a245c2373754a5bbd79bb98e42` |
| `capture.py` | `bbfe183eb0019ad8e902189c904bec73a46879c5455def65f8bb6ea1a2f05250` |
| `activate.swift` | `330a473c1371d3d1d31dc64df798c0841c20e984e738b9cceb057e697bbf0cbd` |
| `analyze.py` | `5999fc0cc4c2e4ed62e455836c1a394f31dff08b26b6abfdcd921447a5e126b2` |
| `summary.log` | `568253b9c03068afa93eec137a2b5ca9cd6c2ecf6a215c84da69ba93b82f9cd6` |

#### Histogram animation across smaller fixtures (2026-12-04)

A macOS arm64 diagnostic bundle derived from `a542f6b99e0e94e6cbdcba82addee0e74c6b7bcc`
repeated the ten-second, post-mount footprint comparison for three
smaller fixtures on the same Apple M4. Each shape ran in both orders,
with a fresh isolated app and WebKit process set per arm. All 12
accepted launches verified their fixture values, effective animation
mode, and nonblank canvas. Within each shape the saved payload, layout
and final canvas hashes matched across all four launches. The largest
gap between samples was 58.8 ms.

| Resources × days | Plotted values | Accepted runs (enabled / disabled) | Peak reduction in the two pairs (MiB) | Reduction above baseline (MiB) | Time to `afterRender` reduction (ms) |
| --- | ---: | --- | --- | --- | --- |
| 32 × 90 | 5,760 | 1 / 2, 31 / 30 | 229.4, 183.4 | 291.6, 183.5 | 1,090, 1,104 |
| 128 × 90 | 23,040 | 23 / 13, 28 / 29 | 83.1, 87.7 | 88.4, 34.5 | 1,397, 1,466 |
| 32 × 360 | 23,040 | 24 / 25, 27 / 26 | 155.8, 153.5 | 158.9, 153.5 | 1,308, 1,327 |

The 128 × 90 fixture peaked at 672.5–691.4 MiB with animation disabled.
The 32 × 360 fixture has the same number of plotted values and peaked
at 574.5–576.8 MiB with animation disabled. Both series count and span
differ between the fixtures. A point-count cutoff alone would miss
the variation seen here. The smallest tested fixture still finished
over one second sooner with animation disabled. The evidence supports
considering a histogram-specific animation default and leaves any
production decision to the owner. Smaller fixtures, other platforms,
an installed unmodified bundle and memory-pressure behavior remain
unmeasured.

Two 128 × 90 enabled attempts failed the visibility or observation
checks. One otherwise valid disabled launch was excluded with its
failed partner. Starting with run 23, `caffeinate -di` kept the display
awake for the capture. Run 13, paired with run 23, preceded that change.
The second 128 × 90 pair used `caffeinate` for both arms and still
showed an 87.7 MiB reduction. Keyboard focus was recorded separately
from visibility. Recomputing the peaks over six and eight seconds
gave the same reductions. The analyzer rejected traces with altered
fixture shapes, payload hashes, or canvas hashes.

The diagnostic passed `make build`, signature verification and
Svelte checking. The executable SHA-256 was
`2152620237db4ce4a97b91d70a68f051ba1d73ead7838640d3fb6d433fbb4cdb`.
The retained summary contains the per-arm readings and trace hashes.

| Retained diagnostic artifact | SHA-256 |
| --- | --- |
| `diagnostic.patch` | `52739dc569e5493393326ef420fda904d3654f7a2702b44a13526ff34c9bc382` |
| `capture.py` | `f4d5b9609663ff0e234e78b4bf513abbc8a0d5d27f4642c2d3a9e102939947b5` |
| `activate.swift` | `330a473c1371d3d1d31dc64df798c0841c20e984e738b9cceb057e697bbf0cbd` |
| `analyze.py` | `dadc4937c15acafbe73e04a0a0f7d97fdeb651b3996afad2ea1f43d751f207b5` |
| `summary.log` | `a6980ba6cf3e0087e7341471740bfc5f51f48b503a08e7c5383ab57419b5c748` |

#### Generated histogram animation default (2026-12-04)

The owner approved disabling animation for generated resource histograms,
including previously saved histograms with the existing source marker.
The stats editor passes that setting to Chart.js for bar records with a
nonblank `source_chart_id` in the stored config. Ordinary bar charts
keep their previous behavior. The setting is applied at render time
without a file format change or migration.

An isolated macOS diagnostic reopened a renamed generated histogram
and an ordinary bar with the same data using the real bar editor and
desktop bindings. It verified the effective animation options, matching
chart data and final canvas pixels, and unchanged saved revisions.
The diagnostic executable SHA-256 was
`cf661a19c696900ce9ded7e71a98aa9a682d1a599c69ab856fbcb00635581f11`.
KRN-05 remains open because the renderer still draws every resource-day.

### Time-interval resource detection and levelling (2026-11-23)

Changes `internal/kernel` overallocation detection and resource levelling
(owner decisions D-TIME and D-CAL), levelled-start persistence and MSPDI
levelling delays, under the [development contract](../design/resource-resilience.md#mandatory-slice-handoff).

| Item | Record |
| --- | --- |
| Path and phase | Existing in-process host paths (chart layout, levelling, reports, export, import, and since 2026-11-24 Monte Carlo split days); MR-0 inventory entry. Not a new heavy path. |
| MEM IDs | MEM-02 (envelope: measured allocation below), MEM-12 (exactness: independent oracles in the [overallocation contract](resource-overallocation-contract.md)). Others N/A for this slice only because nothing queues, isolates, retries or persists anew; independent reviewer agreement NOT obtained. |
| Owners | Change approved by the owner's decisions; independent reviewer not assigned. |
| Input and output bounds | Schedules within `kernel.MaxScheduleDays` (18,250 working days) and the 4× allocation limit. Detection keeps the per-day profiles and adds per-day buffers reused across days. Levelling keeps a per-resource whole-day total and capacity slice to the booked extent, plus part-day pieces (at most two per assignment of each part-day task). The delay helpers grow one date table to the latest offset they read. Monte Carlo computes split days once per call, before the runs, and its workers share them read-only. |
| Profile and ceiling | None approved (DEC-HARDWARE, OWN-10): BLOCKED. |
| Peak and estimate | Allocation per call measured (contract, Benchmarks): detection −7% at T0–T3; whole-day levelling T1 17.0 MB against 21.4 MB; part-day levelling T1 19.6 MB. Peak RSS NOT RUN; no estimate made, so no estimation error. |
| Admission, queue, cancellation | None, as before: synchronous calls on the caller's goroutine. Not changed. |
| Cleanup and retry | Pure computation; nothing to clean up; a repeated call gives the same result. |
| Identity and durability | Results persist only through the existing chart save and import paths; no new acknowledgement or checkpoint. |
| MEM-T results | MEM-T02 and MEM-T12 NOT RUN as qualification cases; the unit, property and differential tests in the contract ran on linux/amd64, Go 1.27.4, at the commits named in the change. |
| Prohibited effects | No approximation, cap or silent truncation: records, participants and levelled starts are exact against hand and independent oracles. |

### KRN-10 ready heaps in sorting and levelling (2026-12-09)

Changes the topological sort and the levelling pick loop in `internal/kernel`
to keep their ready tasks in a heap, under the [development contract](../design/resource-resilience.md#mandatory-slice-handoff).

| Item | Record |
| --- | --- |
| Path and phase | Existing in-process host paths (every schedule pass, levelling, Monte Carlo); MR-0 inventory entry. Not a new heavy path; the change removes quadratic time. |
| MEM IDs | MEM-02 (envelope: measured allocation below), MEM-12 (exactness: 4,000 random networks schedule and level byte-identically against `origin/main`). Others N/A for the same reason as the 2026-11-23 slice: nothing queues, isolates, retries or persists anew. An independent Gate B review (2026-12-09, ACCEPT) found this record accurate; it did not re-measure the figures. |
| Owners | Fix of a recorded finding (KRN-10); independent Gate B review 2026-12-09, ACCEPT. |
| Input and output bounds | As before. The sort keeps one heap of ready IDs; levelling keeps per task a position, a wait count, a successor list (one entry per link) and a heap of ready positions, all linear in tasks and links. |
| Profile and ceiling | None approved (DEC-HARDWARE, OWN-10): BLOCKED. |
| Peak and estimate | Allocation per call measured (Benchmarks, medians of six, macOS 27.2.1 arm64): levelling T1 whole day 17.5 MB to 18.4 MB and part day 20.1 MB to 21.0 MB; the 8,000-task chain 1.55 GB to 15.6 MB; one task with 39,999 successors 36.4 MB to 37.7 MB; CPM at 5,000 tasks and Monte Carlo unchanged. Peak RSS NOT RUN; no estimate made, so no estimation error. |
| Admission, queue, cancellation | None, as before: synchronous calls on the caller's goroutine. Not changed. |
| Cleanup and retry | Pure computation; nothing to clean up; a repeated call gives the same result. |
| Identity and durability | Not changed. |
| MEM-T results | MEM-T02 and MEM-T12 NOT RUN as qualification cases; the differential comparison and the kernel tests ran on macOS 27.2.1 arm64, Go 1.27.4, at the commit named in the change. |
| Prohibited effects | No approximation, cap or reordering: the heaps take exactly the task the sort and the scan took. |

### Tabular import cell limit (R-21, 2026-12-15)

Refuses a tabular import whose result would exceed 1,000,000 cells
(`analytics.MaxImportCells`, owner decision 2026-12-15), under the
[development contract](../design/resource-resilience.md#mandatory-slice-handoff).

| Item | Record |
| --- | --- |
| Path and phase | Existing in-process host path `ImportTabular`, called by `App.ImportDatasetForAnalysis`; MR-0 inventory entry. Not a new heavy path. |
| MEM IDs | MEM-03 (early expansion: each format stops before its dense result is built), MEM-02 (envelope: measured allocation below), MEM-12 (exactness: an accepted import is unchanged; a refused one returns no data). Others N/A: nothing queues, isolates, retries or persists anew. |
| Owners | Fix of recorded finding R-21 ([change review](../review/alpha3-change-review.md)). Plan and code (to `b29cf65c`) reviewed by separate agents 2026-12-15; the owner accepted the code review (decision 3B). |
| Input and output bounds | Result cells, counting a result with no rows as one row, at most 1,000,000; rows at most 10,000 and one record or row at most 16 MiB, as before. Total text is bounded by the [text limit](#tabular-import-text-limit-and-parquet-layout-h1-r-24-2026-12-15) below. |
| Profile and ceiling | None approved (DEC-HARDWARE, OWN-10): BLOCKED. |
| Peak and estimate | Allocation per refused import (`TestImportTabularCellLimitStopsEarly`, macOS 27.2.1 arm64, Go 1.27.5): 2,000-row NDJSON with 2,000 distinct keys 0.9 MB since JSON converts values as it reads them, 1.7 MB before (67.8 MB if checked after the rows are built); 2,500 × 4,000 CSV 19.7 MB (176.6 MB); 2,000 × 1,000 Parquet 2.9 MB (163.8 MB). An accepted 1,000,000-cell result allocated about 17 MiB (sparse NDJSON) to 50 MiB (dense CSV) to import, plus about 30 to 54 MiB to encode for the bridge (measured with `encoding/json`; that the Wails v3 binding path uses it was inferred, not traced). Before refusal, `csv.Reader` still builds one record of up to 16 MiB, and the Parquet footer and reader allocate per column before the check. Peak RSS and webview memory NOT RUN; no estimate made. |
| Admission, queue, cancellation | None, as before: a synchronous call on the caller's goroutine with the app-lifetime context. Not changed. |
| Cleanup and retry | A refused import holds nothing; repeating it gives the same refusal. |
| Identity and durability | Not changed: nothing is written. |
| MEM-T results | MEM-T03 not run as a qualification case; the boundary, allocation and fault-seed tests ran on macOS 27.2.1 arm64, Go 1.27.5, at the commit named in the change. MEM-T02 and MEM-T12 NOT RUN. |
| Metadata trust | Parquet metadata alone does not bound the rows read: with every row count forged to one, Arrow still returned every row. Such a file is now refused as malformed before Arrow can decode much ([R-24 record](#tabular-import-text-limit-and-parquet-layout-h1-r-24-2026-12-15)). |
| Prohibited effects | No silent cap: an oversized file is refused with an error naming its rows and columns, never truncated to fit. |

### Tabular import text limit and Parquet layout (H1, R-24, 2026-12-15)

Refuses a tabular import whose kept text would exceed 64 MiB
(`analytics.MaxImportBytes`, owner decision 4B), and a Parquet file whose
layout would make Arrow's set-up cost exceed that of the largest file the
cell limit allows (owner decision 5A), under the
[development contract](../design/resource-resilience.md#mandatory-slice-handoff).
The 64 MiB text, 16 MiB footer, 128 MiB footer-parse, 12,000-element,
3,000-column, 10,000-chunk and 1 MiB stored-schema values are provisional
until the owner confirms them.

| Item | Record |
| --- | --- |
| Path and phase | Existing in-process host path `ImportTabular`, called by `App.ImportDatasetForAnalysis`; MR-0 inventory entry. Not a new heavy path. |
| MEM IDs | MEM-03 (early stop: CSV and JSON check as each record or value is read, Parquet checks metadata before decoding and text per row), MEM-02 (envelope: measured below), MEM-12 (exactness: an accepted import is unchanged; a refused one returns no data). Others N/A, as for the cell limit. |
| Owners | Fixes H1 and R-24 ([change review](../review/alpha3-change-review.md)). Plan reviewed by a separate agent 2026-12-15; the code was reviewed by a separate agent, whose High (schema parsed before any check) and Medium (a group's extra rows hidden by the next group) findings are fixed; its review of the fixes found another High (other footer lists still costly to parse), fixed by the footer-parse bound, and a further review two more (a group's declared children and deep, wide schemas' leaf paths uncharged), fixed by replaying Arrow's schema tree and charging each leaf's path; a third review found no High, and a long non-ASCII writer name under-charged, now charged on its own. |
| Measure | Text as `encoding/json` writes it inside strings (`encodedLen`, checked against `json.Marshal` by a test and a fuzz target, in both of Go 1.27's JSON modes): CSV and TSV fields before typing, JSON and Parquet cells (numbers, booleans and null by their JSON text), the final column names, and each key=value folder value on every row. Left out: at most about 20 bytes a cell (quotes, commas, null for an empty field or a missing key, a CSV number JSON writes longer), about 21 MB at 1,000,000 cells. One oversized row is still `ErrRecordTooLarge` (16 MiB). |
| Bridge | Wails v3.1.0 encodes each result with `encoding/json` twice (`pkg/application/messageprocessor_call.go:130`, a debug log that always runs, and `transport_http.go:377`). At the limit one encoding measured 67.1 MB for CSV, escaped CSV, NDJSON and Parquet alike. Webview memory was not measured. Since 2026-12-28, Wails 3.2.0 encodes it once in a release build ([evidence](wails-3-2-upgrade.md)); not measured. |
| Profile and ceiling | None approved (DEC-HARDWARE, OWN-10): BLOCKED. |
| Peak and estimate | macOS 27.2.1 arm64, Go 1.27.5, arrow-go v18.9.0. Accepted at the text limit, import allocation: CSV 69 MB, NDJSON 496 MB (mostly short-lived copies), Parquet 136 MB; test-process peak with the fixture and two encodings 350–500 MB. Refused 250 MB files (`TestImportTabularTextLimitStopsEarly`): CSV 74 MB, NDJSON 397 MB, against 275 MB and 1.48 GB if checked after reading. Parquet (`TestImportParquetMetadataLimitsStopEarly`): forged counts refused at 42 MB (accepted at 2.7 GB before), 200 row groups × 100 columns at 13 MB, 9,000 columns at 15 MB, 100,000 schema elements at 2.4 MB (a 400,000-element footer: 9 MiB, against 686 MiB when Arrow parsed it first), a 4.2 MB stored Arrow schema at 17 MB (accepted at 79 MB without the limit), 15 million column orders at 15 MB (accepted at 1.1 GB before), three groups declaring 10 million children at 0.005 MB (480 MB before Arrow refused it). At the Parquet limits, allocated / peak: 10,000 chunks 439 MB / 115 MB, 3,000 columns 121 MB / 114 MB, 1,000 × 1,000 112 MB / 110 MB. Parsing the footer: an estimate (`footerTally.cost`) refuses it above 128 MiB before Arrow parses; measured against Arrow, the estimate was at least 1.9 times the allocation for every shape over 1 MB tested (`TestFooterCostBoundsArrow`), so a footer just under the limit cost at most about 70 MB in those shapes; an honest 3.2 MB footer (500 row groups × 100 columns with statistics) allocated 29 MB. Most Parquet allocation is Go heap outside the 512 MiB allocator cap. |
| Admission, queue, cancellation | Not changed: synchronous, app-lifetime context. |
| Cleanup and retry | A refused import holds nothing; repeating it gives the same refusal. |
| Identity and durability | Not changed: nothing is written. |
| MEM-T results | MEM-T03 not run as a qualification case. Boundary, allocation, fuzz (about 955,000 inputs in 60 s) and 22 fault-seed runs on macOS; the focused tests on Ubuntu as recorded in the change. MEM-T02 and MEM-T12 NOT RUN. |
| Residual | Arrow's per-column and per-chunk set-up is bounded, not removed. Honest files whose footer would cost more than 128 MiB to parse (about 6,900 row groups of 10 columns, or 700 of 100, with statistics) are refused, though a preview reads only their first groups. The estimate is measured for the shapes tried (forged lists, declared children, deep and wide schemas, long writer names, honest files), not proved for every footer; it counts heap allocation only, and a 12,000-deep schema also grows the goroutine stack by about 4 MB. CPU is not bounded separately: a writer name near the limit (about 6 MB) took Arrow 0.2 s to parse. The footer walk and its estimate track arrow-go v18.9.0: an upgrade that changes the footer's list fields, its struct sizes or its parse cost fails `TestFooterLayoutMatchesArrowDecoder` or `TestFooterCostBoundsArrow`, and `footerLayout` or the cost terms must then be updated. JSON decoding allocates about six short-lived copies of each value. Parquet codec allocations (H5) remain unverified. |
| Prohibited effects | No silent cap: an oversized or costly file is refused with an error naming its rows, columns, row groups or metadata size, never truncated. Forged row counts are refused as malformed. |

### Bar chart value table (KRN-05, 2026-12-26)

Shows part of a large bar chart's value table at a time, under the
[development contract](../design/resource-resilience.md#mandatory-slice-handoff).
KRN-05 stays open: the chart still draws every resource-day.

The records of December 2026 measured only the chart. The editor under it
also built a number box for every value, and in a large chart those boxes
needed more memory than the chart did. That was not measured before.

| Item | Record |
| --- | --- |
| Path and phase | Existing host path: `App.GenerateResourceHistogram`, then the bar editor in the web view; MR-0 inventory entry. |
| MEM IDs | MEM-02 in part (the web view is measured below; SQLite and the bridge are not), MEM-12 in part (the stored chart and every value are the same as before). MEM-01, 03, 04 and 05 are not met: nothing is estimated, admitted or refused. |
| Owners | Repair of a recorded finding. Plan reviewed by a separate model. No independent human review. |
| Input and output bounds | Unchanged: the number of resources and days has no limit here. The table shows 50 categories and 20 series at a time, so at most 1,000 values. Those are display sizes, not a memory budget. |
| Profile and ceiling | None approved (DEC-HARDWARE, OWN-10): BLOCKED. |
| Peak and estimate | Memory of the web view's page process, macOS 27.3.1 arm64 (Apple M4), in the table below. No estimate is made. |
| Go allocation | Generating 128 resources × 720 days allocates about 11.8 MB a call, 13.4 MB before, three runs each. Each profile was copied once into the document and is now used as it is. |
| Admission, queue, cancellation | None, as before. |
| Cleanup and retry | Unchanged. |
| Identity and durability | Demand and capacity profiles are made with one value for every day (`kernel.ResourceUsage`, `kernel.ResourceCapacityProfiles`), so using them without a copy stores the same document. Moving between parts of the table stores nothing. An edit on a later page changes that value only. |
| Built application | macOS 27.3.1 arm64, throwaway data, a generated histogram of 128 resources × 250 days: a value on the second page of days and of series was changed, saved, and was there after the chart was closed and opened again. The application was not restarted in between. The page process peaked at 489 MB. Other platforms, and typing speed in a large chart: NOT RUN. |
| MEM-T results | MEM-T02 and T12 NOT RUN as qualification cases. |
| Residual | Memory still grows with resources × days, and drawing time grows faster than the number of resources: at 720 days, twice the resources took about 3.5 times as long. At 128 resources the legend lists more names than fit, and single lines cannot be told apart. The line chart editor has the same kind of table; nothing in the application generates a large line chart, so it was left as it is. |
| Prohibited effects | No value is left out, rounded or combined, and no limit is applied. |

| Resources × days | Before, MiB | After, MiB | Chart alone, MiB | Before, s | After, s | Chart alone, s |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 32 × 90 | 298 | 170 | 91 | 0.4 | 0.2 | 0.1 |
| 64 × 250 | 1,207 | 407 | 359 | 2.1 | 0.3 | 0.2 |
| 128 × 250 | 2,368 | 484 | 403 | 5.5 | 1.1 | 0.7 |
| 128 × 720 | over 3,500 | 617 | 439 | not finished | 2.7 | 1.7 |
| 256 × 720 | not measured | 1,073 | 584 | not measured | 9.6 | 5.9 |
| 400 × 250 | not measured | 677 | 529 | not measured | 7.4 | 4.6 |
| 128 × 2,500 | not measured | 1,687 | 776 | not measured | 9.7 | 5.7 |
| 512 × 720 | not measured | not finished | over 1,255 | not measured | not finished | 22.3 |

Each figure is the highest of at least two readings. The exceptions, with one
reading, are 128 × 720 before and 512 × 720 after. The time is from the start of the
page to the drawn chart. The reading at 128 × 720 before was stopped when it
passed 3,500 MiB, and was taken without the application's styles. At
512 × 720 the harness's time limit ended the readings: the chart alone had
been drawn, and the editor had not, at 1,460 MiB.

What the editor needs beyond its chart still grows with the number of values:
about 910 MiB at 128 × 2,500. Most of it is how the editor notices changes.
The editor writes the whole document out after each edit, and Svelte then
follows every value on its own. In a copy of the editor without that
tracking, which cannot be edited, 128 × 2,500 peaked at 1,057 MiB in two
readings and 256 × 720 at 724 MiB in one. The drawing time did not change.
This part was repaired [later that day](#following-a-bar-charts-document-as-a-whole-krn-05-2026-12-26).

The page was the real editor, shell and chart, built with the application's
Vite settings and opened in a `WKWebView`, with the generated chart and its
layout answered from files instead of the Go backend. The harness is not in
the repository.

### Choosing the resources of a histogram (KRN-05, 2026-12-26)

Draws only the chosen resources of a large generated histogram, by
[owner decision](../review/histogram-resources-owner-decision-2026-12-26.md),
under the [development contract](../design/resource-resilience.md#mandatory-slice-handoff).
It follows the change above, whose figures are the "before" here. KRN-05 stays
open.

| Item | Record |
| --- | --- |
| Path and phase | Existing host path: the bar editor in the web view, for a chart that `App.GenerateResourceHistogram` made; MR-0 inventory entry. |
| MEM IDs | MEM-02 in part (the web view is measured below; SQLite and the bridge are not), MEM-12 in part (the stored chart keeps every value; the screen says what it leaves out). MEM-01, 03, 04 and 05 are not met: nothing is estimated, admitted or refused. |
| Owners | The owner decided what a large histogram draws. Plan and result reviewed by a separate model. No independent human review. |
| Input and output bounds | Unchanged: the number of resources and days has no limit here. Above 20 resources the chart starts with eight; the user can choose any number, up to all. The list shows 50 names at a time. Those are display sizes, not a memory budget. |
| Profile and ceiling | None approved (DEC-HARDWARE, OWN-10): BLOCKED. |
| Peak and estimate | Memory of the web view's page process, macOS 27.3.1 arm64 (Apple M4), in the table below, with the eight resources drawn at first. No estimate is made. |
| Admission, queue, cancellation | None, as before. |
| Cleanup and retry | Unchanged. |
| Identity and durability | The choice is kept in the open editor only. Choosing stores nothing; a later edit stores the whole document. Only the stored color of capacity lines changed: it is the neutral one for a histogram generated from now on. |
| Other charts | A line is now drawn over the bars in every bar and Pareto chart, because a bar hid the capacity line on the days when it rose above it. In a bar chart a dashed line now runs straight between its values, with small marks beyond 50 values. Other kinds are drawn as before. |
| Built application | macOS 27.3.1 arm64, throwaway data, a generated histogram of 128 resources × 250 days: it opened with 8 of 128 drawn. The choice was cleared and one resource found by name and drawn. A value of another resource was raised above capacity and saved, and the line above the chart then counted it. Generating again replaced the same chart, with neutral capacity lines. The page process peaked at 165 MB. This check and the readings below were made at `8766cb25`; the only later change to drawing concerns dashed lines in other kinds of chart. Other platforms, a screen reader, and the keyboard alone: NOT RUN. |
| MEM-T results | MEM-T02 and T12 NOT RUN as qualification cases. |
| Residual | Memory still grows with resources × days: the document, its layout and what the editor keeps for noticing changes. Choosing all resources draws as much as before. Capacity lines are all neutral, so among several different ones the tooltip tells whose a line is. A histogram generated earlier keeps its orange lines until it is generated again. A report still draws every resource. Demand and capacity belong together by name, so a demand renamed in the table is separated from its capacity line: neither is drawn until it is chosen again, and it is no longer counted as above capacity. |
| Prohibited effects | No value is rounded, combined or removed from what is stored, and no limit is applied. |

| Resources × days | Before, MiB | After, MiB | Before, s | After, s |
| --- | ---: | ---: | ---: | ---: |
| 128 × 250 | 484 | 170 | 1.1 | 0.2 |
| 128 × 720 | 617 | 283 | 2.7 | 0.2 |
| 256 × 720 | 1,073 | 398 | 9.6 | 0.3 |
| 400 × 250 | 677 | 281 | 7.4 | 0.3 |
| 128 × 2,500 | 1,687 | 644 | 9.7 | 0.5 |
| 512 × 720 | not finished | 579 | not finished | 0.5 |

Each figure is the higher of two readings, taken with the same harness and
method as above.

### Following a bar chart's document as a whole (KRN-05, 2026-12-26)

Makes the bar editor notice an edit without following every value, under the
[development contract](../design/resource-resilience.md#mandatory-slice-handoff).
It is the part left open in
[the value table's record](#bar-chart-value-table-krn-05-2026-12-26), and it
follows the choice of resources above, whose figures are the "before" here.
KRN-05 stays open.

| Item | Record |
| --- | --- |
| Path and phase | Existing host path: the bar editor in the web view; MR-0 inventory entry. |
| MEM IDs | MEM-02 in part (the web view is measured below; SQLite and the bridge are not), MEM-12 in part (the stored chart and every value are the same as before). MEM-01, 03, 04 and 05 are not met: nothing is estimated, admitted or refused. |
| Owners | Repair of a recorded finding. Plan reviewed by a separate model. No independent human review. |
| Input and output bounds | Unchanged: the number of resources and days has no limit here. |
| Profile and ceiling | None approved (DEC-HARDWARE, OWN-10): BLOCKED. |
| Change | Each edit puts a new document in place of the old one and copies only the lists that lead to the edited value, so Svelte follows one reference. Before, writing the document out to notice a change made Svelte keep a record for each value. |
| Peak and estimate | Memory of the web view's page process, macOS 27.3.1 arm64 (Apple M4), in the table below, with the eight resources drawn at first. No estimate is made. |
| Admission, queue, cancellation | None, as before. |
| Cleanup and retry | Unchanged. |
| Identity and durability | An edit stores the same document as before. A test edits every kind of box and compares the whole stored document each time. |
| Built application | macOS 27.3.1 arm64, throwaway data, a generated histogram of 128 resources × 250 days: a value, the name of a series and the name of a day were changed on the second page of days and of series, and all three were there after the chart was closed and opened again. The application was not restarted in between. The page process had peaked at 196 MB after the edits. With the edited chart left open, a five-second sample of the page showed no script running, so nothing refreshed it again. Checked at `a8f09fd7`. Other platforms: NOT RUN. |
| MEM-T results | MEM-T02 and T12 NOT RUN as qualification cases. |
| Residual | Memory still grows with resources × days, because the document, its text and its layout are held whole. Each edit still writes the whole document out at least twice: at once to notice the change, and again for the save that follows. Automatic saving does so at its interval. The line chart editor and the other statistics editors follow every value as before; nothing in the application generates a large one. |
| Prohibited effects | No value is left out, rounded or combined, and no limit is applied. |

| Resources × days | Before, MiB | After, MiB | Before, s | After, s |
| --- | ---: | ---: | ---: | ---: |
| 128 × 250 | 170 | 131 | 0.2 | 0.2 |
| 128 × 720 | 283 | 176 | 0.2 | 0.2 |
| 256 × 720 | 398 | 206 | 0.3 | 0.2 |
| 400 × 250 | 281 | 134 | 0.3 | 0.2 |
| 128 × 2,500 | 644 | 369 | 0.5 | 0.3 |
| 512 × 720 | 579 | 228 | 0.5 | 0.2 |

Typing five values one after another, in the same page:

| Resources × days | Page busy per value before, ms | After, ms | Peak before, MiB | Peak after, MiB |
| --- | ---: | ---: | ---: | ---: |
| 128 × 250 | 5–9 | 2–5 | 173 | 133 |
| 128 × 2,500 | 58–63 | 5–10 | 637 | 368 |
| 512 × 720 | 56–72 | 6–8 | 581 | 232 |

Each memory figure and opening time is the higher of two readings, and each
range covers ten values in two readings, taken with the same harness and method
as above. The time per value ends when the page can react again; it does not
include the later save and layout.

### Monte Carlo memory and stopping (MR-1 pilot, first part, 2026-12-25)

Bounds the samples a simulation keeps, runs one simulation at a time and lets
it be stopped, under the
[development contract](../design/resource-resilience.md#mandatory-slice-handoff).
MR-1 stays partial: in this part no memory is estimated or reserved before the
chart is loaded, and no ceiling is set (the second part, below, adds them).

| Item | Record |
| --- | --- |
| Path and phase | The existing host paths `App.RunChartMonteCarlo` and `App.ExportChartMonteCarloRiskReport`; MR-0 inventory entry and the contract's first proposed MR-1 pilot. |
| MEM IDs | MEM-02 in part (what the simulation itself allocates is measured below), MEM-04 in part (one runs, others wait and can be stopped while waiting; a waiting one holds no chart, transaction or lock; their number and age are not limited), MEM-07 in part (a turn is given up only after every worker goroutine has ended), MEM-10 in part (stopped when its project closes or its session ends; an edit made during a run is not detected, as before), MEM-11 in part (running, stopping, stopped and failed are told apart; waiting is not), MEM-12 in part (results stay exact). MEM-01 and MEM-03 are not met: machine capacity is not read and nothing is reserved. MEM-05: saving does not wait for a simulation; no reserve is kept for it. |
| Owners | The roadmap allows this pilot under its own bounded authorization. The owner asked on 2026-12-25 for the resource resilience work to be finished; reading that as the authorization is the author's assumption. Plan reviewed by a separate model. No independent human review. |
| Input and output bounds | Unchanged: 100,000 iterations (10,000 in the panel) and 128 workers. The number of tasks has no limit here; an MSPDI import allows up to 2,500,000. Samples kept at once: at most 2,097,152 (16 MiB), or one task's if larger. |
| Method | Each iteration's random state is saved before it draws, so a later pass redraws the same samples for the tasks that did not fit. Only tasks whose duration varies keep samples. Percentiles are exact and come from the same draws as before. On arm64 their last digit can differ from earlier builds, because the compiler used to fuse a multiplication and an addition or not depending on where the function was inlined; the rounding is now explicit. |
| Profile and ceiling | None approved (DEC-HARDWARE, OWN-10): BLOCKED. |
| Peak and estimate | Go heap objects above the loaded schedule, macOS 27 arm64, 10 workers, higher of two runs, before (`d08fe61a`) and after (`71f09d19`): 500 tasks × 10,000 iterations 49.1 and 21.9 MB; 5,000 × 10,000 491.6 and 59.9 MB; 20,000 × 1,000 418.7 and 172.4 MB; 50,000 × 100 586.3 and 404.1 MB. 50,000 × 10,000 used 441.2 MB in one run at `3030c4f5`; it was not run before the change, when its samples alone needed 4 GB. What remains grows with workers × tasks, about 0.8 KB each. Loading and decoding the chart, the webview and the whole process were not measured. |
| Admission, queue, cancellation | One turn, in `simulationQueue`. Stop, closing or changing the project, signing out and closing the window end a running or waiting simulation. The kernel ended at most 47 ms after a stop at 50,000 tasks and 4 ms at 5,000. Loading the chart and the scheduling check before a simulation are not interrupted, and neither is a report being laid out. A report can be stopped until its save dialog opens. |
| Cleanup and retry | A stopped simulation returns no numbers and writes no file. Repeating it gives the full result. |
| Built application | macOS 27 arm64, `15384dd4`, throwaway data, slowed to one processor at background priority, where a run of 6,000 tasks × 10,000 iterations took 21.7 s in the same app code outside the window. Stop showed "Stopping…", then "Simulation stopped. There are no results.", and the process went idle. Quitting during a run ended the process 7.2 s after the run began. Stopping a report, signing out during a run, and the windows on Ubuntu and Windows: NOT RUN. |
| Identity and durability | The report's project, chart and result now come from one read; before, they came from two. The panel does not simulate when the latest edits could not be saved. Nothing new is stored. |
| MEM-T results | MEM-T02, T04, T07, T10, T11 and T12 NOT RUN as qualification cases. Tests cover the bound on memory, exact percentiles past one block, a stop at every stage, the turn and each reason to stop. |
| Prohibited effects | No smaller calculation, approximate percentile or silent limit. |

### Monte Carlo memory limit (MR-1 pilot, second part, 2026-12-26)

Estimates what a simulation needs before its chart is loaded and holds it to a
share of the computer's memory, under the
[development contract](../design/resource-resilience.md#mandatory-slice-handoff).
MR-1 stays partial.

| Item | Record |
| --- | --- |
| Path and phase | The two host paths of the first part, above. |
| MEM IDs | MEM-01 in part (installed memory, and what is free where the system says; not a container's limit or other running copies of GoPMgr), MEM-03 in part (estimated before the chart is loaded, and only one simulation runs at a time, so two cannot count on the same memory; imports, reports and other heavy work do not count against the limit; [since 2026-12-29](#the-memory-share-for-every-large-task-mr-1) the other large tasks are held to it too, one at a time), MEM-04 in part (a refusal says why and what to do), MEM-11 in part (a refusal is shown; that fewer workers were used is in the result and is not shown), MEM-12 in part (results do not change). |
| Owners | The owner decided the rule and the values. Plan and result reviewed by a separate model. No independent human review. |
| Input and output bounds | Unchanged from the first part. The limit adds a bound on workers and refuses a schedule that is too large; it sets no fixed number of tasks. |
| Rule | [Owner decision, 2026-12-26](../review/simulation-memory-owner-decision-2026-12-26.md): fewer workers first, then a refusal if one does not fit; a cautious fixed limit where memory cannot be read. |
| Profile and ceiling | 25% of installed memory, at most 50% of what the system says is free where it does (Linux), and 1 GiB where memory cannot be read (Windows, or a failed reading). Approved by the owner on 2026-12-26 ([decision](../review/simulation-memory-owner-decision-2026-12-26.md)). They are not a hardware profile (DEC-HARDWARE, OWN-10). |
| Estimate | Bytes: 1,800 for each task and 8 for each byte of stored chart, for loading, decoding and scheduling; the samples (at most 16 MiB) and 32 for each iteration; and, for each worker, 568 for each task and 80 for each link. A worker's part is taken from the sizes of the types it copies, and a test compares it with what the runtime counts. |
| Peak and estimate | macOS 27 arm64, 10 processors, 32 GB, higher of two runs, 50,000 and 200,000 tasks in four shapes (only a duration; with an estimate; with names and one link each; with three links, two assignments and costs each), 1 and 10 workers. The Go heap peaked at 58% to 88% of the estimate. At 50,000 tasks with three links it was 258 MB of 446 with one worker and 552 of 809 with ten. The memory of the whole process, SQLite's included, grew most against the estimate at 200,000 tasks with three links: at most 1,469 MB of 1,738 with one worker and 2,699 of 3,192 with ten. The webview, larger schedules, Linux and Windows: NOT MEASURED. |
| What it allows | Tasks with three links, one worker: about 248,000 on 8 GB, 499,000 on 16 GB and 123,000 where memory cannot be read. At 100,000 tasks there is room for 16, 43 and 3 workers. |
| Admission | In `simulateChart`, after the simulation has its turn, from one reading of the computer's memory. Before the chart is loaded, SQLite counts its tasks and links, unless its size alone is over the limit; that took 0.3 s for 37 MB. After it is decoded, the workers are set from the tasks and links that were loaded, because SQLite and Go do not read every chart alike. |
| Cleanup and retry | A refusal holds nothing and gives up its turn. Repeating it gives the same answer unless more memory is free. |
| Identity and durability | Not changed: nothing is stored, and a refused report writes no file. |
| Built application | Ubuntu 26.04 at 1 GiB, 2026-12-29: a simulation of 81 MB was refused with the reason in the panel, and smaller ones ran ([2026-12-29 run](large-task-acceptance-run-2026-12-29.md)). |
| MEM-T results | MEM-T01, T03, T04, T11 and T12 NOT RUN as qualification cases. |
| Residual | An estimate, not a hard boundary: memory can be taken by other programs after the reading. A chart whose lists SQLite does not see, or one that grew between the count and the load, is refused only after it was decoded. On macOS and where memory cannot be read, what is free is not known. |
| Prohibited effects | No fewer iterations, no approximate result, no limit that is not reported when it refuses, and no unlimited fallback. |

### Worker scratch limit (TPT-013, 2026-12-21)

Ends a plugin worker whose private directory exceeds its release's limit
([behavior](../design/adr-010-g1-implementation-plan.md#g1-5-scratch-limit)),
under the
[development contract](../design/resource-resilience.md#mandatory-slice-handoff).

| Item | Record |
| --- | --- |
| Path and phase | The existing G1 supervisor, MR-2 groundwork. No product code starts a worker yet. |
| MEM IDs | MEM-07 (the slot returns only after the worker is reaped and its directory is gone). MEM-06 stays open: this is a check at intervals, not a bound on the process tree. MEM-03 and MEM-04 are not claimed: nothing is reserved in advance. |
| Owners | Plan reviewed by a separate model on 2026-12-21. No independent human review. |
| Input and output bounds | Bytes per worker: logical sizes plus 4 KiB per entry. The aggregate is the worker limit times the largest limit of any release (each release has its own since 2026-12-22). Overshoot between checks is not bounded. |
| Profile and ceiling | None approved (DEC-HARDWARE, OWN-10): BLOCKED. Tests use 1 MiB. |
| Peak and estimate | NOT MEASURED. The entry charge bounds how many entries one check reads. |
| Admission, queue, cancellation | Not changed. A cancel stops a check that is running. |
| Cleanup and retry | Deletion repeats until it succeeds, with the plugin quarantined meanwhile. A host crash leaves the directory. Exceeding the limit is not retried after READY; before READY it is a failed start, which is retried once. |
| Identity and durability | Nothing durable is written. |
| MEM-T results | MEM-T06, MEM-T07 and MEM-T12 NOT RUN as qualification cases. |
| Prohibited effects | No unmeasured worker continues as if within its limit. No finished job is failed by the limit. |

### Worker memory limit (TPT-013, 2026-12-21)

Ends a plugin worker that uses more memory than its release's limit
([behavior](../design/adr-010-g1-implementation-plan.md#g1-5-memory-limit)).

| Item | Record |
| --- | --- |
| Path and phase | The existing G1 supervisor, MR-2 groundwork. No product code starts a worker yet. |
| MEM IDs | MEM-06 stays open. On macOS and Linux this is a check at intervals. On Windows the Job Object also refuses memory above a cap, which is not qualified as containment. MEM-03 and MEM-04 are not claimed: nothing is reserved in advance. |
| Owners | Plan reviewed by a separate model on 2026-12-21. No independent human review. |
| Input and output bounds | Bytes for a worker and its descendants, measured differently on each system. The aggregate is the worker limit times the largest limit of any release (each release has its own since 2026-12-22). Overshoot between checks is not bounded on macOS and Linux. |
| Profile and ceiling | None approved (DEC-HARDWARE, OWN-10): BLOCKED. Tests use 400 MiB. |
| Peak and estimate | NOT MEASURED for a Java worker. An idle Go fixture uses 4 MiB on macOS and 12 MiB on Linux, or 22 MiB and 30 MiB with the race detector. |
| Admission, queue, cancellation | Not changed. |
| Cleanup and retry | As for the scratch limit. |
| Identity and durability | Nothing durable is written. |
| MEM-T results | MEM-T06, MEM-T07 and MEM-T12 NOT RUN as qualification cases. |
| Prohibited effects | No unmeasured worker continues as if within its limit. No finished job is failed by the limit. Other workers are not ended. |

### KRN-05 resource histogram baseline

MR-0 evidence for MEM-02 and MEM-12 on base `92990c812eed039e95a1407703c13fe86ccf1d74`.
The [benchmark source](../../internal/desktop/resources_action_test.go) has Git
blob `f4c57967f2702b015a20242d48df9470a296f444`. It ran on macOS 27.2.1
(arm64, Apple M4, 32 GiB, Go 1.27.4, macOS 26 deployment target).

```sh
GOPMGR_KRN05_BASELINE=1 python3 -B scripts/native-go-env.py go -- \
  go test ./internal/desktop -run '^TestGenerateResourceHistogram' \
  -bench '^BenchmarkResourceHistogram$' -benchtime=1x -count=5 -benchmem -timeout=3m
```

Each sample uses a temporary project and one timed call. The synthetic CPM
source has one half-day task per resource and one unassigned task that sets
the working-day horizon. Generate times the first save via
`App.GenerateResourceHistogram`. Layout times `App.LayoutChart` after an
untimed generation. Both check the output dimension and values outside the
timer: two series per resource, one value per working day, first-day demand
0.5, last-day demand zero, and unit capacity at both ends.

| Resources × days | Numeric values per output | Source JSON bytes | Saved Bar JSON bytes | Layout body bytes | Generate median ms / B/op | Layout median ms / B/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 32 × 90 | 5,760 | 2,961 | 16,341 | 16,822 | 0.785 / 599,168 | 0.456 / 252,208 |
| 128 × 90 | 23,040 | 11,601 | 61,557 | 63,286 | 1.987 / 2,099,048 | 1.666 / 1,198,808 |
| 128 × 720 | 184,320 | 11,602 | 392,307 | 394,036 | 10.399 / 12,104,592 | 10.043 / 7,581,944 |

| Resources × days | Generate samples (ms / B/op) | Layout samples (ms / B/op) |
| --- | --- | --- |
| 32 × 90 | 0.795/599168, 0.751/598944, 0.800/599168, 0.785/599904, 0.766/598944 | 0.604/259944, 0.456/252208, 0.445/252208, 0.473/252192, 0.445/252192 |
| 128 × 90 | 2.041/2098936, 1.987/2099048, 1.982/2097064, 1.930/2254728, 2.009/2255136 | 1.452/910896, 1.666/1199528, 1.755/1198808, 1.741/1199512, 1.444/910896 |
| 128 × 720 | 10.501/12094960, 10.328/12992792, 10.364/12104592, 10.399/12100432, 10.548/12994272 | 9.967/7582488, 10.275/7583392, 10.095/7576752, 10.043/7581944, 9.918/7578144 |

At 128 resources, increasing the horizon eightfold increased median Go
allocation per generation 5.8× and per layout 6.3×. The source grew by one
byte, while the saved Bar document grew 6.4×. The task that defines the
horizon also grows in duration, so this is a path measurement for the
fixture, with both profile work and scheduling included. The resource
sweep adds CPM tasks along with series. Generation builds two dense
profiles per resource, copies them into the Bar document, marshals the
document and saves it. Layout decodes the saved Bar and marshals the
layout body. The two dense profiles and their copies alone contain
`4 × resources × days` float64 values, or about 2.8 MiB at the largest
fixture, before headers, JSON and other work.

All samples passed their fixture checks. `B/op` is cumulative Go allocation
for one call. Peak live memory, native SQLite allocations, Wails transport,
Chart.js rendering, accessibility and installed-platform behavior were
outside this baseline. The fixture exercises the existing synchronous,
in-process path and its existing derived-chart save in isolated temporary
databases. There is no new admission, retry, cancellation, schema or
durability contract. DEC-HARDWARE budgets remain undecided, the formal
MEM-T qualification cases remain unrun, and KRN-05 remains open.

#### Native Wails and Chart.js measurement

Fixtures matching the three Go baseline workload shapes ran five times each
on macOS 27.2.1 (Apple M4, 32 GiB) with an unlocked desktop. A local
diagnostic build from
`c78f30070b32002060713b18c14fe6512aa43358` used Go 1.27.4, Wails 3.1.0
and Chart.js 4.6.2. A temporary patch mounted the existing `StatsChart`
and reported results through a diagnostic Wails event. The retained
executable matched SHA-256
`4182efd235107e946cea187dfc0317ecb8130445ffc5890fba11f9965290befa` during review.

The repo's isolated native launcher supplied the disposable account root.
Each sample opened a fresh encrypted project, set its start to 2026-06-01,
and saved the synthetic CPM chart described above. The WebKit client
timed each generated binding from invocation to promise resolution.
It then timed mounting the chart to the first matching Chart.js
`afterRender` for its canvas, using the existing animation behavior, a
960 × 380 CSS-pixel container, dark theme, loaded IBM Plex Sans and a
device-pixel ratio of 1. All samples checked every layout series value
against the fixture and checked the generated chart type and version.
Live Chart.js checks covered dimensions, dataset counts, and selected types
and endpoint values. The canvas smoke check found at least one
nontransparent pixel after timing ended. The capture resolved 15 discovered
database files and separately resolved the last returned project path
within the disposable root. The identical resource profiles cannot detect
resource-label swaps, and only the first date label was checked.

| Resources × days | Generate median (min–max), ms | Layout median (min–max), ms | Mount to `afterRender` median (min–max), ms |
| --- | ---: | ---: | ---: |
| 32 × 90 | 2 (2–3) | 1 (1–2) | 1,118 (1,117–1,182) |
| 128 × 90 | 5 (5–5) | 2 (2–2) | 1,656 (1,647–1,660) |
| 128 × 720 | 24 (24–31) | 15 (14–16) | 6,263 (6,229–6,270) |

Saved Bar and layout-body JSON byte counts matched the Go baseline for
every sample. The mount-to-render interval was the longest measured stage
in all 15 samples. It includes component setup, Chart.js work, animation
and frame scheduling. The bridge intervals include backend work and
transport, so the separate Go benchmark cannot isolate transport overhead
by subtraction. Axes alone could satisfy the canvas check. The run did
not verify individual drawn data marks, first presentation, visual
readability, interaction or accessibility. Peak resident memory, other
platforms, the shipped editor flow and installer behavior remain unmeasured. No hardware budget or qualification result is
established by these samples.

The diagnostic ran from a detached worktree with `make build` and
`python3 .tmp/krn05-capture.py`. The capture called
`scripts/launch-isolated-native.sh --app <diagnostic-binary>` with a
worktree-local `TMPDIR` and `GOPMGR_KRN05_DIAGNOSTIC=1`. The local worktree
retains these artifacts for review:

| Artifact under `.tmp/` | SHA-256 |
| --- | --- |
| `krn05-checkpoints.patch` | `4592ed71a29d7b5dee7e346922fbf50ff694d914b811a8396f5933596d3095a7` |
| `krn05-capture.py` | `c5e79f6a0028fa1e455c5e5af2d21f5f39db25755eb120b0cde9154f11d748a1` |
| `krn05-launch.log` | `c43178c8339ff71e326640a2d5a418be5ffc704ed9d0b340a684efe2ffca0116` |
| `krn05-native.json` | `f689506c899b72078fcc70a3d9f283c9642a1b2a677ef3e74e9d91b82a13a35c` |

#### Paired animation comparison

A second native diagnostic on the same Mac, based on
`3d424e7ee2cb895fc46869c1395f00997880cd14`, compared the existing
Chart.js animation default with `options.animation = false`. Six pairs
per fixture alternated which mode ran first. Each pair opened one fresh
isolated project, generated one Bar chart and mounted two fresh views
serially from the same layout. Both arms preloaded the font and skipped
the component's extra font-ready redraw in the diagnostic. That differs
from the preceding baseline, so use only the within-run pairs to estimate
the effect of the option.

Times run from mount to the first matching Chart.js `afterRender`. The
probe checked the effective option, the full live dataset arrays and
labels against the layout, canvas dimensions and nontransparent pixels.
Default animation produced multiple draw callbacks in every mount.
Disabled animation produced one. The harness rejected changes in window
focus, visibility or size observed during a timed mount and required DPR 1.
The capture checked the counts and alternating order, matched all 18
returned database paths to files inside the disposable profile, and
verified that Bar and layout byte counts matched the first native run.

| Resources × days | Default median (min–max), ms | Disabled median (min–max), ms | Paired reduction median (min–max), ms | Reduction median, default first / disabled first, ms |
| --- | ---: | ---: | ---: | ---: |
| 32 × 90 | 1,081 (1,078–1,115) | 22.5 (21–27) | 1,060 (1,055–1,088) | 1,056 / 1,060 |
| 128 × 90 | 1,397 (1,389–1,412) | 146.5 (142–154) | 1,249 (1,247–1,258) | 1,252 / 1,249 |
| 128 × 720 | 4,214 (4,145–4,253) | 1,172.5 (1,140–1,185) | 3,039.5 (2,980–3,077) | 3,031 / 3,068 |

The largest view still took a median 1.17 s with animation disabled.
The paired reduction includes any change to Chart.js controller work,
drawing and frame scheduling induced by the option. First presentation,
data-mark correctness, interactive responsiveness, accessibility and
peak memory remain unmeasured. This is a single-host diagnostic with
synthetic fixtures. KRN-05 remains open.

In the detached diagnostic worktree, `make build` built the bundle and
`python3 .tmp/krn05-pair-capture.py` launched it through
`scripts/launch-isolated-native.sh` with
`GOPMGR_KRN05_DIAGNOSTIC=1` and a worktree-local `TMPDIR`. Only the
second capture, run after the type check and without other task builds
or tests running, contributes to the table. The capture verified the
executable SHA-256 before launch and after collection as
`c80cf8912ca8c26eea6f3307832d2e0b03a7dc189791cb7067877b418bd151c1`.

| Retained diagnostic artifact under `.tmp/` | SHA-256 |
| --- | --- |
| `krn05-paired.patch` | `6c953394ce93e187d2063cfb788d9168b8a735e71598b03aff2e180c4ca92114` |
| `krn05-pair-capture.py` | `9f549f31e161705163300459e9c9159c2442dc991adb76bbf12ea85ced49d663` |
| `krn05-pair-launch.log` | `308a361e893ad4598f78c7877ce23316dd4e1ecaa5311e1369cb59e809919beb` |
| `krn05-pairs.json` | `82a54516cd012476a9e0b88a3a921478b309539851375ca5ee1cf13f9b20234c` |

#### Animation-disabled render profile

A third diagnostic on the same Mac used commit
`3c13a4bdc5cc024c6bfcc65658a726cf2e66328f` and the same three fixtures,
960 × 380 CSS-pixel container, DPR 1, dark theme and preloaded font as
the paired run. Animation was disabled and the extra font-ready redraw
was skipped. Each of the six execution rounds used a different ordering
of the three fixtures. The 18 samples each used a fresh isolated project
and a fresh chart.

The scratch probe timed config preparation from before theme resolution and
the Svelte snapshot to just before construction. It recorded the Chart.js
update, layout, draw and dataset-draw hook boundaries through
`afterRender`. Hooks had to occur once, in order, on the constructed chart
and the intended canvas. Adjacent timestamps could coincide at WebKit's
clock resolution. Full live dataset and label checks, canvas dimensions
and a nontransparent-pixel check ran after timing. The capture reconciled
all 18 database paths with the disposable profile and checked the earlier
Bar and layout byte counts.

| Resources × days | Mount to `afterRender` median (min–max), ms | Config, ms | Before layout, ms | Layout, ms | After layout, ms | Draw, ms | Dataset draw within draw, ms | Other, ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 32 × 90 | 19 (18–52) | 1 | 1 | 1 | 12 | 3 | 2 | 2 |
| 128 × 90 | 138 (135–177) | 4.5 | 4 | 2 | 117 | 9 | 7.5 | 2.5 |
| 128 × 720 | 1,101.5 (1,081–1,118) | 34 | 14 | 6 | 925 | 121 | 117 | 2 |

The phase columns show medians. Before layout runs from `beforeUpdate`
to `beforeLayout`. After layout runs from `afterLayout` to `afterUpdate`.
The layout and draw intervals use their matching before/after hooks.
Dataset drawing is included in draw. Other time is the per-sample
remainder after subtracting the disjoint intervals, then taking its
median. Individual medians need not add up to the median total.

At 128 resources, increasing from 90 to 720 days moved the median
after-layout window from 117 ms to 925 ms. The Chart.js 4.6.2
`Chart.update` source places dataset updates in that window. The
measurement brackets the window and does not isolate individual
controllers, resolving options, or other work within it. The samples
are hook-to-hook wall time with diagnostic instrumentation. They do not
establish CPU attribution, first presentation, data-mark correctness,
editor behavior, peak memory or a cross-platform budget. The earlier
paired run used different instrumentation and execution order. KRN-05
remains open.

In the detached worktree, `make build` built the profile bundle and
`python3 .tmp/krn05-profile-capture.py` ran it through
`scripts/launch-isolated-native.sh` with `GOPMGR_KRN05_DIAGNOSTIC=1`
and a worktree-local `TMPDIR`. To replay in a fresh worktree, update the
project path guard in the scratch entry to that worktree, create
`.tmp/native-runs` and use unused capture log and JSON paths. The
executable SHA-256 matched before and after capture
(`394b79199c3467423883badfc1b00270781d62ac0f5724a7d6ef0568454aae7d`).

| Retained diagnostic artifact under `.tmp/` | SHA-256 |
| --- | --- |
| `krn05-profile.patch` | `e322cec3bc1e16dd3ef60e3672b00db4d9f0971f12d8d2806422e706942aaf8e` |
| `krn05-profile-capture.py` | `d15a58cb9551f0449cd390abd8c56630e68b09d85364ac82a69fca0887addc25` |
| `krn05-profile-launch.log` | `c90fef2e27588e4d00f0efae429eda616c318a6f8f777e87a7e3ac99312846d6` |
| `krn05-profile.json` | `bbdbc1923874a1206102f433e2f17734410e82edddfbc225dcab3d47ea949493` |

#### Paired point color representation

An animation-disabled diagnostic on the same Mac compared the current
per-point arrays to one scalar per color field for layouts with no flags.
The scratch patch used base `ca11603c0346f0cd59e1b3446116100372c1f3ab`.
Both modes ran in the same executable. For each pair, two fresh charts used
the same backend-generated layout. Across six rounds each fixture occupied
each position once with arrays first and once with scalars first. The
container, theme, font preload and Chart.js timing hooks matched the
animation-disabled render profile.

All 36 timed mounts checked labels, series data, canvas dimensions and both
point color fields on every dataset. The array mode checked every entry
against the dataset's base color. The scalar mode checked the exact base
color string. The probe checked the resolved fill and stroke on the first,
middle and last line points, then compared every canvas RGBA byte within
each pair after timing. The capture verified all 18 distinct database paths
and the expected payload sizes. A separate untimed two-line control ran
both modes with an explicit flag at the middle point. Both modes retained
the arrays and matched the resolved flag and neighbor colors, the
unflagged series at the same index, and the complete canvas buffer.

| Resources × days | Interval | Array median, ms | Scalar median, ms | Paired reduction median, ms | Paired reductions in capture order, ms | Reduction median, array first / scalar first, ms |
| --- | --- | ---: | ---: | ---: | --- | ---: |
| 32 × 90 | Mount to `afterRender` | 19 | 15 | 4 | 38, 4, 5, 3, 4, 4 | 5 / 4 |
| 32 × 90 | Config | 1 | 1 | 0 | 2, 0, 1, −1, 0, 0 | 1 / 0 |
| 32 × 90 | `afterLayout` to `afterUpdate` | 12 | 8 | 4 | 14, 4, 3, 4, 3, 4 | 3 / 4 |
| 128 × 90 | Mount to `afterRender` | 142 | 126 | 18.5 | 34, 20, 14, 18, 11, 19 | 14 / 19 |
| 128 × 90 | Config | 4.5 | 5 | 0 | 0, −1, 0, −1, 1, 0 | 0 / −1 |
| 128 × 90 | `afterLayout` to `afterUpdate` | 120 | 104.5 | 17 | 33, 20, 14, 16, 10, 18 | 14 / 18 |
| 128 × 720 | Mount to `afterRender` | 1,141 | 1,011 | 123 | 98, 182, 97, 151, 87, 148 | 97 / 151 |
| 128 × 720 | Config | 34.5 | 33 | 1 | 1, 2, 1, 2, 1, 1 | 1 / 2 |
| 128 × 720 | `afterLayout` to `afterUpdate` | 955.5 | 833.5 | 116.5 | 100, 171, 100, 139, 93, 133 | 100 / 139 |

The reduction is array time minus scalar time within each pair. Both
orders favored scalars for mount and the after-layout interval in every
fixture. The difference varied by arm order, which tracked round parity.
The first 32 × 90 array mount took 60 ms versus 18–19 ms on the other
array mounts for that fixture. Config intervals were
mixed or close to the timer's resolution, so they are inconclusive.
About one second of mount time remained at the largest size. This
isolates the effect of the color representation in this diagnostic.
Individual Chart.js functions, CPU time, first presentation, tooltip
interaction, peak memory and other platforms were outside the capture.
This experiment used a scratch implementation. See the [production change and
its limits](#krn-05-histogram-point-colors-2026-12-04).

In the detached worktree, `make build` built the bundle.
`python3 .tmp/krn05-color-capture.py` ran the bundle through the isolated
native launcher with the diagnostic environment from the prior profile.
Replay uses unused output paths, a worktree-local `.tmp/native-runs`
directory and the scratch entry's project path guard adjusted to that
worktree. The executable SHA-256 matched before and after capture
(`f1858806f1aa6820e1993c4d4e438f6194e3c5f249b03e810d9680daa98a13ae`).

| Retained diagnostic artifact under `.tmp/` | SHA-256 |
| --- | --- |
| `krn05-colors.patch` | `2966b8401542d68c72e1f6c0f517b5337e224ee1a1bfb9aba1c331a6019a4e8c` |
| `krn05-color-capture.py` | `7cea77edba2ac5b4247424e2c1c62f59777b8959b9f29d7ba9c4a00d75a4281a` |
| `krn05-color-launch.log` | `63e88f8689559dde50a4446847788064e8ff365806df9e6d74714b01d4b44735` |
| `krn05-color.json` | `8b9767bef9fe7fe2b582472229528df84668b826ec9118bb94fe463ed871f3a5` |
