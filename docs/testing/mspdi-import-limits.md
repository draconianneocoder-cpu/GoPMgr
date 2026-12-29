<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# MSPDI import limits

MSPDI import keeps the existing 64 MiB file cap and does not gain a task, resource, or assignment count. The allocation, entity, nesting, and short digit-run figures were printed by a temporary test that is not in the tree. The 200,000-digit regression and `FuzzFromMSPDI` are the checks that remain. Host: Linux. Go 1.27.4. The figures before the parser change are from `main` at `c5dd1e0d7274160393c038cc7d921a31a87f0eef` on 2026-12-01.

## Count limits (owner decision 2026-12-01)

An import takes at most 100,000 tasks by default (`export.DefaultMSPDITaskLimit`). The task limit is the one setting. Assignments follow it at two per task (`MSPDIAssignmentsPerTask`, owner decision 2026-12-01, so a 100,000-task file may carry 200,000 assignments), and resources one to one. Predecessor links are capped at four per task (`MSPDILinksPerTask`): schedules carry one to three links per task, and without this a file of ten tasks could bring millions of links. A real schedule averaging more than two assignments per task reaches the assignment cap before the task cap.

The counts are taken before the file is decoded. `countMSPDI` streams the file and counts each element by its parent's name and its own. It keeps one byte per open element; the XML decoder also keeps its own stack of open element names, as the decode does. A file over the limits is therefore refused before the decode allocates per element. Measured on an Apple M4 with 32 GB (macOS, Go 1.27.4): a file of 2,200,642 minimal tasks, just under 64 MiB, was refused in 0.88 to 0.90 s over three runs, with the live heap peaking 61 MiB above its level before the call (sampled every millisecond after a collection). The decode of a file that size would allocate about 5.7 GB (above). It counts any `Task` under a `Tasks`, at any depth, so it never counts fewer than the decode reads; `FuzzFromMSPDI` checks that on every input. `FromMSPDIWithOptions` is the only exported way into the parser, and it takes the limits.

A refused file is not imported at all, and the message gives the file's count and the limit, for example: "This schedule has 100,001 tasks, more than the 100,000 GoPMgr imports, so nothing was imported."

Each account keeps its own limit in `import-limits.json` in its data folder, read with a 4 KiB bound and checked in Go: a value that is unreadable, off the 50,000 step, or outside 50,000 to 2,500,000 (`MaxMSPDITaskLimit`, about where the 64 MiB file cap stops more tasks fitting) reads as the default. In Settings, under Large schedule imports, a user can choose another step; a limit above 100,000 is applied only after the user confirms a warning that a large file can use several gigabytes of memory and that GoPMgr may stop responding or close (`SetImportTaskLimit`, which refuses it unconfirmed). The decision also asks for an optional measurement of the computer that recommends safe limits.

An import uses the project open when the file picker starts and reads the
import limit from the account active at that point. If you close, switch, or
reopen the project, or change accounts before the import starts saving, GoPMgr
asks you to try again. The interrupted import leaves both the chart list and
the project start date untouched. If saving has already started, a project
or account change waits for the save to finish.

When an import adopts a start date, GoPMgr saves the date, the new chart,
and both audit entries together. A save failure leaves all four changes
unwritten. If the date changed since import preparation, GoPMgr asks you
to try again so the chart can use the current date.

If the file contains levelling delays to interpret, GoPMgr also checks
the effective project start and country work calendar in the save
transaction. A change during preparation asks you to retry before
creating the chart. This includes a start date added while the import
was preparing to skip otherwise valid delays. Equivalent date formats
for the same local calendar day are accepted when no date is being
adopted. Changes to resource capacity remain covered by the saved
chart's stale-levelling warning.

## Measuring the computer

**Measure this computer** (`MeasureImportCapacity`) imports synthetic schedules of 10,000, 20,000 and 40,000 tasks through the real import (`importMSPDIInto`: count, parse, chart, levelling delays, CPM layout, save) into a new encrypted database in a temporary folder, which is removed afterwards. Each schedule is reproducible: an acyclic network with two links to earlier tasks, two assignments per task, one resource per ten tasks and a levelling delay on every tenth task, so the import takes its most expensive path. Each size is imported twice, because the heap peak of the same import differed by up to 1.8 times between runs (time agreed within 2%); the higher reading of each decides. For each run it records the time taken and the peak of the Go heap's objects (`/memory/classes/heap/objects:bytes`), sampled every millisecond above its level after a collection. That figure includes garbage not yet collected, so no further headroom factor is applied. It does not include memory the SQLCipher engine allocates in C.

The recommendation (`recommendImportLimits`) uses the worst memory and time per task of any measured run, and recommends nothing if any run read no memory or no time. The recommended limit fits in the [share for every large task](../review/heavy-work-memory-owner-decision-2026-12-28.md): 25% of installed memory and, where the system says what is available (Linux, and Windows since 2026-12-29; macOS reports installed memory only), at most half of that and 1 GB less than it. It assumes at least the memory per task by which an import is [admitted](#the-share-of-memory), so that the memory estimate does not refuse a schedule like the measured ones at a limit that was offered. A file with more links or text for each task can still be refused, and so can one over the 64 MiB file cap, or one whose chart would be [too large to save](resource-resilience-assurance.md#imports-histograms-and-levelling-keep-a-chart-small-enough-to-save-mi-4) (since 2026-12-29). On Linux a lower limit set for GoPMgr, as in a container, [takes the place of installed memory](resource-resilience-assurance.md#a-memory-limit-set-for-gopmgr-counts-mem-01) (since 2026-12-29). Until 2026-12-29 there was also an upper range, up to 40%. Until 2026-12-29 the measurement could not read memory on Windows and refused there (owner decision 2026-12-02); [now it can](resource-resilience-assurance.md#the-memory-of-a-windows-computer-is-read-mem-01). Nothing beyond ten times the largest measured size is offered as measured, and nothing beyond that size at all when memory or time per task rose more than 20% from the smallest size to the largest. Each offered step shows its estimated import time; one over five minutes is marked slow. A computer whose recommendation is below the default is told so; the default is not lowered. The measurement stops before a size projected to use more than 10% of the memory, and after a size that took more than 10 s. One measurement runs at a time, and its result belongs to the session. Go checks the report's recommended limit for choices above the default. Every choice above the default requires warning confirmation.

Within the same desktop app instance, a measurement and a real MSPDI file
import cannot overlap. The first operation admitted proceeds, and the other
returns a busy error with instructions to retry after it finishes. A file import
takes admission after file selection and format routing, before it touches the
file, and holds it through save and file close. A measurement holds admission
from before reading memory through publishing or discarding the report. File
imports remain eligible to run together. Other workloads can still affect the
measurement.

Since 2026-12-28 an import and a measurement also take a turn among all [large
tasks](resource-resilience-assurance.md#one-large-task-at-a-time-mi-5), so two imports, or a
measurement and a report, no longer run together. The refusal above still applies
while the other one runs or waits.

### The share of memory

Since 2026-12-29 an import is also held to the 25% that any large task may use ([owner
decision](../review/heavy-work-share-owner-decision-2026-12-29.md)). The count that
enforces the limits above also counts the text that is kept. From both, and before the file is
decoded, `importMemory` estimates what the import takes: 10 MB, 2 bytes for each byte of the
file, 2,600 for each task, 520 for each link, 215 for each resource and assignment, and 9
for each byte of text. With the measurement's own schedules that is about 5,700 bytes a
task, or some 370,000 tasks on an 8 GB computer and 180,000 where memory cannot be read.
A file of such tasks reaches the 64 MiB file cap first, at about 140,000. How the
estimate was made is in the
[record](resource-resilience-assurance.md#the-memory-share-for-every-large-task-mr-1).

The admission tests use a real project database. A held connection pauses
preparation, and a SQLite commit hook pauses the transaction after preparation.
Releasing admission between those points let the memory probe run and failed
the commit test. The sampling test checks that a refused file import writes
neither a chart nor a project start date, and can succeed on retry.

It measures importing in GoPMgr's own process. Opening and drawing the chart happens in the window's WebView process, which it does not measure, and editing at these sizes is not qualified (ARC-05, DEC-HARDWARE).

Measured on an Apple M4 with 32 GB (macOS, Go 1.27.4), two runs: 10,000 tasks took 1.99 to 2.03 s with a heap peak of 43 to 78 MiB; 20,000 tasks took 12.1 to 12.3 s with 153 to 238 MiB; the measurement then stopped for time. Time per task rose about sixfold, so no raise was recommended. A profile put 92% of the time in `kernel.DayOffset`'s day-by-day calendar walk (KRN-03 in STATUS). After that fix (2026-12-02), on the same computer, two measurements: 10,000 tasks took 0.38 to 0.42 s with a heap peak of 41 to 81 MiB; 20,000 tasks 0.92 to 1.03 s with 160 to 243 MiB; 40,000 tasks 1.98 to 2.12 s with 484 to 763 MiB. Time per task now holds at about 0.05 ms, but memory per task rose from about 8 KiB to about 19 KiB, so no raise was recommended still (KRN-04 in STATUS: an allocation profile puts the fastest growth in `kernel.ResourceUsage` and `charts.Layout`; an import does not call the second since 2026-12-28). That measurement offered no increase on the reference Mac. The WBS aggregate cap of 10,000 nodes and the tabular import cap of 10,000 rows are distinct limits (ADR-010) and are unchanged. The 50,000-activity editing target is still not qualified and waits on DEC-HARDWARE: these limits govern importing, not editing.

The file cap is `maxMSPDIImportSize` in `internal/desktop/app_charts.go`. An import through the app reaches the count check only after that cap.

## KRN-04 detector and Settings policy

The candidate changes overallocation detection to reuse one working-day demand
buffer across resources. Membership runs let the detector skip days with no
assignments. The resource histogram still consumes the dense profiles. The
detector preserves the existing task-map summation order, repeated split-day
contributions and sorted participant order.

Paired tests used Go 1.27.4, the built-in synthetic MSPDI workload, two imports
per size into fresh temporary encrypted databases, and the existing report
formula. The baseline is `f919cd8b`. The candidate kernel source has SHA-256
`16299eb01e73964f885e6ad8ad878da13242e722c84d5e3b4f33077ad9353b73`.
The temporary test calls `measureCapacity(capacitySizes, mem, runCapacitySample)`
with the host memory snapshot from `sysmem.Read`. The table records the
backend reports from that probe. Settings was outside the probe scope.
All runs reached 40,000 tasks without stopping early.

| Host and build | Memory input | 10,000 peak heap and time | 20,000 peak heap and time | 40,000 peak heap and time | Superlinear | Extrapolation cap | Recommendation / upper limit |
| --- | --- | --- | --- | --- | --- | ---: | ---: |
| Apple M4, baseline | 32.00 GiB total | 80.4 MiB, 0.360 s / 60.3 MiB, 0.357 s | 160.0 MiB, 0.808 s / 159.1 MiB, 0.803 s | 604.6 MiB, 1.791 s / 614.9 MiB, 1.765 s | true | 0 | 0 / 0 |
| Apple M4, candidate | 32.00 GiB total | 44.8 MiB, 0.361 s / 42.6 MiB, 0.355 s | 71.8 MiB, 0.794 s / 85.1 MiB, 0.834 s | 154.2 MiB, 1.825 s / 146.2 MiB, 1.702 s | true | 0 | 0 / 0 |
| Ubuntu x86-64, baseline | 30.28 GiB total, 26.12 GiB available | 54.2 MiB, 1.175 s / 79.7 MiB, 1.207 s | 135.5 MiB, 2.648 s / 153.2 MiB, 2.593 s | 711.9 MiB, 5.601 s / 483.8 MiB, 5.467 s | true | 0 | 0 / 0 |
| Ubuntu x86-64, candidate | 30.28 GiB total, 26.71 GiB available | 38.1 MiB, 1.125 s / 38.6 MiB, 1.294 s | 73.4 MiB, 2.564 s / 88.1 MiB, 2.557 s | 170.5 MiB, 5.188 s / 161.9 MiB, 5.138 s | false | 400,000 | 400,000 / 400,000 |
| Apple M4, allocation profiling, baseline | 32.00 GiB total | 52.5 MiB, 0.378 s / 79.7 MiB, 0.377 s | 161.1 MiB, 0.845 s / 217.9 MiB, 0.849 s | 767.6 MiB, 1.855 s / 612.4 MiB, 1.832 s | true | 0 | 0 / 0 |
| Apple M4, allocation profiling, candidate | 32.00 GiB total | 36.4 MiB, 0.370 s / 41.9 MiB, 0.368 s | 85.1 MiB, 0.807 s / 74.0 MiB, 0.804 s | 170.6 MiB, 1.709 s / 170.4 MiB, 1.703 s | false | 400,000 | 400,000 / 400,000 |

In the ordinary Mac run, peak heap per task fell from 10,000 to 40,000,
but worst time per task rose by about 26%, above the formula's 20% cutoff.
Across the profiled Mac sample series,
cumulative allocations attributed to detector calls fell from about 975 to
38 MB in the profile. Layout still accounted for about 1,305 MB cumulative
across the candidate run, including layered parsing and layout. The profile
measures allocation traffic and the table reports sampled peak Go heap.
WebView memory was outside the measurement scope.

In a separate detector benchmark with 256 occupied resource-days and an
unassigned span of 18,000 days, the median allocation fell from about 37.8 MB
to 222 KB per call and median runtime fell from 8.42 ms to 0.082 ms. The
10,000-task whole-day and fractional-day benchmarks retained exact breach
and participant counts. Median runtime changed from 7.31 to 6.72 ms and
12.20 to 11.58 ms respectively. The allocation regression failed on the
baseline. Temporary faults removing addition-order preservation and omitting
buffer reset both triggered their assertions.

The detector candidate sometimes offered 150,000 through 400,000 tasks in
steps of 50,000. The previous policy let those recommended choices apply
without a warning. The maintainer approved requiring confirmation for
every choice above the 100,000-task default. Settings and the Go setter
enforce the same threshold. The report still labels its recommended and
upper ranges and bounds the measured choices above the default. These runs
measured imports through 40,000 tasks. Larger offers are extrapolations.

### Detector consolidation

The consolidation retained the reusable buffer from `8f6ade50` and
adapted the dense-reference test from `c6dca98f`. The alternative stores
and sorts one demand contribution per assignment-day before compacting
the slices. A paired local Apple M4 benchmark ran each exact branch with
three 100 ms samples per fixture. The reported bytes are allocations per
call. Every fixture included an unassigned task setting an 18,000-day
horizon, and none produced a breach.

| Fixture | Reusable buffer, median | Materialized assignment-days, median |
| --- | ---: | ---: |
| 256 one-day tasks, 256 resources | 222 KB, 0.080 ms | 100 KB, 0.089 ms |
| 256 tasks spanning 1,000 days, 16 resources | 184 KB, 3.19 ms | 21.5 MB, 12.04 ms |
| Eight one-day tasks assigned to 1,024 resources each | 1.21 MB, 37.18 ms | 1.53 MB, 22.32 ms |

The reusable buffer avoids storing every assignment-day on long overlaps.
Its demand pass scans each task's assignments once per resource that task
uses, which costs time in the high-fan-out fixture. The 1,800-case test
compares full detector records and task flags to the pre-KRN-04 traversal
for whole-day, split and fractional schedules. The hand oracle also
checks that a nonfinite contribution on one resource stays isolated
from a clean resource on the same day.

## What the file bytes already bound

`encoding/xml` does not expand an entity declared in a DTD. A document that defined `lol2` as ten copies of `lol`, then used `&lol2;`, failed in 55 to 77 microseconds across four runs. The error was `invalid character entity &lol2;`. Entity expansion does not make the text larger than the file.

Nesting does not grow the Go call stack on this schema. Unmatched elements are skipped by `Decoder.Skip`, which counts depth in a loop. A document of 120,000 nested `Tasks` elements, parsed with the process stack limit set to 8 MiB, returned `mspdi: no importable tasks found` and did not panic. That run took about 51 ms. No nesting cap was added.

## What the file bytes do not bound

Sibling tasks allocate more memory than the file holds. Each task was `<Task><UID>n</UID></Task>`. `TotalAlloc` is every byte allocated during one parse, including short-lived buffers. It is not the retained heap. One run at each size:

| Tasks | Input bytes | TotalAlloc bytes |
| --- | --- | --- |
| 1,000 | 26,927 | 1,649,736 |
| 10,000 | 278,928 | 22,193,768 |
| 40,000 | 1,148,928 | 97,358,232 |

At 40,000 tasks the file uses 28.72 bytes per task and the parse allocates 2,434 bytes per task, 84.7 allocated bytes per input byte. Repeats moved the 1,000-task `TotalAlloc` by a few kilobytes. The 40,000-task figure stayed on 97,358,232.

If those per-task sizes held, a 64 MiB file of the same shape would hold about 2.34 million tasks and allocate about 5.69 billion bytes during the parse. Longer UIDs take more than 28.72 bytes, so a 64 MiB file holds fewer tasks than that count. The figure is an extrapolation from one shape, not a retained-heap measurement. It is why the count limits above were set.

## Duration text

`isoHoursToDays` used to append each digit to a new string. A long digit run is not a duration, and the function returns 0, but the time grew near the square of the length:

| Digits | Time | Result |
| --- | --- | --- |
| 1,000 | 0.37 ms | 0 |
| 4,000 | 3.1 ms | 0 |
| 16,000 | 35 ms | 0 |
| 64,000 | 0.50 s | 0 |

Four times the digits took about 8 to 14 times as long, toward the 16 times a square predicts. Later 64,000-digit repeats were 0.49 to 0.57 s. A 200,000-digit run took 4.80 s, against about 4.9 s predicted from the 0.50 s measurement. The scan now reads the number in place. The same test passes in 0.00 s of `go test` time and still returns 0. No length cap was added.

## Values the parser no longer keeps

A start date is the first 10 characters of `StartDate`, after surrounding whitespace is removed, only when those characters are a real `YYYY-MM-DD`. `not-a-date!!` used to produce `not-a-date`. `2026-02-31T00:00:00` used to produce `2026-02-31`. Both are now empty. `2026-06-01T08:00:00` is still `2026-06-01`, including when whitespace surrounds it.

A duration is read from its hours, minutes and seconds. Each part is a digit run, and one of up to 309 digits is a finite number near the float64 limit, so two such parts summed to +Inf. The import succeeded, and `encoding/json` then refused to store the chart (`json: unsupported value: +Inf`). Since 2026-12-01 a duration that is not a finite number is 0, as other unreadable durations are. A longer run already failed to parse and gave 0.

`NaN` is not a percent, a lag, or an assignment unit. The parser used to return those values. `encoding/json` cannot encode `NaN`, so a chart built from that result cannot be stored. A non-finite percent stays 0. A non-finite lag drops that predecessor. A non-finite unit drops that assignment. A finite percent outside 0 to 100 is unchanged. A negative lag, which is a lead, is unchanged.

Each such value is counted in the import receipt that is stored with the chart, so the loss can be reviewed: `skipped_links` for links left out, `skipped_assignments` for assignments left out, and `reset_values` for durations and percents set to 0.

## Fuzz target

`FuzzFromMSPDI` feeds any bytes to `FromMSPDIWithOptions` with every import option on. An error must return an empty project. A success must contain tasks, a start date that is empty or `YYYY-MM-DD`, finite durations, percents, lags, and units, links only to imported tasks, and the same project on a second parse. The seeds run under `go test`. One fuzz run after the parser change used 4 workers for 45 seconds, executed 369,256 inputs, found 16 new inputs, and passed. That run does not prove every input is safe.

```sh
go test -count=1 -timeout 180s -run '^$' -fuzz '^FuzzFromMSPDI$' -fuzztime 45s ./internal/export
```
