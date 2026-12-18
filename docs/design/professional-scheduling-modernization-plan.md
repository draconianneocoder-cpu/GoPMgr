<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Professional scheduling and project controls modernization plan

> **Required resource planning, 2026-11-14:**
> [MEM-01–12 / MR-0–5](resource-resilience.md) apply to PS-00 profiles and every
> affected PS/ARC delivery. Existing heavy paths enter the inventory; proposed
> Monte Carlo admission/cancellation comes before capacity expansion and does not
> wait for G1. See [acceptance](../testing/resource-resilience-assurance.md).
> Format/audit decisions, exact results and 50k/100k objectives remain intact.

**Status:** APPROVED strategic direction and priority order
([maintainer decision, 2026-10-26](../review/PS-professional-scheduling-ACCEPTED-OWNER-DECISION.md)).
It changes no accepted ADR. Where it differs from ADR-010, ADR-011's reserved
decisions or ADR-012, an Architecture Change Request (ACR) decides.

**Companions:**
- [capability matrix](../review/PS-capability-matrix.md);
- [domain model and open ADR-011 decisions](professional-scheduling-domain-model.md);
- [PS-02 schedule-quality audit specification](../testing/PS-02-schedule-quality-audit-spec.md).


> **Status amendment, 2026-11-11.** This plan is unchanged as the record of
> the 2026-10-26 direction. Two things in it are no longer current: DuckDB
> was retired on 2026-11-02 and the DataFusion spike closed without adoption
> on 2026-11-09, so the PS-09 row's "ADR-012 (DF0 → cutover)" and the
> Analytics branch of the delivery diagram (DF0 → approved implementation →
> cutover) describe a path that will not be taken; PS-09 continues on the
> Go-native analytics already on `main`. PS-02 slice 1 was authorized on
> 2026-11-11. Current status is in [STATUS.md](../STATUS.md).

> **Planning integration, 2026-11-13.** PS-09 now has the proposed
> [RILD-01 reporting and lifecycle design](ADR-014-reporting-integrity-and-lifecycle.md)
> and [dependency sequence](reporting-extension/implementation-plan.md). Its complete
> reporting catalog is retained; read-only host reports need not await executable
> extensions. [ADR-015](ADR-015-secure-extension-platform.md) supplements ADR-010's
> extension direction without adopting a runtime or authorizing a slice. Current
> Format/audit/financial decisions limit dependent report claims; KRN-01 was fixed on 2026-11-18 (see STATUS). KRN-02
> was fixed in PR #213 (`22b7df1`); preserve its regressions.
> This addition does not rewrite the historical PS table or qualify new features.

## 1. Goal

GoPMgr is to become a professional, local-first project-management
application that exceeds ProjectLibre Desktop in:

- scheduling correctness;
- project controls and interoperability;
- usability, security, documentation and analysis.

It is to be **one connected experience** over independently governed
scheduling, scope, resource, financial and audit records. Correctness and
fidelity come before feature count (AP-04), and nothing proposed is described
as implemented.

## 2. Architectural principles

| ID | Principle | How it is held |
|---|---|---|
| AP-01 | Connected information, separate authorities. Stable typed IDs connect domains; names, row numbers, outline codes and positions are never identities | Domain ownership table in the [domain model](professional-scheduling-domain-model.md). **Open:** the received decision text lists no domain owners (see the decision record's "Gaps"); the table there is a proposal for confirmation |
| AP-02 | Keep the architecture: Go host and scheduling kernel, SQLCipher, Wails/Svelte, native gRPC local IPC for workers, MPXJ for external formats, DataFusion/Arrow as the analytics direction (ADR-012 gates) | ADR-010, ADR-011 (reserved), ADR-012. Workers never hold project keys, databases, approvals or audit authority |
| AP-03 | One calculation authority per result. Derived views name their source revision and calculation version; imported and calculated values stay distinguishable | The Go kernel stays the only schedule calculator. DataFusion is not a scheduling authority (PS-09) |
| AP-04 | Reliability and fidelity before feature count | Every work-package exit gate below includes tests, recovery and documentation |
| AP-05 | Local-first | No mandatory service. Optional features stay optional |

## 3. Work packages

Status uses the capability matrix's words.

| WP | Priority | Maps to | Depends on | Status today | First slice |
|---|---|---|---|---|---|
| **PS-00** Verified baseline | Immediate | ADR-010 P02/S0 (PR #142); capability matrix; ADR-012 DF0-A (PR #151) | — | **Partial.** S0 measurements, fixtures and hardware-profile proposals exist. The capability matrix exists. Owner-approved hardware and numeric budgets (OWN-10) are still open | Owner selects hardware profiles and budgets from S0 §7 |
| **PS-01** Normalized connected model | Critical, foundational | ADR-011 (reserved) = ADR-010 S1 (P03) → S2 gate and storage (P06, P07) → S3 APIs (P08) → S4 mapping (P09) | PS-00 | **Proposed.** The [domain model](professional-scheduling-domain-model.md) lists the open ADR-011 decisions | ADR-011 draft (P03) |
| **PS-02** Schedule-quality audit | High, early parallel | Read-only use of `internal/kernel`. Later history needs S3 | None for the snapshot version | **Proposed**: [specification](../testing/PS-02-schedule-quality-audit-spec.md) | `internal/schedaudit`, read-only, over a bounded chart snapshot (§6) |
| **PS-03** File inspection and interoperability | Critical | ADR-010 G1 (P04) → G2 inspect (P05) → G3 import (P10, P11) → G4 export (P13) | G0 evidence; G1; S4 for full import | **Partial.** MSPDI Quick Chart Import and export are on `main` but drop major fields (matrix §5). G0 and G1 are on branches | Continue G1 slices (G1-2 contract is paused) |
| **PS-04** Large-schedule storage, audit, Gantt | Critical | ADR-010 S3 (P08), S5 (P12), S7B (P17). S0 F1–F3 are the baseline | PS-01 (S2/S3) | **Blocked by architecture** (S0 F1, F2). F3 was fixed by RES-A-1 on 2026-10-27 (see §6) | After S3: scoped `ApplyTaskPatch` |
| **PS-05** Connected scheduling workspace | High | ADR-010 S5 (P12) and appendix A components | PS-01 S3 query APIs | **Proposed** | Read-only linked outline and Gantt over S3 queries |
| **PS-06** Task and Resource Usage | High | Extends `kernel.ResourceUsage` and capacity plans. Needs S1/S3 assignments and timephased segments | PS-01, PS-05 | **Proposed**; the kernel computes usage | Read-only usage views |
| **PS-07** Resource and financial planning | High, after PS-01/PS-06 | Cost-control domain (`internal/budget`); ADR-009 currency rules | PS-01, PS-06 | **Partial** (hourly rate to committed cost) | Rate-table contract and checked-money tests |
| **PS-08** Advanced scheduling | Medium | Kernel extensions; independent scheduling reference corpus | PS-01; reference corpus | **Partial** (5 of 8 constraint types, splitting in leveling) | Independent scheduling reference corpus (QG-01) |
| **PS-09** Analysis, comparison, reporting | High, parallel | ADR-012 (DF0 → cutover), ADR-010 S6 (P14, P15), S7A (P16), S7B (P17) | ADR-012 gates; S3 | **Partial.** Rich exports exist; analytics engine replacement is in DF0 | Continue ADR-012 DF0 |
| **PS-10** Advanced local-first capabilities | Later, separate approval | Its own ADRs | Identity and locking across encrypted files | **Proposed** | None until approved |

## 4. Delivery streams

```mermaid
flowchart LR
  subgraph Foundation
    S0["S0 baseline<br/>(PR #142)"] --> S1["S1 / ADR-011<br/>(P03)"] --> S2["S2 gate + storage<br/>(P06–P07)"] --> S3["S3 transactional APIs<br/>(P08)"] --> S4["S4 mapping + readback<br/>(P09)"]
  end
  subgraph Interop
    G0["G0 transport<br/>(PR #141)"] --> G1["G1 registry / supervisor<br/>(P04)"] --> G2["G2 inspect<br/>(P05)"] --> G3["G3 new-project import<br/>(P10–P11)"] --> G4["G4 export / packaging<br/>(P13)"]
  end
  subgraph Workspace
    A2["PS-02 read-only audit"] --> W5["PS-05 connected views"] --> S5["S5 virtualization<br/>(P12)"] --> U6["PS-06 usage"] --> X8["PS-07 / PS-08"]
  end
  subgraph Analytics
    DF0["ADR-012 DF0<br/>(PR #151 …)"] --> DF1["approved implementation"] --> CUT["DuckDB parity / cutover"] --> S7A["S7A analytics<br/>(P16)"]
  end
  S3 --> W5
  S4 --> G3
  S3 --> S5
  S3 --> S6["S6 compare / merge<br/>(P14–P15)"]
  S3 --> S7B["S7B compact audit<br/>(P17)"]
```

No stream may add a second schema, plugin framework, scheduling engine or
audit authority to go faster (decision §4).

## 5. Quality gates

| Gate | Existing mechanism | What the plan adds |
|---|---|---|
| QG-01 Scheduling correctness | `internal/kernel` tests | An independent scheduling reference corpus: hand-computed CPM, float, constraints, lags, calendars and leveling |
| QG-02 Identity consistency | WBS v2 revision checks | Stale-handle, reparent and import-remap tests per view |
| QG-03 Import fidelity | ADR-010 D-09 field ledger | A per-format, per-version fixture matrix |
| QG-04 Scalability T0–T3 | S0 harness | Owner-approved budgets (OWN-10). No invented thresholds |
| QG-05 Security and audit | Existing audit chain and SQLCipher tests | Abnormal-termination and legacy-file cases per work package |
| QG-06 UX and accessibility | Component tests, `make frontend-smoke` | A hands-on comparison against a documented ProjectLibre Desktop version |
| QG-07 Legal and distribution | Notices gates (PRs #144–#149), TPC exclusion gate (#146) | SBOM (open item from #146) |
| QG-08 Adversarial completion review | Repository practice | A required section in every work-package report |

## 6. The next implementation slice

**Recommendation: PS-02 slice 1**, a read-only schedule-quality audit over
today's chart schedules.

- It needs no schema change, no new dependency and no change to any calculation.
- It works on today's `kernel.Task` values.
- It gives users visible value: logic gaps, cycles, open ends, constraint
  effects and overallocations, each naming the affected task and rule.
- The [specification](../testing/PS-02-schedule-quality-audit-spec.md)
  holds the rules, independent oracles, defective fixtures, test IDs, risks
  and PR breakdown.
- It needs its own implementation authorization (decision §8: "proposing ...
  as a separately reviewable, read-only implementation slice").

**The S0 F3 fix is done.** `DetectOverallocations` used to rescan every task
for each overallocated resource-day. RES-A-1 replaced the rescan with a
participant index, approved and implemented on 2026-10-27 (DEC-09; see the
[overallocation contract](../testing/resource-overallocation-contract.md)).
Its output is unchanged, and T1 detection went from 2.05 s to 6.16 ms. The
S0 figure stays the historical baseline. What remains, the dense demand
profiles, is RES-B and needs its own decision. DEC-09 put RES-A-1 before
PS-02, so PS-02 slice 1 is next.

## 7. Open items

1. The domain-owner list for AP-01 and the §6 risk table are missing from the
   received decision text.
2. Hardware profiles and numeric budgets (OWN-10, PS-00).
3. ADR-011 drafting (P03), and the open decisions in the domain model.
4. The ProjectLibre hands-on comparison needs a documented ProjectLibre
   version and representative workflows (QG-06).
5. Authorization for PS-02 slice 1.

## 8. Execution checkpoint, 2026-12-17

Use [current work-package status](../STATUS.md#professional-scheduling-work-packages)
and the dated owner decisions when applying this plan's original sequencing.

| Package | Work that can proceed independently | Gate for the next product change |
|---|---|---|
| PS-00 | The [T1 Layer A baseline](../testing/ps04-own10-qualification-plan.md#t1-on-the-designated-hosts-2026-12-17) is recorded on both hosts. A [bounded T3 stress run](../testing/ps04-own10-qualification-plan.md#t3-diagnostic-stress-on-the-designated-hosts-2026-12-17) records correctness, response size and memory on both hosts. | OWN-10 numbers and MEM acceptance, new fixture approvals where required, and separately authorized native timing. Real projects need DEC-07 provenance. |
| PS-01 | Prepare a walkthrough of Amendment 2 with concrete migration, rollback, audit-byte and revision examples. | DEC-FORMAT ratification with the maintainer, followed by approval of an implementation slice. |
| PS-02 | Preserve and rerun the approved slice 1 audit regressions. Reconcile the SQA evidence with the existing Layer A runs. | SQA-024 needs the OWN-10 budget. Mid-operation cancellation still lacks full evidence. Later audit slices and new anchor semantics require their own authority. |
| PS-03 | Preserve current MSPDI fidelity fixtures. Prepare the next ordered G1 slice against its existing conditions and validate prerequisites that are available locally. | G1 retains conditional authority. DEC-INTEROP and separate scope approval govern G2/G3 and subsequent product capability. |
| PS-04 | Use Layer A to characterize existing backend layout and audit. Retain the RES-A-1 evidence. | Ratified Amendment 2, ARC-01 through ARC-05 and the relevant resource budgets. Native layout evidence is separate. |
| PS-05 | Trace existing selection, editing and focus contracts for the future workspace. | Ratified format and S3 query contracts, then a workspace slice. |
| PS-06 | Inventory usage and calendar oracles against the accepted domain principles. | PS-01 and PS-05 dependencies, with authoritative assignments, sparse timephasing and query contracts. |
| PS-07 | Preserve exact-money and source-lineage fixtures for current cost reporting. | PS-01 and PS-06, then a rate-table and financial-authority decision. |
| PS-08 | Strengthen QG-01 against gaps in approved existing behavior. The initial fixture map and status-day cases are below. | New scheduling semantics require their own approval and independent reference tests. |
| PS-09 | Trace implemented report and schedule-audit evidence against the requirements register. | New RILD runtime slices and S6/S7 comparison, merge and replay depend on their approvals and relevant architecture gates. The Go-native analytics decision remains controlling. |
| PS-10 | Retain candidate prerequisites and evidence requirements. | Separate approval, with identity, locking and reconciliation evidence for cross-project work. |

### QG-01 reference coverage

The following tests are independently specified checks for existing behavior.
The frozen CPM and levelling comparisons also detect drift but do not establish
the correctness of the reference implementation.

| Area | Existing evidence | Open boundary |
|---|---|---|
| Dependencies, float and milestones | `TestCPM_FSWithLag`, the three other link-type fixtures in `links_test.go`, the negative-lead fixture and `TestCalculateCPMZeroDurationMilestones` | New finish-anchored and progress-driven scheduling semantics |
| Date constraints and calendar anchors | `TestApplyConstraintDatesArmsEveryDateConstraint`, `TestFNLTViolationAndNegativeFloat`, `TestApplyConstraintDatesReadsAWeekendDateBothWays` and the hand-dated `TestAnchorScheduleSkipsWeekends` | Project calendar exceptions and overtime beyond the present contract |
| Capacity, levelling and splits | `TestLevelResourcesWithAssignmentCalendarID`, `TestLevelResourcesSplittingSpreadsWork` and the independent eighth-day usage and overlap oracles in `overallocation_differential_test.go` | Full-scale, combined split and resource-calendar fixture for PS-00 |
| Baselines and partial completion | `TestCompareSchedulesCarriesBaselineDates`, `TestComputeEVM_Totals` and `TestComputeEVM_SplitTaskPVPausesDuringGaps` | Cross-schedule and revision-consistent comparison |
| Inclusive status dates | `TestStatusDayCountsThroughTheEndOfTheDay` and `TestStatusDayCountsCivilDatesAcrossClockChanges` use literal expected counts. The two clock-change cases add divergence in opposite directions when 24 elapsed hours replace a calendar-day step. | The new cases exercise the entered-date kernel calculation. Project time-zone selection and native UI behavior are outside their evidence. |

On the unchanged source, the spring case counts one day and the fall case
counts two. A local Go overlay replacing the calendar-day step with
`statusDate.Add(24*time.Hour)` produced two and one respectively and failed
both subtests. The tracked scheduler source was untouched.

The focused kernel, calendar and schedule-audit suites and `make verify`
passed on macOS. On the designated Ubuntu server, the focused `TestStatusDay`
suite passed using an overlay of the new test on the same clean baseline.
The plan and finished diff received independent review.

## 9. DEC-FORMAT walkthrough preparation, 2026-12-17

The [November 30 decisions](../review/owner-decisions-2026-11-30.md)
require a walkthrough with the maintainer before ratifying or returning
[ADR-011 Amendment 2](ADR-011-normalized-schedule-store.md#amendment-2-2026-11-18-design-for-ratification).
The examples below give that walkthrough a concrete path through the design.
They describe expected behavior for later acceptance tests. They have not been
run against a normalized store.

| Walkthrough scenario | Expected result under Amendment 2 | Evidence required in the implementation slice |
| --- | --- | --- |
| A legacy project becomes a candidate | Reopen the encrypted backup before starting. Keep the legacy file authoritative while the isolated encrypted candidate builds and verifies. Reconcile source facts, identities, references and stored units against the frozen legacy digest. | Disposable encrypted project, field dispositions, audited row-level readback, wrong-key refusal, interruption between batches, and changed-source refusal. MT-008–020 and DB-003. |
| The candidate activation loses its response | Reopen through the gate and read the active pointer, format stamp and receipt. An unsuccessful activation leaves the legacy authority intact. A committed activation ties the stamp, pointer, audit event and receipt to one transaction. | Faults before commit, after durable commit, and before acknowledgement. Verify that reconnect reports the committed state without repeating the operation. MT-008–020 recovery cases. |
| An older application tries to write the project | It cannot discover or write the active candidate under the final directory and extension. A gate-enabled reader refuses a newer format before schema work. The read-only probe leaves the main file bytes, journal mode and permissions intact. SQLite may create WAL sidecars on a WAL-mode file. | Older-writer runs with final names, file-system and explicit-path checks, and GUI, CLI, restore, admin and repair gate coverage. MT-001–007, DB-001 and DB-002. The illustrative names in the ADR are still provisional. |
| Two editors submit writes against the same revision | One successful command advances the generation. The stale command changes neither data nor audit. A same-fingerprint retry returns the original receipt, and a reused ID with another fingerprint is refused. | Independent connections on a disposable encrypted database. Inject an audit append failure to prove rollback of rows, revision and receipt. Verify the persisted audit-tip binding after reopening. ST-001–014 and relevant receipt cases in AT-001–016. |
| A compact event follows a legacy event | Preserve the old byte sequence, sequence number and hash. The new event links to the old tip and uses decimal strings for exact values. A meaningful fixture uses a revision above the exact integer range of a JavaScript number. | Mixed-chain verification, byte-for-byte legacy event comparison, altered-old-row refusal and exact string round-trip. AT-001–016, DB-016 and DB-017. |
| An operator needs the legacy recovery copy | A supported build reads the retained legacy copy. The active normalized file is not rewritten as a legacy file and edits are not merged back. | Interrupted and completed activation recovery trials that verify the chosen authority, file contents, audit history, and explicit completion status. |

For the units discussion, carry a 1.25-day duration, a negative half-day
lead, a source work value without a declared unit, and an absent cost
through the same example. Check the literals `1250000`, `-500000`, the
opaque work disposition, and SQL NULL respectively. The general rule says
absent references are SQL NULL. The root activity and external-predecessor
descriptions use the word “empty.” Confirm the stored value and how read
views represent absence before drafting DDL.

Current source anchors include `OpenEncryptedReadOnly`,
`appendAuditEventTx`, `VerifyAuditChain` and `commitWBS`. These are
existing patterns for read-only opens, chain verification and ambiguous
transaction handling. The account reader level in `internal/users/schema_gate.go`
belongs to `system.db`. For the older-writer test, inspect the explicit-path
maintenance route as well as discovery. Today's `inferHeadlessRootDir`
checks the `projects` directory component for encrypted maintenance.
Only the necessary historical access paths and final names can establish
older-writer refusal.

Record any requested changes against the amendment during the walkthrough.
Ratification and approval to implement the first format slice are separate.
DEC-AUDIT governs the compact bridge in that first slice. OWN-10 budgets,
native qualification, and the remaining workspace and interoperability
approvals remain open.

### Ratified resolution for absent references

Use SQL `NULL` for the root activity's `parent_id` and for an unresolved
link's `predecessor_id`. Use explicit JSON `null` for those fields on
normalized read views. Keep the original external predecessor token in
`external_predecessor`, retain the link and skip it in CPM while unresolved.
A view can display a root without a parent and an unresolved link with its
source token. It must preserve the distinction between the two cases on
readback.

Test a root, a child with a valid parent, a dangling predecessor with its
source token, and a resolved link. Assert the raw stored values, the read
view, and the scheduler's treatment of the dangling link. A non-null
`schedule_activities.parent_id` that names a missing activity must fail at
commit. Other constraints follow the ratified schema. The maintainer
accepted this resolution and ratified Amendment 2 on 2026-12-18 (option 1A).

## 10. PS-03 G2 inspection proposal

The [levelling-delay decision](../review/levelling-delay-owner-decisions-2026-12-08.md)
accepts the published reference evidence. The maintainer endorsed this
inspection scope for review after G1 on 2026-12-18 (option 4A). Implementation
requires the applicable G1 foundation and separate G2 approval. The
[G2 specification](adr-010-implementation-plan.md#4-g2-mpxj-inspect-only-bridge-and-fidelity-instrument)
defines the candidate readers, mapping evidence and packaging work.

The first review checkpoint should be a signed, inspect-only reader that
opens a user-selected local schedule through the host and displays the
detected format and confidence, verified counts, estimates and any
inspection warnings. Keep the source chooser and results usable by
keyboard. Announce progress, completion and failures, and return focus to
the initiating control on cancellation. Mark unverified format versions
and unreadable fields explicitly. Keep the existing MSPDI quick-import
route available on its own path.

| Acceptance evidence | Expected observable result |
| --- | --- |
| Versioned real and synthetic reader fixtures with independently checked counts and fields | The view distinguishes verified formats, partial results and unsupported inputs. The support matrix lists only tested versions and directions. |
| Host-mediated source reads and before/after source and project inventory | Inspection leaves the source and project files unchanged and creates no project. A seek-required format waits for an approved scratch policy and limits. |
| Bounded parse, cancellation and worker-exit trials | A cap or failed reader produces a typed outcome and releases its owned resources. Partial results are clearly marked. Diagnostics omit file paths and schedule contents. |
| Installed keyboard and screen-reader walkthroughs and signed bundle checks | The user can select, inspect, cancel and recover on the approved target matrix. Evidence identifies the tested OS, bundle, MPXJ and Java runtime. |

G2 stops after inspection and evidence review. Import mapping for
publication, project creation, merge and export are separate gates.

## 11. First format implementation slice

Start with the DEC-AUDIT bridge proof on a disposable encrypted project.
Reuse the existing audit append and verification path. Keep the proof
outside normal project writers and stop for review after the mixed-chain
evidence. Review entry-point gating and activation separately.

| Scope | Acceptance evidence |
| --- | --- |
| First slice, mixed history and exact values (AT-001–016, DB-016–017 where applicable) | Freeze a synthetic encrypted legacy chain produced by the pre-slice writer. Append one compact event to a copy, reopen it, and compare every legacy event's stored bytes, sequence and hash against the frozen fixture. Verify linkage and a decimal string independently using `9007199254740993`. Change one stored legacy field in a disposable copy and require verifier rejection. Prove an append failure leaves the legacy tip intact. |
| Later format gate, version refusal and older-writer exclusion (MT-001–007, DB-001–002) | Exercise desktop, CLI, restore and repair open paths on disposable encrypted files. Refuse an unsupported format before schema work. Compare main-file bytes, permissions and journal mode. Prove exclusion for the final directory and extension with the selected pre-gate builds, including explicit-path operations, before enabling activation. |
| Later activation and commands, authority and recovery (MT-008–020, DB-003, ST-001–014) | Fault before commit and after durable commit before acknowledgement. Reopen independently and reconcile pointer, stamp, audit tip and receipt. Require legacy authority after rollback and a single receipt after retry. Retain the encrypted recovery copy and frozen source digest. |

The maintainer authorized the disposable-project proof on 2026-12-18.
Candidate DDL, migration, normal writer integration and user-facing
activation require separate approval.

An isolated SQLCipher baseline probe on 2026-12-18 exercised the current
append, close, read-only reopen and chain verification paths. A bare
JSON number `9007199254740993` persisted as `9007199254740992`, while the
decimal string `"9007199254740993"` survived exactly. Both events linked
and verified. This demonstrates the existing encoding limit that the
bridge's decimal-string fields must handle.

`TestCompactAuditBridgeOnEncryptedLegacyCopy` verified the first slice
on the current SQLCipher engine. The pre-slice writer generated two
synthetic events. After closing the database, the test froze the main-file
bytes and verified that the WAL sidecars were absent. It appended one
compact event to a copy and reopened it read-only. Both legacy rows and
the frozen source bytes were identical. The compact event matched an
independent literal with version `"1"` and revision `"9007199254740993"`
and extended the verified legacy tip.

A simulated insert failure left the persisted legacy rows and tip intact.
Changing the second legacy row made the mixed-chain verifier identify
sequence 2 and its event ID. A numeric-revision mutation failed the
reopened-payload assertion with the rounded value `9007199254740992`.
This evidence covers the mixed chain and exact values (DB-016/017) on
synthetic data from the current legacy writer. Historical release
interoperability, command and receipt atomicity, and activation have
their own gates.
