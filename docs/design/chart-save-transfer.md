<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# MI-4 bounded chart saves

**Proposed, 2026-12-27.** The owner selected option A for design review.
Implementation, resource budgets and changes to the desktop API require
further approval. No format change, durable draft, worker or plugin authority
follows from this proposal.

## Problem and scope

[Native measurements](../testing/resource-resilience-assurance.md#mi-4-import-to-save-boundary-2026-12-27)
show that 10,000 tasks can fit the MSPDI importer yet overflow a 64 MiB
Wails request after JSON escaping. Wails reassembles its own chunks before
dispatch. Smaller transport fragments alone cannot fix this. Rejecting new
imports would strand existing charts. Raising the global limit would increase
exposure for unrelated calls.

Keep ordinary SaveChart calls compatible. Use a separate application-level
transfer for large creates and updates. Cover the dashboard create path and
the versioned editor writer, starting qualification with CPM and Gantt.
Do not route MSPDI import through this protocol. Its project check and
optional start-date adoption must remain atomic with creation.

## Proposed protocol

1. **Select.** Freeze one immutable snapshot in the editor's write queue.
   Count the UTF-8 bytes of the exact escaped direct envelope, including
   generated binding metadata, without materializing a second whole body.
   Use the direct path when it fits. Test the counter against captured
   runtime requests including Unicode, quotes and backslashes. If sizing
   cannot be guaranteed, choose transfer before dispatch. Never fall back
   after an ambiguous write.
2. **Begin.** Send bounded metadata only. Declare create or update, chart
   identity, base revision and exact byte lengths of kind, title, data,
   config and template ID. Use lossless decimal counters with checked ranges.
   Create requires empty ID and revision zero. Return a host-generated
   candidate chart ID before any write. Update requires an existing ID and
   positive revision. Bind a fresh opaque handle to this descriptor, the
   authenticated account incarnation, session, window, editor epoch and
   exact open project copy and generation. Derive authority on the host.
   A handle alone grants no access. Reject if caller identity cannot be
   established. Return an admitted chunk size and expiry.

   Bind the source digest at Begin. Hash the ASCII bytes of
   `GoPMgr/chart-save/v1` followed by a zero byte, then kind, title, data,
   config and template ID in that order. Prefix each field with its unsigned
   64-bit big-endian UTF-8 byte length, including zero for empty fields.
   Use SHA-256 over the frozen bytes before normalization. Compute it
   incrementally off the UI thread using a reviewed implementation. Admit
   client work before hashing. This checks content, never authority.
3. **Append.** Stream the five fields in declared order as independent
   bounded requests. Encode slices of complete Unicode scalars as UTF-8
   then standard base64. Reject malformed encoding, lone surrogates,
   unknown fields, empty chunks, wrong field or offset, repeats, gaps and
   overruns. Skip zero-length fields. Permit one outstanding append per
   handle and acknowledge only the next accepted position. Every encoded
   request, including framing and base64 expansion, must fit the Wails
   ceiling. Validate declared and actual sizes before allocating or copying.
   Lost append replies require abort or expiry before restarting. Append
   acknowledgements describe volatile bytes only.
4. **Finish.** Require every declared byte. Seal against further appends
   under the handle lock. Independently recompute the framed digest on
   the host and reject any mismatch before validation. Validate the complete snapshot using the same
   normalization, kind, JSON, layout, project scope and protected WBS rules
   as App.SaveChart and db.saveChart. Never silently truncate or reformat
   imported facts. Do not hold a database transaction across RPCs or layout.
   Serialize the transition to commit against revocation, close and project
   switch. Recheck authorization and copy identity under the project
   lifetime guard and pin that database through transaction completion.
   Do not resolve whichever database happens to be current.
5. **Acknowledge.** Return only operation identity, chart ID, project ID,
   revision, server timestamps and the normalization result after confirmed
   commit or verified no-op. Reconstruct the saved record from the frozen
   fields and returned metadata, including empty data/config defaults.
   Never mark intervening edits clean. Match the editor epoch before
   publishing. No large payload echo.

## Transaction and recovery rules

Share one transaction implementation with the existing writer. For creates
use an explicit insert-only branch with the host's candidate ID. A collision
must fail even for identical content. Passing a candidate as a caller ID to
today's upsert would lose generated-ID protection. For updates read within
the transaction and reject missing or foreign charts. Preserve the existing
identical-content no-op even for an older base. Otherwise require the exact
base in the conditional update and one affected row. Never recreate a
deleted chart. Keep the chart mutation and existing audit event in one
transaction. Roll back both on validation or audit failure. No audit or
revision change for a no-op.

Only one finish can claim a handle. Abort, disconnect, timeout and
revocation may win before that operation enters commit. Once commit starts,
report pending until the outcome is known. Never report cancellation as
rollback. Retain a bounded, expiring, owner-scoped terminal result for
status queries. Duplicate finish must never start another transaction.
Release payload memory on every terminal path and keep the reservation
until all consumers release the bytes. Drain committing work before closing
the database.

A lost finish response or uncertain database commit invalidates the
assumption in frontend/src/lib/components/charts/chart-document.ts that
a failure implies no write. Pause autosave, queued writes and dependent
actions for that chart. Keep edits and block automatic navigation. Query
status first. If unavailable, reconcile against the same project copy and
known chart ID after outstanding work has settled. Compare all normalized
fields and revision using a bounded read or host-side comparison. A match
can establish current content, not authorship or exactly-once delivery.
Missing, changed or inconclusive state requires explicit user resolution.
Never automatically repeat a create. Losing both the candidate ID and
volatile state on restart leaves the outcome unknown. Durable reconciliation
would need a separate approved receipt design.

## Resource and rollout gates

Apply [MEM-01 through MEM-12](resource-resilience.md). Admit atomically
before staging. Bound handles, retained results, total bytes, chunk count,
idle and absolute lifetime per caller and across the host. Reserve capacity
for UI, cancellation and other saves. Include the editor snapshot, encoded
frames, both digest passes, Go buffers, validation and layout, database and audit before/after
images, native memory and overlapping work. Use bounded volatile staging
only. Do not spill plaintext to disk. Refuse impossible work early with an
accessible reason and retained edits. Chunking limits individual requests,
not whole-document validation cost. If measured capacity or required
isolation is unavailable, block that workload pending the applicable
resource and supervisor gates.

Before enabling writes, qualify the following in order.

- **Sizing and ownership (MEM-T01–05, T10).** Measure both target hosts,
  set reviewed budgets, exercise limit minus one, exact limit and plus one,
  independent cross-language digest vectors for empty and multibyte fields,
  same-length substitutions and shifted field boundaries, hostile declarations, cross-window reuse, project replacement, last-slot
  contention and expiry. Prove bounded admission before expansion, including
  calls reaching the bridge outside the normal UI.
- **Atomicity (MEM-T06–10).** Use disposable plain and encrypted projects.
  Race two changed writes at one base, deletion, cancellation and duplicate
  finish. Inject ID collision, disk full, failed audit and lost replies.
  Reopen independently and compare full records, versions and audit counts.
  Require one successful changed revision at most, no partial create,
  no resurrection and no replay after an unknown outcome.
- **Integration (MEM-T11–12).** Regenerate bindings and API maps. Exercise
  direct and transferred saves in installed macOS and Ubuntu builds with
  the recorded fixture and representative schedules. Check progress,
  keyboard cancellation, retry, newer edits, conflict prompts, cold reopen
  and peak memory. A small successful control cannot qualify oversized saves.

Rollback stops new transfers, aborts unsealed work and reconciles committing
operations before returning to the existing save path. Keep oversized-save
guidance and disclose that reverting restores the original size limitation.
