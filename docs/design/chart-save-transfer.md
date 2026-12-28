<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# MI-4 bounded chart saves

**Proposed, 2026-12-27.** The owner selected option A for design review.
The owner then selected A3, requiring durable transfer recovery across
restarts. This supersedes the volatile-only proposal in `d8498c5c`.
A3.1 starts with [disposable recovery measurements](../testing/resource-resilience-assurance.md#a31-changed-update-experiment).
Production implementation, resource budgets and changes to the desktop API require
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
   candidate chart ID before any chart mutation. Update requires an existing ID and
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
   Report the durable position separately from bytes received. After a
   lost reply, query the durable position under an exclusive resume claim
   before sending more. Discard any unconfirmed tail under that claim.
4. **Finish.** Require a complete, sealed durable checkpoint. Reject further appends
   under the handle lock. Independently recompute the framed digest on
   the host and reject any mismatch before validation. Validate the
   complete snapshot using the same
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

## A3 restart recovery

**Scope.** Recover a large save on the originating device after a process
restart, subject to the approved retention window and access to the same
account, keys and project copy. Direct saves remain unchanged. Recovery
covers only bytes durably checkpointed. It cannot promise unsent edits,
later changes, device loss or every keystroke.

### Two stores with different responsibilities

- **Device journal.** Before accepting chunks, persist a host-generated
  operation ID, protocol version, immutable Begin descriptor, candidate
  ID, original account incarnation, project copy and lineage, destination,
  digest and expiry in an authenticated manifest. Keep the snapshot in
  an app-private encrypted store outside the project, even for plain
  projects. No renderer-selected paths, plaintext spill, project export,
  backups of staging data or payloads in logs. The journal owns progress
  and recoverable bytes. It cannot establish that a chart was saved.
- **Project receipt.** Store a unique operation ID with its immutable
  request binding, principal, copy identity, result kind, chart ID,
  resulting revision and canonical acknowledgement metadata. Avoid a
  second payload copy. Commit the receipt in the same project transaction
  as the chart and audit event. For identical content, record the no-op
  and existing revision in that transaction without a chart mutation or
  new chart audit event. The current early return in `db.saveChart` must
  be adapted for this path. Failure to record a receipt rolls back the
  entire transaction. The receipt is authoritative for its operation,
  even after a later edit. It does not establish the current chart state.

A journal alone leaves a crash gap between project commit and local
bookkeeping. Project-only staging would put unfinished drafts in portable
project copies. The split keeps drafts local and commit evidence atomic
without a distributed transaction.

### Checkpoint and resume

1. **Receiving.** Use authenticated encryption with a unique per-operation
   data key wrapped by an approved account-bound device key. Authenticate
   the descriptor, field, position, length and attempt generation. Never
   reuse a nonce on retry or recovery. Persist chunks before atomically
   publishing the contiguous durable position. Require verified flush
   semantics for both data and metadata before advancing that position.
   Ignore unpublished tails. Never infer completeness from file length.
2. **Recoverable.** After every field is durable, verify the authenticated
   framing and full source digest, then durably publish a sealed manifest.
   Only now show “Ready to recover on this device”. This is not “Saved”.
   A crash before sealing requires rechecking the prefix. Resume a partial
   transfer only from an independently available frozen source matching
   the entire digest and descriptor. Otherwise explain which bytes are
   unavailable and offer the last saved chart or explicit discard.
   Never fill gaps from a newer chart or the original XML.
3. **Reentry.** After fresh sign-in and project unlock, verify key access,
   current permissions, account incarnation, copy lineage, destination,
   expiry and resource admission. Never revive a window handle or grant.
   Atomically claim the operation across processes with a fresh generation.
   Fence old attempts at append, seal, abort and commit. Require an
   exclusive process-safe claim through commit and reconciliation. A
   timeout alone cannot break a live writer's claim. Revalidate sealed
   data on read. Present the recovered snapshot separately from newer
   edits and require explicit confirmation to finish. A changed base
   uses the existing conflict rules. No silent overwrite or recreation.
4. **Commit pending.** Persist intent before entering the project
   transaction. Serialize authorization and project close with that
   transition. Cancellation before intent can stop the writer. After
   intent, show pending until resolved. Never report cancellation as
   rollback. Inside the transaction check for an existing receipt before
   applying any mutation. A matching duplicate returns its original
   result. Reject different inputs under the same ID. A uniqueness race
   rolls back the losing transaction before reading the winner.
5. **Reconcile.** On lost reply or restart, check the receipt before
   retrying. Pause autosave, dependent work and automatic navigation while
   uncertain. The existing assumption in `chart-document.ts` that failure
   means nothing was stored cannot apply here. On a match, recover the
   acknowledgement and separately refresh current state. Never mark newer
   edits clean. Allow a confirmed same-ID retry only after excluding an
   active writer and proving an intact, authoritative receipt history for
   this exact copy and operation lifetime. Missing evidence after restore,
   replacement, pruning or corruption means “Outcome unknown”. Block
   replay, especially a second create. Content equality cannot prove
   authorship. Never mint a replacement operation to bypass uncertainty.

### Lifecycle and approval gates

Distinguish pause from discard. On disconnect or quit, stop accepting
new work, drain committing writers, release RAM after the last consumer
and retain eligible checkpoints. On logout revoke grants and clear live
keys. Rotate by authenticated key rewrap with crash recovery. Deny resume
on revocation, unavailable keys, invalid authentication or corrupt state.
Never downgrade to plaintext. Publish terminal state durably before
cleanup. Make cleanup restartable, including orphaned data after failed
publication. Expiry disables resume. Resolve pending commit evidence
before disposing of reconciliation metadata. Bound outstanding uncertain
records and refuse new admission when capacity is exhausted.

Before implementation, review MR-3 with ADR-011, DEC-FORMAT compatibility
and migration, DEC-AUDIT, RILD-2b and security/retention owners. Require
a copy/restore identity mechanism, key custody and account deletion rules,
durability guarantees per filesystem, backup exclusion, receipt retention
covering all retry windows, pruning fences and older-client behavior.
DEC-FORMAT ratification alone does not approve these stores. Block writes
where continuity or exclusive ownership cannot be established.

## Resource and rollout gates

Apply [MEM-01 through MEM-12](resource-resilience.md). Admit atomically
before staging. Bound handles, retained results, total bytes, chunk count,
idle and absolute lifetime per caller and across the host. Reserve capacity
for UI, cancellation and other saves. Include the editor snapshot, encoded
frames, both digest passes, Go buffers, validation and layout, database and audit before/after
images, native memory and overlapping work. Reserve disk for encrypted staging,
manifest replacement, database journal growth, receipts and cleanup. Refuse impossible work early with an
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

- **Restart (MR-3, MEM-T07–12).** Kill the process before and after chunk
  flush, manifest publication, sealing, intent, commit, reply and cleanup.
  Reopen in a fresh process. Compare exact checkpoint bytes, candidate ID,
  revision, receipt and audit counts against an independent oracle. Race
  two resumptions and stale handles. Inject disk exhaustion, key rotation,
  revocation, tampering, expired receipts and restored copies. Require no
  partial chart, duplicate create, false saved status or automatic replay.
  Verify keyboard-accessible recovery and explicit discard on both hosts.

Rollback disables new transfers while retaining a compatible recovery
reader and reconciliation path. Never drop pending data or open a changed
format with an incompatible client. Restore direct saves only where safe
and disclose the original size limitation.
