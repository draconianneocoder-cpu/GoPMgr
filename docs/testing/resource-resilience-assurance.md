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
