<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# PS-02 schedule-quality audit: specification and slice plan

**Status:** Slice 1 was AUTHORIZED for implementation on 2026-11-11
([decision](../review/evaluation-2026-11-10-response-plan.md)). Later slices
remain proposed. Part PS-02a, the rules package `internal/schedaudit`, is
implemented (§9), PS-02b, the App method (§10), and PS-02c, the findings
panel with its report section (§11).
**Plan:** [modernization plan](../design/professional-scheduling-modernization-plan.md) §3, §6.

## 1. Scope of slice 1

- A **read-only** audit of one chart schedule.
- It loads **exactly the chart named by `chartID`**, checks that the chart
  belongs to the open project, and records the chart's revision. It does
  not use `loadCurrentProjectSchedule`. That portfolio helper takes a
  project ID, picks the newest CPM chart (`chs[0]`) and can fall back to the
  legacy tasks table, so it could audit a different schedule from the one
  the findings name.
- On **a copy** of that chart's tasks, it arms date constraints with
  `kernel.ApplyConstraintDates` (the project start date and the country work
  calendar) and then runs `CalculateCPM`, as `scheduleProjectTasks` does for
  reports. Loading alone leaves SNET, FNLT and MFO dates inactive
  (`ConstraintArmed` stays false), which would hide SQ-09 violations and give
  SQ-10 and SQ-11 the wrong float. Without a parseable project start date,
  SQ-08's binding report and SQ-09 to SQ-11 are reported **not evaluated**.
- It returns findings. It never writes, repairs or reorders anything.
- No schema change, no new dependency, no calculation change.

**Out of scope for slice 1:**
- history comparison, which needs S3 persistence;
- suggested repairs, which need preview and approval;
- resource-calendar consistency, which needs normalized assignments;
- UI beyond one read-only findings panel.

## 2. Inputs available on `kernel.Task` today

The audit uses these fields:

- `ID` and `Title`;
- `Duration`;
- `Precedents` and typed `Links` (type and lag in working days);
- `Constraint` and `ConstraintDate`; after CPM, `ConstraintViolated`;
- `Milestone`, `PercentComplete`, `ActualStart` and `ActualFinish`;
- `Assignments` and `Overallocated`;
- the CPM outputs `ES`, `EF`, `LS`, `LF`, `Float` and `IsCritical`.

There are no summary tasks: the schedule is flat. The project start comes
from `Project.StartDate`. The reporting date is passed in, as for EVM.

## 3. Rules

**Profiles.** Every threshold is configurable, and each named profile records
its values.

- **GoPMgr default** is the shipped profile.
- **DCMA-style** uses the thresholds commonly published for the DCMA 14-point
  assessment. It is labelled "DCMA-style", **never** "DCMA certified" or
  "compliant". Its percentage tests report a metric and a pass/fail against
  the threshold.

| ID | Rule | Definition on today's data | Default severity | DCMA-style threshold |
|---|---|---|---|---|
| SQ-01 | Missing predecessor | A non-milestone task, other than the first, with no incoming link | warning | ≤ 5 % of tasks |
| SQ-02 | Missing successor | A non-milestone task, other than the last, with no outgoing link | warning | ≤ 5 % (with SQ-01) |
| SQ-03 | Dangling reference | A link or precedent naming an ID that is not in the schedule | error | 0 |
| SQ-04 | Dependency cycle | The cycle's member tasks, found by Tarjan's SCC. `CalculateCPM` only reports that a cycle exists | error | 0 |
| SQ-05 | Lead (negative lag) | `Lag < 0` | warning | 0 % of links |
| SQ-06 | Long lag | `Lag >` profile limit in working days | info | lags ≤ 5 % of links |
| SQ-07 | Non-FS relationships | The share of links that are not FS, reported | info | FS ≥ 90 % |
| SQ-08 | Hard constraint | `MSO`, `MFO`, `SNLT` or `FNLT` (since 2026-11-18; before, `MFO` or `FNLT` only); which constraints bind is reported from `ConstraintViolated` | warning | ≤ 5 % |
| SQ-09 | Constraint violated | `ConstraintViolated` after CPM | error | 0 |
| SQ-10 | High total float | `Float >` profile limit (working days) | info | > 44 days, ≤ 5 % |
| SQ-11 | Negative float | `Float < 0` | error | 0 |
| SQ-12 | Long duration | `Duration >` profile limit, milestones excluded | info | > 44 days, ≤ 5 % |
| SQ-13 | Milestone without logic | A milestone with no incoming and no outgoing link | warning | — |
| SQ-14 | Invalid actuals | `ActualStart` or `ActualFinish` after the reporting date; finish before start; a finish without a start; `PercentComplete` of 100 without `ActualFinish`, or above 0 without `ActualStart` | error | 0 invalid dates |
| SQ-15 | Missing progress evidence | `ES` is on or before the reporting date, which counts through the end of that day (2026-11-13 [decision](../review/evm-status-date-owner-decision.md)), and `PercentComplete` is 0 with no `ActualStart` | warning | — |
| SQ-16 | Overallocation | `Overallocated` from the existing detector | warning | — |
| SQ-17 | Unresourced task | A non-milestone task with no assignment | info | ≤ 5 % (DCMA "resources") |
| SQ-18 | Reporting context | Missing project start date, missing reporting date, or no baseline available | info | — |

**Notes on the rules:**
- "First" and "last" in SQ-01 and SQ-02 mean **designated** start and finish
  anchors: task IDs that the profile or the chart names explicitly, such as
  the project-start and project-finish milestones. They are never derived
  from computed dates. In an unconstrained schedule, `CalculateCPM` gives
  ES 0 to every task without a predecessor, so an ES-based exemption would
  excuse exactly the tasks SQ-01 must find. With no designated anchor, every
  start and end of every chain is reported.
- SQ-15 depends on today's dates. Its finding states the reporting date it
  used.
- When SQ-04 finds a cycle, CPM-based rules (SQ-09 to SQ-11, SQ-15) do not
  run and are reported as **not evaluated**, never as passing.

## 4. Finding format

Each finding carries:

- the rule ID and profile;
- the severity;
- the affected record: task ID and title, or link (predecessor → successor);
- the observed value and the threshold;
- an explanation;
- a possible correction, stated as advice;
- the source chart ID, chart revision or updated-at stamp, and the audit
  engine version.

Results are ordered deterministically: severity, rule, task ID, then link.
Percentage metrics are reported with numerator and denominator.

## 5. Correctness method

- **Independent oracles.** Each rule has a small hand-computed fixture with
  its expected findings written by hand. The audit's own code is not used to
  produce them. Cycle and float expectations come from hand-drawn graphs.
- **Defective fixtures.** One per rule, for example a 3-task cycle, a link
  to a missing ID, `Lag -2`, an MFO that CPM cannot meet, 100 % complete
  without an actual finish, and an orphan milestone. There is also a clean
  fixture that must produce **zero** findings, to check for false positives.
- **Non-destructive proof.** The input tasks are deep-copied and compared
  before and after (`reflect.DeepEqual`). The chart row, revision and audit
  log are unchanged after an audit call, checked against a real encrypted
  project.
- **Determinism.** Two runs give byte-identical results, including under
  `-race` with concurrent calls.
- **Scale.** At T2 (50,000 tasks, the S0 fixture), every rule except SQ-16
  must be O(tasks + links). SQ-16 reuses the existing detector. Since RES-A-1
  (2026-10-27), that detector finds breach participants through an index
  instead of the S0 F3 rescan: 45.9 ms at T2 in the
  [overallocation contract](resource-overallocation-contract.md) benchmarks.
  Its remaining cost follows the dense demand profiles (RES-B) and is
  reported, not hidden. The audit can be cancelled through `context`.

## 6. Test IDs

| ID | Requirement |
|---|---|
| SQA-001 to SQA-018 | Rule SQ-nn fires on its defective fixture with the expected finding fields |
| SQA-019 | The clean fixture yields zero findings |
| SQA-020 | Input tasks and the stored chart are unchanged (non-destructive) |
| SQA-021 | Output is deterministic, including under `-race` |
| SQA-022 | A cycle marks the CPM-dependent rules "not evaluated" |
| SQA-023 | Profiles: each threshold change moves exactly the expected findings |
| SQA-024 | T2 runtime and memory are recorded against the S0 hardware profile. The budget comes from OWN-10; none is invented here |
| SQA-025 | Cancellation stops the audit within a bounded time |
| SQA-026 | Labels: no output text claims DCMA certification |
| SQA-027 | A schedule with a second, disconnected chain (A→B→C plus D→E), with A and E designated as anchors, reports D under SQ-01 and C under SQ-02, although CPM gives D ES 0. With no anchors designated, it reports A and D, then C and E |
| SQA-028 | A violated date constraint (SNLT, FNLT, MSO or MFO; SNET and FNET only delay) is reported by SQ-09, and float in SQ-10 and SQ-11 reflects the armed constraints; without a project start date those rules read "not evaluated" |
| SQA-029 | Auditing an older chart of a project with several CPM charts audits that chart, and the findings carry its ID and revision |

## 7. PR breakdown (each needs authorization)

1. **PS-02a:** the `internal/schedaudit` package (rules, profiles, finding
   type) with SQA-001 to 023 and 026 to 028. No App or UI change.
2. **PS-02b:** the read-only `App.AuditSchedule(chartID, reportingDate,
   profile)` method (in Go it also takes the call's context first; see §10), with tests on a real encrypted project (SQA-020), chart
   selection (SQA-029) and the T2 measurement (SQA-024, 025).
3. **PS-02c:** a read-only findings panel with keyboard navigation and screen
   reader semantics, and an export of the findings into the existing report
   composer.

## 8. Risks

| Risk | Mitigation |
|---|---|
| False positives erode trust | The clean fixture; the false-positive review in the exit gate; info severity for judgment rules (SQ-06, 10, 12, 17) |
| Thresholds treated as universal | Named profiles; values shown in every finding |
| A certification claim implied | SQA-026; "DCMA-style" wording only |
| SQ-16 inherits the detector's remaining cost | Reported separately. RES-A-1 removed the S0 F3 rescan; the dense-profile cost is RES-B's subject |
| The wrong schedule or inactive constraints are audited | Load the named chart only (SQA-029); arm constraints before CPM (SQA-028) |
| The flat schedule hides summary-level issues | Recorded as a known limit until S1/S3 adds hierarchy |
| Dates depend on calendars | Use the kernel's `DayOffset` and country calendars only. No second calendar implementation (AP-03) |

## 9. PS-02a as implemented (2026-11-13)

`schedaudit.Audit(ctx, Input)` in `internal/schedaudit`. These points settle
what §3 left open:

- **Default profile.** A product choice, not a standard: SQ-06 reports a lag
  over 10 working days, SQ-10 float over 44, SQ-12 a duration over 44. It sets
  no pass/fail limits. DCMA-style uses §3's numbers; its lag limit is 0, so
  every positive lag counts.
- **Two copies.** Data rules (SQ-03, SQ-05, SQ-06, SQ-12, SQ-14) read the tasks
  as stored. The scheduler clamps percent complete, so SQ-14 would otherwise
  miss a value outside 0 to 100, which it reports as an error. CPM rules read a
  second copy with constraints armed.
- **Links.** Logic is the kernel's merge of typed links and legacy precedents
  (`kernel.EffectiveLinks`). A link to a missing task is SQ-03 only and does
  not count as logic for SQ-01, SQ-02 or SQ-13. A link type the kernel does not
  recognise is scheduled as FS; SQ-07 reports it and does not count it as FS.
- **Constraints.** A date constraint whose date the kernel cannot apply is
  ignored by the scheduler; the editor shows why, and SQ-09 reports it as an
  error (see KRN-01 in [STATUS](../STATUS.md)). When the calendar rather than
  the logic breaks a date (a must date on a non-working day or before the
  project start, or a latest date read back to the previous working day),
  SQ-09 says so; when the start resource levelling gave the task is later
  than its links allow (it binds), SQ-09 names levelling instead. SQ-08's binding note points to SQ-09.
- **Not evaluated.** Any scheduler refusal (a cycle or a schedule too long)
  marks SQ-09 to SQ-11, SQ-15 and SQ-16 not evaluated, with the reason. SQ-16
  is stricter than §3 here because it needs early dates. SQ-04 runs its own
  cycle search, so it names the members even when the kernel reports the
  schedule as too long first. Without a reporting date, SQ-14 still runs but
  does not compare actual dates with it.
- **Milestones** are the `Milestone` flag only. A zero-duration task without
  the flag is an ordinary task.
- **Input errors.** An empty or duplicate task ID, or an invalid profile, is
  refused with an error. An anchor ID that is not a task is an SQ-18 finding.
- **Metrics.** Each is a share with its numerator and denominator. SQ-01 and
  SQ-02 are counted together as `logic` over non-milestone tasks; SQ-12 and
  SQ-17 also count non-milestone tasks; link rules count links whose
  predecessor exists (SQ-03 counts every link); the rest count all tasks. A
  metric with a zero denominator passes.
- **Cancellation** is checked on entry, after scheduling and every 4,096
  tasks in each loop. The kernel's scheduler and overallocation detector
  cannot be interrupted, so they bound how quickly a cancelled audit stops.
- **For PS-02b.** `Input.ProjectStart` and `Input.ReportingDate` take
  `YYYY-MM-DD` only; the stored project date may be RFC3339, so the App
  method must convert it or the audit reports a valid date as unreadable. The
  method must also pass the chart's own capacity plan, and should report
  constraint types the chart mapper drops (KRN-01), which never reach the
  audit.
- **Not yet done:** SQA-020's stored-chart half, SQA-024 and SQA-029 belong to
  PS-02b, which reads a real project. §10 covers SQA-020 and SQA-029; SQA-024
  remains open. 50,000 tasks took about 0.1 s on the
  development Mac on 2026-11-13; that is not the SQA-024 measurement, which
  needs the S0 hardware profile.

## 10. PS-02b as implemented (2026-11-13)

`App.AuditSchedule(ctx, chartID, reportingDate, profile)` in
`internal/desktop/app_schedule_audit.go`. It returns `schedaudit.Result`.

- **Context.** In Go, the first parameter is the frontend call's own context.
  Wails v3.1.0 omits it from the TypeScript signature and cancels it when the
  frontend cancels the call (`messageprocessor_call.go`), so a single audit
  can be stopped without closing the application.
- **Chart.** Exactly the named chart, through `chartForProject`; a chart of
  another kind or with no tasks is refused. The result and every finding
  carry its ID and its updated-at stamp as the revision. Nothing is written:
  no chart save, no audit-log event.
- **Inputs.** Tasks come from `cpmChartDataToKernelTasks`, which passes the
  stored constraint type through, sorted by ID. The project start is
  converted with `parseProjectDate` to the calendar date the app displays,
  so an RFC3339 value is accepted. Since the KRN-02 fix (STATUS), the app's
  scheduler reads the start the same way, so the two agree for any stored
  start. The work calendar is the project country's. SQ-16 uses
  `resourceCapacityPlan`, the plan resource levelling uses. SQ-18's baseline check reads the audited
  chart's own baselines.
- **Arguments.** Profile keys are `default` (or empty) and `dcma-style`; a
  display name is refused. The reporting date must be `YYYY-MM-DD` or empty.
- **Unsupported constraint types (KRN-01).** Since 2026-11-18 the kernel
  arms all six date constraints (SNET, SNLT, MSO, FNET, FNLT, MFO) and honours
  ALAP; only an unknown type is scheduled as ASAP, and SQ-09 reports it as an
  error. SQ-08 counts MSO and SNLT as hard as well, so the DCMA-style share of
  hard constraints can rise for charts that use them.
- **Known limit: anchors.** Charts have no way to designate start and finish
  tasks, so every audit runs without anchors and SQ-01 and SQ-02 report a
  schedule's open start and end. Designating them needs a chart-model change.
- **Cancellation.** Parsing the chart and reading its baselines and capacity
  plan happen before the audit and do not check the context; the audit
  itself checks it as in §9. Only an already-cancelled call is tested at the
  App level.
- **Not done.** SQA-024, the 50,000-task measurement on the S0 hardware
  profile, needs DEC-HARDWARE. PS-02c is in §11.

## 11. PS-02c as implemented (2026-11-18)

On 2026-11-18 the owner chose how §7's "export of the findings into the
existing report composer" works: a combined report includes a schedule audit
as an **inline section** that the report runs when it is exported, rather
than a saved document of a new kind.

**The panel.** "Schedule quality", in the CPM editor's side panel
(`frontend/src/lib/components/charts/ScheduleAuditPanel.svelte`):

- Controls: the thresholds (GoPMgr default or DCMA-style), the status date
  (today's local date by default; empty means none) and **Run audit**.
- Before auditing, the panel saves only the edits auto-save has not recorded
  (`saveIfDirty` in the editor shell). It waits for a save already in
  progress; if the save fails, it does not audit, because the findings would
  describe an older revision. An unchanged chart is not rewritten, so its
  revision stays. Manual saves (Ctrl/Cmd+S, Save) go through auto-save too,
  which records them. Layout results are not stored. That includes early and
  late dates, float, the critical flag, constraint status, overallocation,
  and PERT expected values. Opening a chart does not save it. A later audit
  does not save those results again. `SaveChart` leaves `updated_at` and the
  audit chain unchanged when the stored fields are the same. On 2026-11-19
  the other chart editors follow the same open rule. A layout refresh writes
  only after the editor's document string changes. Save still writes.
  *Changed 2026-12-24:* a WBS chart whose stored data cannot be read is no
  longer replaced by a blank one. The editor shows an error and writes nothing.
- It audits the chart the editor holds and saves (the router can reuse the
  editor after the session's chart changes), and a chart switch starts a fresh
  panel, so one chart's findings never stay beside another. A new run clears
  the previous result first, so a failed run shows no stale findings.
- Results:
  - **Summary:** a polite status message ("Audit finished: 2 errors, 1
    warning, 1 note.").
  - **Not checked:** every rule that did not run, with its reason, shown
    before the findings. No findings with a skipped rule never reads as a
    clean schedule.
  - **Findings:** each with its severity written as text, the rule ID and
    name, the task or link, observed value and threshold, explanation and
    advice. **Show task** selects the task on the chart and announces it; a
    finding whose task is gone says so instead.
  - **Metrics:** in a collapsed section.
  - **Revision:** the audited revision, with a reminder to run again after
    editing.
- Every string is in the message catalog (`audit.*`).

**The report section.** `documents.ReportSection` gains an optional
`schedule_audit` {`chart_id`, `reporting_date`, `profile`}. A section names
exactly one source, a document or an audit; anything else is the error issue
`section_source_invalid`. The field is omitted when empty, so a document
section encodes exactly as before, and checkpoint IDs and audit-log entries
of earlier reports are unchanged.

- **Composer:** lists one schedule audit per CPM chart. An included audit
  has its own thresholds and status date.
- **Audit runs once per export:** `reporting.Service` runs each audit section
  once per export, through `ResolveAudit`, with the same inputs as
  `App.AuditSchedule`. That one result supplies the preflight issues, the
  printed section and the manifest. The frontend never supplies findings.
- **Failure:** an audit that cannot run is the error issue
  `schedule_audit_unavailable`, and the export writes no file.
- **Not evaluated:** a rule that was not evaluated is the warning
  `schedule_audit_rules_not_evaluated`.
- **Certified mode:** an audit section is the error
  `schedule_audit_not_certifiable`, because it is live, unapproved content
  (ADR-014 binds approval to a frozen snapshot).
- **Findings and readiness:** findings are content and never change
  readiness.
- **The PDF section (`documents.AuditSummaryLines`, `renderAuditSection`):**
  - thresholds, source chart and revision, status date, engine version, and
    the scope note ("DCMA-style … certifies nothing"), in the panel's words;
  - the rules not evaluated and the counts;
  - the metrics, then every finding. None is dropped.
- **Provenance:** the manifest's additive `audits` key (format
  `gopmgr-report-provenance/v1` unchanged; existing keys keep their meaning)
  records, per audit section:
  - section index, chart ID, title and revision;
  - `chart_sha256` (data + "\n" + config), project start, country,
    `capacity_sha256` and baseline IDs;
  - profile, status date, engine version and `app_version`, since the engine
    version does not cover kernel or calendar changes;
  - counts, rules not evaluated, and `result_sha256` (sha256 of
    encoding/json's encoding of the result).

**Signed reports.** Since 2026-11-18 (`7344f757`) the PAdES and GnuPG
exports accept a schedule audit. The PAdES export goes through
`reporting.Service` like the unsigned and GnuPG exports, so it gets the same
preflight, audit sections and provenance manifest, and the signature is applied
as the service's Finalize step, the final PDF mutation. Until then, both
signed exports refused an audit section and the composer disabled signing.

**Limits.**

- **Read consistency:** the project, chart, baselines and capacity plan are
  separate reads, not one transaction (an ADR-014 RILD-ARCH03 gap). The
  manifest records what each read returned.
- **Cancellation:** `App.AuditSchedule` honours a cancelled call (§10), but
  the panel offers no Cancel control. An audit inside a report export runs
  with no cancellable context (MEM-07 gap): the export APIs take none.
- **Anchors:** none yet (§10).
- **Large audits:** the panel lists every finding, so a large audit makes a
  long panel. Grouping or filtering by severity is a usability follow-up;
  findings are never cut.

**Resource evidence (indicative only).**

- **Run:** on 2026-11-18, a 50,000-task chain with no resources, giving
  50,003 findings: audit 0.32 s, PDF section 1.16 s, a 3.6 MB PDF, peak
  resident memory about 167 MB, almost all of it the audit.
- **Host:** a Linux container with 4 vCPUs and 16 GB, running a temporary
  test that was not kept.
- **Not established:** this is not SQA-024 (the S0 hardware profile,
  DEC-HARDWARE) and sets no budget. MEM-T01–12 for this slice are not run;
  no memory admission or cap is added, and findings are never truncated
  (MEM-12).

**Tests.**

| Test | Contract |
| --- | --- |
| `TestCombinedReportRecordsTheScheduleAuditItRan` | Encrypted project, real audit; the manifest names the chart, its stored revision, digest, start date and app version. Hand-computed: 3 errors |
| `TestSignedReportsIncludeAScheduleAudit` | PAdES and GnuPG exports include an audit section and record it in the manifest; the PAdES signature's ByteRange reaches the last byte |
| `TestExportRunsEachAuditOnceAndRecordsThatRun` | A fake returns a different audit on each call; the issues and the manifest come from the single first run |
| `TestExportWritesNothingWhenAnAuditCannotRun`, `TestReportSectionNeedsExactlyOneSource`, `TestCertifiedReportRefusesAScheduleAudit` | Preflight issues and refusals |
| `TestDocumentSectionEncodingIsUnchanged` | A document section's JSON, as an exact literal |
| `TestAuditSummaryNeverReadsAsCleanWhenRulesWereSkipped`, `TestAuditFindingAndMetricLinesAsPrinted` | The PDF summary, finding and metric lines, as exact text |
| `autosave.test.ts`, `saveRegisteredIfDirty` cases | No write when unchanged; waits for a save in progress; reports failure |
| `CPMEditor.audit.test.ts` | The editor's real shell and auto-save: no write when unchanged or just saved by hand, an unrecorded rename saved before the audit, findings dropped on a chart switch |
| `ScheduleAuditPanel.test.ts` | No audit after a failed save; text severities; announcements; not-checked rules; no stale result after a failed re-run; every rule named |
| `ReportComposer.test.ts` | The audit section's payload; signing allowed |

Each test was seen to fail with its defect seeded.
