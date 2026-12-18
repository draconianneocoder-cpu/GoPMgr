<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# PS-04 performance qualification plan (OWN-10)

**Status:** plan. The maintainer approved preparing it on 2026-10-27 ([owner decisions](../review/PS-04-owner-decisions-2026-10-27.md), item 2).

**What it is not:**
- **Not budgets.** Every number in §4 is provisional until representative fixtures and native-platform measurements justify approval.
- **Not results.** Nothing here is a PASS.

**Source:** PS04-QUAL-005 §6–7 (the PS-04 unified acceptance matrix, received 2026-10-27, not in this repository; SHA-256 in [resource-overallocation-contract.md](resource-overallocation-contract.md)). Its measurement rules are adopted below unless marked otherwise.

## 1. Hardware profiles

The [2026-11-30 owner decision](../review/owner-decisions-2026-11-30.md)
designates the development hosts for minimum and reference measurements.
Record exact host, OS and WebView versions for native runs.

| Profile | Host | Use |
| --- | --- | --- |
| HW-MIN | 4-CPU x86-64 Linux development server | Minimum-profile measurements and budget setting |
| HW-REC | Apple Silicon development Mac | Reference measurements |
| HW-STRESS | High-memory x64 or ARM64 runner with fast NVMe (candidate) | T3 and pathological inputs |
| HW-S0 | 4-vCPU, 16 GB Linux container | Historical S0 comparison |

**Platforms:**
- macOS (WKWebView), Windows x64 (WebView2) and Linux x64 (WebKitGTK), each only where the release officially supports it.
- A platform without a real run is BLOCKED. A cross-compile is not a run.

## 2. What is measured

Each operation has one clock, from the user's action to the correct, complete result. Stage timings (SQL, kernel, Wails bridge, parse, paint) are recorded inside each trace, never added up across operations.

| ID | Operation | Clock stops when |
| --- | --- | --- |
| PERF-OPEN | Open an encrypted project | The format check, decryption and any approved migration are done and the workspace is usable |
| PERF-FIRSTVIEW | First Gantt view (warm, and from a cold launch) | Correct rows and bars are painted, with keyboard focus available |
| PERF-EDIT-TEXT | Edit a name or note | The encrypted commit, audit event and receipt are durable and the row shows as committed |
| PERF-EDIT-SCHED | Edit a duration, link or calendar | The command is durable and the recomputed schedule is visible. Commit and recompute times are also recorded separately |
| PERF-OVERALLOC | Full overallocation detection | Every record, participant ID and flag is produced |
| PERF-CPM | Full CPM | The complete schedule is computed |
| PERF-VP, PERF-PAN | Viewport fetch; pan, zoom and scroll | The requested region is painted |
| PERF-AUDIT | Audit write per edit | The event is durable and verifiable. Bytes per edit are recorded |
| PERF-BACKUP | Backup and restore | The archive is verified, or the restored project reopens |
| PERF-WAL | Mixed reads and edits | WAL growth and checkpoint wait are recorded; integrity verified |
| PERF-IMPORT | Supported full import | The fidelity receipt is written and the first view is valid |
| PERF-EVM | Change the reporting date | The EVM view is correct for the new date |

**Workloads:**
- Task tiers T0 (500), T1 (10,000), T2 (50,000) and T3 (100,000).
- Fixture cohorts:
  - S0-v2, the S0 synthetic generator's mix (seed 20261024) in parallel
    streams under a dominant serial spine, so that T2 stays inside the
    kernel's 18,250-working-day limit
    ([2026-12-16 decision](../review/ps00-s0v2-owner-decision-2026-12-16.md));
  - a balanced parallel schedule;
  - a long, sparse horizon;
  - a split- and calendar-heavy schedule (started: the S0-v2 part-day
    variant covers part-day durations and assignments; splits and
    resource calendars remain);
  - licensed real projects. The real-project cohort is BLOCKED on fixture provenance (DEC-07).

## 3. Sampling and statistics

- **Correctness:** every measured run is checked for correct output first. A fast wrong answer is a failure, not a sample.
- **Frequent operations:** 5 independently launched app sessions × 30 operations each, giving n = 150 per operation, platform and cohort.
- **Cold first view:** at least 30 independent cold launches.
- **p95:**
  - nearest rank over the raw end-to-end samples, with a session-clustered confidence interval;
  - if the interval overlaps the budget, the result is INCONCLUSIVE, not PASS;
  - p99 is descriptive only.
- **Failures and timeouts stay in the denominator.** Completion rate and latency are reported separately.
- **Before-and-after comparisons** run on the same machine with the same toolchain and fixture, with runs interleaved.
- **Slow runs are kept.** One may be excluded only under an infrastructure rule declared before the run, with the record kept.
- **Every raw sample is recorded**, with its trace ID, build SHA, fixture hash, machine, cache state and outcome.

## 4. Provisional targets

The end-to-end engineering candidates below come from PS04-QUAL-005 §6.4
and remain provisional.

| Operation (T2, HW-REC) | Candidate |
| --- | --- |
| PERF-EDIT-TEXT | p95 ≤ 250 ms |
| PERF-EDIT-SCHED | p95 ≤ 1 s to a consistent computed state |
| PERF-FIRSTVIEW | p95 ≤ 1 s |
| PERF-PAN | 30–60 frames per second |
| PERF-OVERALLOC | Under a second on realistic schedules; huge outputs budgeted separately |
| PERF-AUDIT | Bytes per edit grow with the change, not with the schedule |
| PERF-CPM | No regression against the verified baseline |

### Provisional backend regression budgets

The maintainer accepted these ceilings for the next comparison run on
2026-12-18 (option 2A). They were rounded above the largest observed
nearest-rank p95 across the two approved synthetic cohorts and both
operations for each host and tier. Score each cohort and operation
separately so pooling cannot hide a slow workload.

| Tier | HW-REC observed p95 up to | HW-MIN observed p95 up to | Provisional ceiling for HW-REC / HW-MIN |
| --- | ---: | ---: | ---: |
| T1 (10,000 tasks) | 87.2 ms | 257.0 ms | 100 / 300 ms |
| T2 (50,000 tasks) | 622.15 ms | 1,482.1 ms | 750 / 1,750 ms |

These ceilings apply to the next two-host Layer A comparison. Any
enforcement change requires its own review.
Retain every planned run and require each result to agree with the oracle.
An interval that overlaps its ceiling remains inconclusive under §3.
Report an above-ceiling regression for investigation with the exact
fixture, source and host load. The T2 layout on HW-MIN already exceeds
one second in-process. Keeping the one-second HW-REC first-view design
target requires native measurements of bridge, parse and paint costs.
Keep the existing editing and interaction targets provisional until the
corresponding workload has been measured end to end.

Keep memory as an observation for now. T2 child-process peaks reached
616 MiB, including setup and the oracle. T3 reached 1,099 MiB and its
largest in-process layout body was 65,737,265 bytes. These figures do
not include the native WebView and do not isolate the operation's live
memory. Before proposing an admission or process cap, measure the
combined host and WebView peak, incremental memory, and whether saves
finish during admission pressure on both designated hosts. T3 remains
a diagnostic stress tier. SQA-024 still needs its own accepted workload,
budget and evidence.

## 5. Where each operation stands

| Operation | Evidence today | Status |
| --- | --- | --- |
| PERF-OVERALLOC | Kernel benchmark after RES-A-1, on the development machine: T2 45.9 ms, T3 99.4 ms ([contract](resource-overallocation-contract.md)) | Diagnostic only. See the current two-host kernel measurement below. Native end-to-end NOT RUN |
| PERF-CPM | S0: 205 ms at T2 in the S0 container | Diagnostic only |
| PERF-EDIT-TEXT, PERF-AUDIT | S0: 2.5 s p50 and 35.5 MB per edit at T2 | Diagnostic; the normalized store (ADR-011) is not built |
| PERF-FIRSTVIEW | Backend `LayoutChart` only, oracle-checked, in a development container and on HW-MIN and HW-REC ([Layer A](#layer-a-backend-baseline)) | Diagnostic only. Native first view NOT RUN; needs a native timing harness |
| SQA-024 (PS-02 audit at T2) | `AuditSchedule`, oracle-checked, in a development container and on HW-MIN and HW-REC ([Layer A](#layer-a-backend-baseline)) | Diagnostic only. No budget is set, so there is no pass or fail |
| PERF-VP, PERF-PAN | None | NOT RUN; needs a native timing harness |
| PERF-OPEN, PERF-BACKUP, PERF-WAL, PERF-IMPORT, PERF-EVM, PERF-EDIT-SCHED | None | NOT RUN |

**Blocked until:**
- representative fixtures are approved (DEC-07);
- a native timing harness exists, which is an implementation slice needing its own approval.

### 50,000-task kernel diagnostic

On 2026-12-11, both hosts ran the existing T2 whole-day overallocation
benchmark from `0ca17b3e90dd53fb3c90be42dbbda91379ca6d9a`, using
Go 1.27.5. The synthetic fixture uses 50,000 tasks, 1,250 possible
resources, a 400-day horizon and PCG seeds 20261027 and 50000.

```sh
GOWORK=off GOTOOLCHAIN=go1.27.5 GOMAXPROCS=4 go test ./internal/kernel \
  -run '^$' -bench '^BenchmarkDetectOverallocationsWithPlanLarge$/^T2_50000$' \
  -benchmem -benchtime=1s -count=3 -cpu=4
```

| Host | ns/op by run | Iterations by run | B/op by run |
| --- | --- | --- | --- |
| HW-REC Apple M4, Mac16,10, 10 cores, 32 GiB, macOS 27.2.1 (26B131), arm64 | 62235162, 61135728, 57740206 | 19, 19, 20 | 51334362, 51334078, 51334080 |
| HW-MIN Intel Core i5-4570S, 4 CPUs, 31754804 kB MemTotal, Linux 7.0.0-48-generic, amd64 | 133184363, 135218567, 137246134 | 8, 8, 8 | 51334094, 51334080, 51334078 |

All six samples reported 444865 allocations/op. Each benchmark's
untimed preflight counted 97759 breaches and 238540 task references.
These counts are descriptive. Allocation volume per operation differs
from peak memory. The diagnostic covers one whole-day kernel fixture.
SQA-024, native latency, peak memory, representative cohorts and
numeric budgets remain open.

### Layer A backend baseline

Layer A is an automated harness that needs no operator
([`ps00bench`](../../spikes/adr010-s0-baseline/README.md#ps-00-layer-a-ps00bench)).
It drives the real desktop `App` without a window: it creates an
account and an encrypted project, saves the chart, then times
`LayoutChart` (Gantt) or `AuditSchedule` from the call to the returned
result. Each result is compared with an independent oracle (a separate
forward pass and resource overload sweep) before it counts. It follows
§3: 5 independently launched sessions × 30 operations, failures kept in
the denominator, nearest-rank p95 with a session-resampled 95% interval.
It does not measure the WebView, painting or cold launch, so it is not
PERF-FIRSTVIEW.

On 2026-12-16 it ran the harness committed as `806c5ec`, with Go 1.27.5
and `GOMAXPROCS=4`. The binary was built from the working tree just
before that commit, so it embeds `c4f38c1` marked modified; the harness
sources were committed unchanged. Later runs record the binary's own
embedded revision. It ran in a 4-vCPU, 16 GB Linux development
container (Intel Xeon @ 2.30 GHz, kernel 6.18.44). **This is neither HW-MIN nor HW-REC.** All 1,200
samples matched the oracle
([evidence](../../spikes/adr010-s0-baseline/evidence/linux-amd64-container-ps00.jsonl)).

| Cohort | Tasks | Operation | Valid | p50 ms | p95 ms (95% interval) | Session peak RSS |
| --- | --- | --- | --- | --- | --- | --- |
| S0-v2 | 500 | Gantt layout | 150/150 | 7.8 | 10.8 (10.3–12.1) | 207 MiB |
| S0-v2 | 500 | Schedule audit | 150/150 | 4.1 | 6.3 (5.9–6.6) | 207 MiB |
| S0-v2 | 50,000 | Gantt layout | 150/150 | 1,039 | 1,194 (1,148–1,206) | 476 MiB |
| S0-v2 | 50,000 | Schedule audit | 150/150 | 1,034 | 1,194 (1,178–1,220) | 576 MiB |
| S0-v2 part-day | 500 | Gantt layout | 150/150 | 8.0 | 11.5 (10.5–12.9) | 207 MiB |
| S0-v2 part-day | 500 | Schedule audit | 150/150 | 4.4 | 6.6 (6.1–6.8) | 207 MiB |
| S0-v2 part-day | 50,000 | Gantt layout | 150/150 | 1,222 | 1,417 (1,364–1,438) | 521 MiB |
| S0-v2 part-day | 50,000 | Schedule audit | 150/150 | 1,154 | 1,314 (1,260–1,337) | 589 MiB |

- Peak RSS is the whole session process. Account creation and project
  setup alone reach about 205 MiB, as the T0 rows show.
- At T2 the backend alone is above the §4 PERF-FIRSTVIEW candidate
  (p95 ≤ 1 s) before any bridge, parse or paint time. That candidate is
  for HW-REC, so this is a warning, not a result.
- The original S0 generator cannot be laid out at T2: its chain exceeds
  the kernel's 18,250-working-day limit. That is why cohort 1 is S0-v2.
- Still open: the split and resource-calendar part of cohort 4, the
  other cohorts, native timing (Layer B) and budgets. The designated-host
  runs are below.

#### Designated hosts, 2026-12-16

Both hosts ran a binary built from a clean checkout of `main` at
`b28ceb13`, with Go 1.27.5 and `GOMAXPROCS=4`, using the README's
commands. Every record embeds that revision with `build_vcs_modified`
false. The fixture digests match the container run for every cohort and
tier, so all three runs measured the same schedules. On each host all
1,200 samples matched the oracle and all 40 sessions completed.

- HW-MIN: Intel Core i5-4570S, 4 CPUs, 32 GB, Ubuntu 26.04.1, Linux
  7.0.0-48-generic, otherwise idle (load average 0.1 before the run)
  ([evidence](../../spikes/adr010-s0-baseline/evidence/hw-min-linux-amd64-ps00.jsonl)).
- HW-REC: Apple M4, Mac16,10, 10 cores, 32 GiB, macOS 27.3 (26C62)
  ([evidence](../../spikes/adr010-s0-baseline/evidence/hw-rec-darwin-arm64-ps00.jsonl)).
  The host was not idle. macOS Spotlight and media-analysis indexing,
  a virtual machine and the Claude desktop app kept running, with a
  load average of 3.9 at the start and 3.6 at the end. A first run was
  discarded because it overlapped heavy git work on the same Mac: three
  of its four T2 p95 intervals were 100–170 ms wide, against 8–19 ms in
  this run.

| Host | Cohort | Tasks | Operation | p50 ms | p95 ms (95% interval) | Max ms | Session peak RSS |
| --- | --- | --- | --- | --- | --- | --- | --- |
| HW-MIN | S0-v2 | 500 | Gantt layout | 15.6 | 17.4 (17.2–17.5) | 19.0 | 198 MiB |
| HW-MIN | S0-v2 | 500 | Schedule audit | 5.7 | 7.4 (7.1–7.5) | 8.3 | 198 MiB |
| HW-MIN | S0-v2 | 50,000 | Gantt layout | 1,244 | 1,280 (1,267–1,290) | 1,335 | 460 MiB |
| HW-MIN | S0-v2 | 50,000 | Schedule audit | 1,206 | 1,245 (1,238–1,250) | 1,271 | 582 MiB |
| HW-MIN | S0-v2 part-day | 500 | Gantt layout | 16.0 | 17.9 (17.6–18.2) | 18.6 | 198 MiB |
| HW-MIN | S0-v2 part-day | 500 | Schedule audit | 5.9 | 8.0 (7.9–8.3) | 10.1 | 198 MiB |
| HW-MIN | S0-v2 part-day | 50,000 | Gantt layout | 1,453 | 1,482 (1,475–1,488) | 1,520 | 502 MiB |
| HW-MIN | S0-v2 part-day | 50,000 | Schedule audit | 1,396 | 1,442 (1,435–1,451) | 1,493 | 588 MiB |
| HW-REC | S0-v2 | 500 | Gantt layout | 6.6 | 7.4 (7.1–7.6) | 9.2 | 163 MiB |
| HW-REC | S0-v2 | 500 | Schedule audit | 2.3 | 3.1 (2.7–3.7) | 4.5 | 163 MiB |
| HW-REC | S0-v2 | 50,000 | Gantt layout | 522 | 546 (541–552) | 561 | 486 MiB |
| HW-REC | S0-v2 | 50,000 | Schedule audit | 491 | 520 (510–529) | 538 | 616 MiB |
| HW-REC | S0-v2 part-day | 500 | Gantt layout | 6.8 | 7.2 (7.2–7.3) | 7.7 | 163 MiB |
| HW-REC | S0-v2 part-day | 500 | Schedule audit | 2.4 | 2.8 (2.7–2.8) | 3.1 | 163 MiB |
| HW-REC | S0-v2 part-day | 50,000 | Gantt layout | 609 | 622 (620–627) | 634 | 530 MiB |
| HW-REC | S0-v2 part-day | 50,000 | Schedule audit | 583 | 609 (603–612) | 646 | 594 MiB |

- These are designated-host baselines, not qualification results: no
  budget is set, so nothing here passes or fails.
- On HW-REC the backend alone uses 546–622 ms of the §4 PERF-FIRSTVIEW
  candidate (p95 ≤ 1 s) for Gantt layout at T2. That leaves about
  380–455 ms for the
  bridge, parse and paint, which Layer A does not measure. On HW-MIN the
  backend alone is above 1 s.
- Peak memory is similar on all three hosts: about 160–200 MiB at T0,
  which is mostly account and project setup, and 460–616 MiB at T2.

### T1 on the designated hosts, 2026-12-17

The same approved S0-v2 fixtures and unchanged Layer A harness filled the
10,000-task tier between the earlier T0 and T2 measurements. Both binaries
were built from clean revision `4e293a850301e45863ed582654142ca06da61f01`
with Go 1.27.5. From `spikes/adr010-s0-baseline`:

```sh
GOWORK=off go test ./ps00 ./cmd/ps00bench
GOWORK=off go build -o <scratch>/ps00bench ./cmd/ps00bench
GOMAXPROCS=4 <scratch>/ps00bench -tiers 10000 -out <new-scratch-file>.jsonl
```

The two hosts each recorded 20 completed sessions and 600 oracle-matching
samples. All child sessions reported an encrypted project and all 30 planned
samples. The cohort digests matched across hosts. Readback reconstructed
sample counts, nearest-rank p50/p95, maxima and session peak memory from
the raw rows, allowing for the three-place rounding of per-session RSS.

| Host | Cohort | Operation | Valid | p50 ms | p95 ms (95% interval) | Max ms | Peak RSS MiB |
| --- | --- | --- | --- | --- | --- | --- | --- |
| HW-MIN | S0-v2 | Gantt layout | 150/150 | 231.7 | 240.5 (239.2–242.0) | 245.4 | 212.5 |
| HW-MIN | S0-v2 | Schedule audit | 150/150 | 199.0 | 210.2 (204.3–217.3) | 240.7 | 212.9 |
| HW-MIN | S0-v2 part-day | Gantt layout | 150/150 | 248.4 | 257.0 (256.7–258.8) | 266.5 | 212.8 |
| HW-MIN | S0-v2 part-day | Schedule audit | 150/150 | 215.1 | 225.4 (220.5–236.6) | 241.1 | 213.9 |
| HW-REC | S0-v2 | Gantt layout | 150/150 | 75.9 | 77.6 (77.2–78.4) | 83.7 | 190.1 |
| HW-REC | S0-v2 | Schedule audit | 150/150 | 65.0 | 67.1 (66.5–67.6) | 72.1 | 188.3 |
| HW-REC | S0-v2 part-day | Gantt layout | 150/150 | 84.9 | 87.2 (86.1–87.9) | 89.4 | 189.2 |
| HW-REC | S0-v2 part-day | Schedule audit | 150/150 | 72.1 | 74.7 (74.4–75.4) | 78.6 | 189.5 |

- HW-MIN was the four-core Intel i5-4570S server on Ubuntu 26.04.1. Load
  averages were 0.16/0.09/0.13 at preflight and 5.44/2.12/0.86
  immediately after the build, before launch. The run is baseline evidence
  with that load, with no idle-target claim. UTC run ID `20261218T041820Z`.
  [Raw JSONL](../../spikes/adr010-s0-baseline/evidence/hw-min-ps00-t1-4e293a85.jsonl)
  SHA-256 `f820fed7c93160c65e935be105c4d53708e85bdd78ee0e542a4d467d8ae6987a`.
- HW-REC was the Apple M4 Mac16,10 on macOS 27.3 (26C62). Preflight
  load averages were 1.66/1.60/1.51. UTC run ID `20261218T041615Z`.
  [Raw JSONL](../../spikes/adr010-s0-baseline/evidence/hw-rec-ps00-t1-4e293a85.jsonl)
  SHA-256 `aef89a56cc09a1cfe54ca56282a6491ca0ff98b04aa732bf6d5e178eda201c0f`.

These runs establish a T1 backend baseline. The bounded T3 diagnostic below
extends the same work. Full stress qualification, the remaining cohorts,
native first-view qualification and numeric acceptance stay open.
SQA-024 still depends on OWN-10. The recorded peaks include process setup
and do not establish interactive or save headroom.

### T3 diagnostic stress on the designated hosts, 2026-12-17

The T1 binaries ran the same two approved fixture families at 100,000 tasks
on HW-MIN and HW-REC. Both executables embed clean revision
`4e293a850301e45863ed582654142ca06da61f01` and use Go 1.27.5.

```sh
GOMAXPROCS=4 <saved-ps00bench> -tiers 100000 -sessions 3 -per-session 5 \
  -session-timeout 2m -out <new-scratch-file>.jsonl
```

For each workload, three fresh child processes each used a disposable
encrypted project and attempted five operations. The 2-minute timeout
applied to each child, including setup. All 12 children per host completed,
and all 60 planned samples per host matched the applicable oracle checks.
Readback checked sample and session indices, counts, statuses, fixture digests
and revisions, then recomputed the median, maximum and peak memory from the rows. The two hosts'
cohort digests matched. This reduced sample is descriptive. The harness
includes p95 estimates in raw output, but those estimates are outside this
diagnostic's conclusions.

| Host | Cohort | Operation | Valid / planned | Min / median / max ms | Peak RSS MiB |
| --- | --- | --- | --- | --- | --- |
| HW-MIN | S0-v2 | Gantt layout | 15/15 | 2494.3 / 2553.8 / 2603.5 | 798.2 |
| HW-MIN | S0-v2 | Schedule audit | 15/15 | 2456.9 / 2536.7 / 2628.9 | 1087.4 |
| HW-MIN | S0-v2 part-day | Gantt layout | 15/15 | 3034.4 / 3079.1 / 3174.8 | 899.4 |
| HW-MIN | S0-v2 part-day | Schedule audit | 15/15 | 2979.5 / 3052.3 / 3158.7 | 1080.4 |
| HW-REC | S0-v2 | Gantt layout | 15/15 | 851.8 / 868.4 / 881.1 | 891.0 |
| HW-REC | S0-v2 | Schedule audit | 15/15 | 869.9 / 892.6 / 905.6 | 1099.1 |
| HW-REC | S0-v2 part-day | Gantt layout | 15/15 | 1104.5 / 1114.2 / 1144.0 | 978.6 |
| HW-REC | S0-v2 part-day | Schedule audit | 15/15 | 1096.9 / 1118.6 / 1128.1 | 1068.5 |

- HW-MIN, four-core Intel i5-4570S on Ubuntu 26.04.1, had launch load
  averages 0.04/0.87/0.77. UTC run `20261218T042505Z`. Binary SHA-256
  `52191485f509fca497e8c0127b7dbc6e90abb33188308fbfd3cc9a497a5480ba`.
  [Raw JSONL](../../spikes/adr010-s0-baseline/evidence/hw-min-ps00-t3-4e293a85.jsonl)
  SHA-256 `0e6a28965af754f226503cb7432fe55904150a7ad5e6c986ea6f4f57fa69fbb0`.
- HW-REC, Apple M4 Mac16,10 on macOS 27.3 (26C62), had launch load
  averages 1.50/1.84/1.72. UTC run `20261218T042504Z`. Binary SHA-256
  `2a36fee539971748855c8d5a79c32991a35558bc625978dafcbd2c5ee840f580`.
  [Raw JSONL](../../spikes/adr010-s0-baseline/evidence/hw-rec-ps00-t3-4e293a85.jsonl)
  SHA-256 `91efbdc929865f1ee25c3ca4df251ff0765a5191702d7bf352ea79905326b709`.

On each host the existing in-process Gantt result body was 62,981,108 bytes
for S0-v2 and 65,737,265 bytes for the part-day variant. The audit returned
212,043 and 212,128 findings respectively. The layout oracle checks schedule
rows, and the audit oracle checks selected rules. The finding counts describe
the returned results. The body sizes are a concrete baseline for the
response-bounding work under DB-010. The run did not transfer or render either
result in a WebView.

Peak RSS covers the whole child, including account creation, encrypted database
setup and the oracle. The sample size does not qualify p95, and these hosts do
not establish a designated HW-STRESS profile. Native first-view, concurrent
save headroom, OWN-10 budgets and SQA-024 remain open.

### Provisional ceiling comparison, 2026-12-18

Both designated hosts reran the original T1 executables, built from
`4e293a850301e45863ed582654142ca06da61f01` with Go 1.27.5 and
`GOMAXPROCS=4`. Run `ps00bench -tiers 10000,50000 -sessions 5
-per-session 30 -out <new-scratch-file>.jsonl`. The two Mac repeats used
one tier each with the same session and operation counts.

Each tier row covers four independent workload results (two cohorts by
two operations) and 600 oracle-matching samples. Readback matched
fixture digests to the prior baselines and reconstructed sample counts,
p95, maximum and peak RSS. Exhaustively resampling the five sessions
gave the same ceiling classifications as the harness intervals. The p95
range below summarizes the four individual estimates. Scoring uses each
workload's own session-clustered 95% interval.

| Run | Tasks | p95 range (ms) | Highest interval endpoint (ms) | Ceiling (ms) | Within | Above | Inconclusive |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| HW-MIN comparison | 10,000 | 210.3–258.4 | 260.6 | 300 | 4 | 0 | 0 |
| HW-MIN comparison | 50,000 | 1,259.8–1,488.7 | 1,496.4 | 1,750 | 4 | 0 | 0 |
| HW-REC comparison | 10,000 | 95.9–204.5 | 215.8 | 100 | 0 | 3 | 1 |
| HW-REC comparison | 50,000 | 532.3–1,177.4 | 1,241.3 | 750 | 1 | 1 | 2 |
| HW-REC lower-load T1 repeat | 10,000 | 72.0–90.7 | 91.3 | 100 | 4 | 0 | 0 |
| HW-REC lower-load T2 repeat | 50,000 | 471.0–633.8 | 642.0 | 750 | 4 | 0 | 0 |

HW-MIN's one-minute load average was 0.49 before the comparison and
1.14 afterward. HW-REC started at 5.12 and concurrent background
compilation was observed. The Mac repeats started at 3.17 and 3.27
respectively after the compilation process exited. The unchanged binary
and the different repeat results show sensitivity to run conditions.
Keep the initial rows when interpreting that variability. These are
synthetic backend measurements. Automated enforcement, native timing and
SQA-024 remain separate.

| Raw evidence run (UTC) | SHA-256 |
| --- | --- |
| HW-MIN comparison `20261218T133724Z` | `b2ad4be2d7d9591308f272d152dca435b6577d10f533b9cf8d514b0a8859d24a` |
| HW-REC comparison `20261218T133731Z` | `3f3ae244d64571a9651860595e8d04652c60d94be29fe0067bbe814e146229dd` |
| HW-REC T1 repeat `20261218T135119Z` | `853015bc91973c3cf0540f86a718647bf5205e79ffa7657cf46b24db9dcbecb2` |
| HW-REC T2 repeat `20261218T135251Z` | `3873d5832b66a5769059e1b95e7c0d36ecb0cbc997e7640711439e4bcb4b7357` |

### Approved first-view calibration

Start with one warm Gantt open at T0 on HW-REC. The pilot should establish
whether the harness can produce a reproducible action-to-visible-result
record before adding cold launches, larger schedules or qualification
sampling. The maintainer approved this single calibration (option 3B).
Its acceptance criteria concern capture and scoring. The result is below.

- Use one synthetic 500-task chart with stable IDs, a fixed project start
  and a frozen fixture digest. Include a short dependency chain with a
  hand-calculated visible date range and a milestone. Record the expected
  first viewport, including task names, dates and the milestone position,
  before capture. Separately check the fixture's full task count and data
  identity. A visible viewport alone cannot establish completeness.
- Use the macOS [isolated launch preflight](native-close-macos-2026-10-12.md)
  with a disposable encrypted project. Record the executable digest, owned
  PID, source revision, OS and WebView. Fix the viewport size, zoom and
  initial editor state. Start with the app and project already open and
  the Gantt unopened in that session. Record the exact first chart-selection
  input. Verify the owned process and isolation before sending input.
- Capture the operator action and presented result on the same clock.
  Record the capture frame rate, timestamp resolution and uncertainty. Stop at the
  first presented frame with the expected rows and bars. Check keyboard
  access immediately afterward and classify an incorrect result or failed
  keyboard check as a failed attempt. Record failures, timeouts and
  unreadable captures separately from valid latencies.
- Keep capture files and metadata local. Record the fixture digest and
  method with each result, including whether the trace could be replayed.
  The review criterion is one valid, independently checkable trace and a
  demonstration that a wrong viewport is rejected. Cold startup, Linux,
  T2 editing, peak memory and the §3 sampling plan are separate work.

#### Reference Mac first-view calibration, 2026-12-18

The single warm T0 trace used an isolated synthetic encrypted project
with 500 independently checked task IDs and date ranges. The Apple M4
Mac ran macOS 27.3 (26C62) and WebKit 22626.1.17.11.6. The app executable
was built from `355f2db2489deff97538774d48c1a97df2c46ecb` and had SHA-256
`084836a8ed533af53c605e64d5b214dc0fe5f01f0450314c78b0a9edc773e4c4`.

Independent review attributed the physical mouse-up to the Warm Gantt
card using the target process and callback-time window bounds. The
retained frame at about 85.4 ms showed an empty chart shell and failed
the viewport check. The first retained frame with the expected rows,
dates and July 16 milestone scored **248.9 ms** from mouse-up. A later
frame shows visible focus on **01 Design**. The recorder completed
successfully and the private trace manifest verified. This one trace
validates the capture and scoring method. Population p95, assistive
technology behavior and native qualification remain open.

## 6. Decisions requested

1. Confirm the native platform and WebView matrix for qualification.
2. Approve the sampling rule in §3, or set a different one.
3. Approve fixture sources for the real-project cohort (DEC-07).

Use measurements on the chosen profiles to propose budgets for the
remaining end-to-end workloads.
