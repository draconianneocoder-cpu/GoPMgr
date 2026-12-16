<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# ADR-010 S0 baseline harness

Measurement tools for the ADR-010 P02/S0 baseline. They record how the
current GoPMgr code behaves today. They do not change it, and nothing
here ships with the application.

The findings are written up in
[`docs/testing/adr-010-s0-baseline.md`](../../docs/testing/adr-010-s0-baseline.md).

## What is here

| Path | What it does |
| --- | --- |
| `cmd/s0bench` | Builds a seeded synthetic schedule at four sizes (500, 10,000, 50,000 and 100,000 tasks), then times CPM, Gantt layout, chart JSON, MSPDI export and import, encrypted storage, one-field edits and audit-chain checks. |
| `cmd/s0fs` | Probes the temp folder, the home folder and the default project root for file-system behavior that ADR-010 storage depends on: no-replace rename, case sensitivity, exclusive locks, folder fsync and long paths. |
| `cmd/s0sql` | Opens a fresh encrypted project database the way the app does and records the engine version, effective pragmas, compile options and which SQL features work (JSON, FTS5, `RETURNING`, `STRICT`, `DROP COLUMN` and others). |
| `cmd/ps00bench` | The PS-00 automated baseline, Layer A. Drives the real desktop `App` without a window (account, encrypted project, saved chart) and times `LayoutChart` (Gantt) and `AuditSchedule` on S0-v2 fixtures. Every result is checked against an independent oracle before it counts. |
| `ps00/` | S0-v2 fixtures (the [2026-12-16 owner decision](../../docs/review/ps00-s0v2-owner-decision-2026-12-16.md)) and the oracle: a separate forward pass and resource overload sweep, with hand-computed tests. |
| `evidence/` | JSON Lines output from recorded runs. Each record names the commit, OS, CPU and Go version. |

## Run it

CGO and a C compiler are required, because the harness links the
project's SQLCipher driver.

```sh
cd spikes/adr010-s0-baseline
head=$(git rev-parse --short HEAD)
go run ./cmd/s0fs -head "$head" -out evidence/<platform>-fs.jsonl
go run ./cmd/s0sql -head "$head" -out evidence/<platform>-sql.jsonl
go run ./cmd/s0bench -head "$head" -out evidence/<platform>-bench.jsonl
```

Useful `s0bench` flags:

- `-max-tasks 10000` skips the 50,000 and 100,000 tiers for a quick run.
- `-cpuprofile s0.prof` writes a CPU profile; read it with
  `go tool pprof -top s0.prof`.

A full run on a 4-core container took 11 minutes and needed about
1 GB of free disk for the temporary encrypted databases, which are
deleted afterwards. Most of the time is the 100,000-task Gantt layout.

## PS-00 Layer A (`ps00bench`)

On Linux the build also needs the GTK 4 and WebKitGTK 6.0 development
packages, because the harness links the desktop package. No window opens.

```sh
cd spikes/adr010-s0-baseline
GOWORK=off go test ./ps00
GOWORK=off go build -o /tmp/ps00bench ./cmd/ps00bench
GOMAXPROCS=4 /tmp/ps00bench -out evidence/<host>-ps00.jsonl
```

- Build from a clean, committed checkout. Each record names the
  revision Go embedded in the binary (`source_head`, and
  `build_vcs_revision` and `build_vcs_modified` under `host`), not the
  checkout's HEAD at run time. A binary built from a modified worktree
  prints a warning, because its revision alone does not identify the
  code. `-head` overrides the revision only for a binary built without
  VCS information.

- Defaults: tiers 500 and 50,000; cohorts `s0v2` and `s0v2-partday`;
  operations `layout` and `audit`; 5 sessions of 30 operations each.
- Each session is a fresh child process with its own temporary `HOME`,
  `XDG_DATA_HOME` and `TMPDIR`, so no account or project is shared.
- A result that differs from the oracle is a failed sample, kept in the
  denominator. The summary reports nearest-rank p95 with a 95% interval
  from resampling whole sessions, and the largest peak resident memory of
  any session. That peak covers the whole child process, including
  account creation and project setup, which alone reach about 205 MiB.
- `-out` appends, so several runs can share one evidence file. Each run
  has its own `run` ID.
- A full default run took about 13 minutes on a 4-core container and
  writes about 650 KB of JSON Lines, one record per sample.

## Reading the results

- Times are wall-clock milliseconds with p50, p95 and max over the
  samples taken. `n` is the number of samples.
- Gantt layout has a total time budget per tier (120 s). Large tiers
  record fewer samples and say so in `notes`.
- A container is not an approved hardware profile. These numbers are a
  baseline for comparison, not a pass or fail against ADR-010 budgets.
  The hardware profiles and budgets are owner decision OWN-10.
- `sync_hint` in `s0fs` output is a naming-convention hint only. Per
  INT-03 it must never be used to delete, move or reject project data.
