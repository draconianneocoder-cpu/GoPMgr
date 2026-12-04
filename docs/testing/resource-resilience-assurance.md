<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Resource resilience acceptance contract

**Status:** Test specifications, 2026-11-14. Every case below is **NOT RUN**.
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
The evaluated scalar path is scratch-only and KRN-05 stays open.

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
