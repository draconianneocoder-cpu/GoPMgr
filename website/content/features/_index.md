+++
title = "Features"
description = "What GoPMgr does today: scheduling, costs and earned value, agile boards, charts, documents, signed PDFs and encrypted local storage."
weight = 10
layout = "wide"
[params]
status = "development"
applies_to = "Application snapshot 6090c342c049; planning review 815fac21e043; manual review 4f4ab0c7572a, f54b26428f70"
last_reviewed = "2026-12-05"
claim_ids = ["page.features"]
[[params.sources]]
label = "docs/ROADMAP.md"
url = "https://github.com/draconianneocoder-cpu/GoPMgr/blob/815fac21e04353af021ca6aa1333180aaeec2bd5/docs/ROADMAP.md"
[[params.sources]]
label = "docs/user-guide.md"
url = "https://github.com/draconianneocoder-cpu/GoPMgr/blob/5665799221f556404ea4eeae7ea0f6a3aa21462e/docs/user-guide.md"
+++

<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

GoPMgr is a desktop application for planning and controlling projects. Everything
runs and is stored on your computer; no account with an online service is needed.

The features below are in the current source code. The published
[evaluation release](../downloads/) is older and lacks many of them, and none is
yet qualified on every platform. See the [project status](../status/) for what
is still open.

## Start a project

The **Launchpad** sets up a project from a few choices: an industry, a
methodology such as Scrum, Kanban, CPM, Waterfall, Six Sigma, Lean, OKRs,
PRINCE2 or PMBOK, the project's details, and suggested starter charts and
documents. You also choose a working calendar (United States, Canada, Western
Europe, Japan or Australia) and a time zone. A blank project is one click away.
[Launchpad guide](https://github.com/draconianneocoder-cpu/GoPMgr/blob/5665799221f556404ea4eeae7ea0f6a3aa21462e/docs/user-guide.md#project-launchpad)

## Plan and schedule

- Critical-path (CPM) and Gantt scheduling with business calendars and
  holidays.
- All eight constraint types, such as "start no earlier than". When a link and
  a constraint disagree, the link wins, and the broken constraint is flagged.
- Resource levelling, which delays work to fix overloads without editing your
  constraints.
- Baselines: set one, and grey bars show how far the plan has drifted from it.
  What-if scenarios can be compared with a baseline and promoted.
- A Monte Carlo risk panel on CPM charts: give tasks optimistic, most likely
  and pessimistic durations and see the 50%, 80% and 90% finish dates.

A schedule can span up to 18,250 working days, at least 50 years on any
calendar. [Scheduling constraints guide](https://github.com/draconianneocoder-cpu/GoPMgr/blob/5665799221f556404ea4eeae7ea0f6a3aa21462e/docs/user-guide.md#scheduling-constraints)

## Track costs and earned value

- A project budget and a separate cost-control ledger for planned, committed
  and actual costs, with contingency and management reserves and approved
  baselines that cannot be changed afterwards.
- Seven currencies: USD, EUR, GBP, CAD, AUD, CHF and JPY. Money is calculated
  in exact decimals, never as rounded floating-point numbers.
- A portfolio rollup of budgets and earned value (planned value, earned value,
  actual cost, SPI and CPI). It shows which projects it covers, and it refuses
  to add up projects in different currencies rather than convert them.

[Budget and cost control guide](https://github.com/draconianneocoder-cpu/GoPMgr/blob/5665799221f556404ea4eeae7ea0f6a3aa21462e/docs/user-guide.md#stakeholders-timeline-budget-and-cost-control)

## Run agile work

Scrum, Kanban and Scrumban projects get a Kanban board with work-in-progress
limits, a prioritised backlog, sprints with goals and capacity, and a DORA
dashboard: deployment frequency, lead time for changes, change failure rate and
time to restore. [Agile guide](https://github.com/draconianneocoder-cpu/GoPMgr/blob/5665799221f556404ea4eeae7ea0f6a3aa21462e/docs/user-guide.md#kanban-sprints-and-dora)

## Charts

Twenty-two chart types, in a searchable catalog:

| Family | Charts |
| --- | --- |
| Networks and schedules | WBS, Network, PERT, CPM, Gantt, Fishbone, Cause-and-Effect |
| Flows | Workflow, Activity |
| Matrices | RACI, SWOT, Stakeholder Analysis, Matrix Diagram, Risk Matrix |
| Statistics | Line, Bar, Pareto, Pie, Burn-Up, Burn-Down, Cumulative Flow, Control |

Charts go into PDF reports as sharp vector drawings, not screenshots.
[Charts guide](https://github.com/draconianneocoder-cpu/GoPMgr/blob/5665799221f556404ea4eeae7ea0f6a3aa21462e/docs/user-guide.md#charts)

## Documents and reports

Twenty-five document types cover the project life cycle, from charters and
plans to risk registers, change requests and closure reports. Every type exports
to PDF, DOCX and ODT, and to XLSX where a spreadsheet helps. Combined reports
bring several documents and charts together. An export never overwrites an
existing file. [Documents guide](https://github.com/draconianneocoder-cpu/GoPMgr/blob/5665799221f556404ea4eeae7ea0f6a3aa21462e/docs/user-guide.md#documents-and-combined-reports)

## Exchange schedules

- Import and export Microsoft Project XML, including constraints and levelling
  delays. Resave `.mpp` files as XML first.
- Export schedules to CSV, HTML, PDF, DOCX and ODT.

[Import and export guide](https://github.com/draconianneocoder-cpu/GoPMgr/blob/5665799221f556404ea4eeae7ea0f6a3aa21462e/docs/user-guide.md#schedule-import-and-export)

## Archive-ready, signed PDFs

PDFs are PDF/A-2u, an archival format. They embed their fonts, and their text
can be searched and read aloud. You can sign a PDF with your own certificate
(PAdES), optionally with a trusted timestamp, or write a separate GnuPG
signature. How far a signature can be trusted depends on your certificate and on
the program that checks it. [PDF signing guide](https://github.com/draconianneocoder-cpu/GoPMgr/blob/5665799221f556404ea4eeae7ea0f6a3aa21462e/docs/user-guide.md#pdf-signing)

## Keep your data safe

- **Local accounts with encrypted projects.** Each user's project databases
  are encrypted with SQLCipher. One-time recovery codes can reset a password
  and unlock encrypted projects.
- **Backups.** Integrity-checked backups. A restore always creates a new
  project and never overwrites one.
- **Tamper-evident history.** In compliance mode, a project will not open if
  its audit chain has been altered.
- **Limited administrator access.** An administrator can open another user's
  projects only read-only, after giving a reason, and every opening is
  recorded.

None of this replaces your operating system's security or independent backups.
Read the [security model](../security/) and the
[recovery guide](https://github.com/draconianneocoder-cpu/GoPMgr/blob/5665799221f556404ea4eeae7ea0f6a3aa21462e/docs/user-guide.md#recovery-codes-and-encryption).

## Not yet

- No platform is fully qualified yet. Windows is an unsupported preview.
- Keyboard and screen-reader support is incomplete.
- No currency conversion, cloud sync or real-time collaboration.

The [roadmap](../roadmap/) shows what comes next.
