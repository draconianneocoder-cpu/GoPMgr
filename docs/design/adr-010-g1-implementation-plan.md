<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# ADR-010 G1 implementation plan

**Status:** **APPROVED** by the maintainer on 2026-10-26, under the
conditions in the [P04 authorization](../review/ADR-010-G1-P04-authorization-decision.md), decisions
P04-D1 to P04-D8. It authorizes two things:

- **slice P04**, the G1 worker contract, registry and supervisor
  ([implementation plan](adr-010-implementation-plan.md) §8.2), as slices
  G1-1 to G1-9 in order;
- **the OWN-11 dependencies**, conditionally, per the
  [G1 dependency review](../interoperability/adr-010-g1-dependency-review.md).

**Still not authorized:**

- MPXJ import;
- project database migrations;
- broader architectural changes;
- release-readiness claims.

The [BLOCKED list](../testing/adr-010-g1-blocked.md) tracks hardware,
signing and platform tests, with the resource plan for each.

**Basis:**

- the [G1 transport design](adr-010-g1-transport-design.md) and the
  maintainer's [answers to Q1–Q5](../review/ADR-010-G1-open-questions-decision.md);
- the [G0 Windows transport report](../testing/adr-010-g0-windows-transport-report.md);
- the [test strategy](../testing/adr-010-test-strategy.md), test IDs
  TPT-006 to TPT-021 and TPT-023 to TPT-026 (added by P04-D3 and P04-D8).

## 1. What G1 delivers, and what it does not

From plan §8.2 (P04) and §8.3 (gate G1).

| G1 delivers | G1 does not include |
|---|---|
| The `.proto` contract, generated Go and Java code, and the compatibility tests | MPXJ or any file parsing (G2) |
| The internal registry: manifests, capabilities, compatibility | Project reads or writes, and any database change |
| The supervisor: launch, containment, admission, cancellation and grace, exit-code mapping, captured output | Any UI. The Plugin Center and job center come with G3 (P11) |
| One local-IPC transport per platform (§3) | A transport fallback (G1-Q1) |
| A **fake worker** in Java, built for tests only, that exercises every lifecycle path over the real transports | A shipped worker |
| The G1 test suite (§5) on every supported platform it can reach; the rest reported BLOCKED | A claim of Windows desktop support while Windows 11 x64 is BLOCKED (G1-Q4) |

**G1 gate** (plan §8.3): the fake worker and registry pass every lifecycle
and authentication test, and GoPMgr shows no regression with workers
disabled, on all supported platforms. Any platform G1 cannot test stays
BLOCKED, and G1 is not complete there.

## 2. Packages

These narrow plan §1.2 to what G1 needs. No `common` or `util` package
(AGENTS.md).

| Package | Owns | Depends on |
|---|---|---|
| `proto/gopmgr/interop/v1/` | The authoritative `.proto` sources | — |
| `internal/interop/contract` | Generated Go code and the descriptor set; schema lint | protobuf-go |
| `internal/interop/ipc` | `Transport` and `Endpoint` (design §3.1); admission (§3.3); one implementation per platform, chosen at build time | grpc-go, x/sys, go-winio (Windows) |
| `internal/interop/supervisor` | Process launch, Job Object or process group, clean environment, bootstrap, captured output, the §5.1 grace and escalation; the check of a worker's files before each start | ipc, registry, x/sys |
| `internal/interop/job` | The D-06 lifecycle states, cancellation, exit-code and gRPC-status mapping to typed `interop.*` codes | supervisor, contract |
| `internal/interop/registry` | Manifests, capability filtering by version and direction, protocol compatibility | contract |
| `workers/fake-worker/` (Java, test only) | A grpc-java worker with scripted behaviors (crash, hang, slow exit, oversize, flood, bad proof) | grpc-java, Netty NIO |

**Rules carried from G0:**

- **One goroutine owns each job's state.** Code that runs in a gRPC
  handler reaches the worker only through a synchronized handle. G0's
  race detector found handler code reading the worker handle before the
  launching goroutine had published it.
- **The server waits for its handlers on Stop**
  (`grpc.WaitForHandlers(true)`), so a job's results are read only after
  its session has finished.
- **A check that cannot run is an error, never a pass.** This covers the
  peer check, the leak and socket checks in tests, and the tree count.

## 3. Transport per platform in G1

| Platform | G1 transport | Condition |
|---|---|---|
| Linux x64 | UDS, JDK NIO on the worker side | Final selection after design §4.1 on the approved hardware |
| macOS arm64 | UDS, JDK NIO | Same; plus the signed, notarized check (TPT-002) |
| Windows x64 | `npipe-async` (one overlapped pipe) | Conditional. Not final until design §8 passes, including Windows 11 x64 desktop and signed execution |

**New Windows requirement from the G0 code review (proposed as admission
rule 4).** G0 found two facts that together let a same-user process stand
between the worker and the host:

- go-winio creates pipes with unlimited instances;
- the spike's DACL grants the user generic access.

So, after the host creates the worker's pipe, another process of the same
user can add an instance of that name. The worker's open may then reach
that process. The JDK also opens pipes without `SECURITY_SQOS_PRESENT`
(`WindowsChannelFactory` and `io_util_md.c` in JDK 21u). So that server
could impersonate the worker at `SecurityImpersonation` level.

The host's peer check still refuses the intruder's own connection, so it
cannot reach the host. What it gains:

- a denial of service, as in residual R4;
- the worker's token;
- the ability to feed the worker input.

G1 must therefore:

1. **create the pipe with an instance limit** equal to what the transport
   needs: 1 for `npipe-async`, 2 for `npipe-dual`. Use first-instance
   creation and remote-client rejection. If go-winio's `ListenPipe` cannot
   set the limit, the listener creates the handle with
   `x/sys/windows.CreateNamedPipe` and wraps it with go-winio's
   `NewOpenFile`;
2. **have the host prove the credential to the worker** before the worker
   acts on any command. This is mutual authentication: today only the
   worker proves itself;
3. **pass the G0 `second-instance` scenario.** At `d37425a` it FAILs with
   go-winio's listener on all three Windows runners. It PASSes on the G0
   prototype `npipe-async-single`: one instance, held by the host, with
   foreign clients disconnected from it rather than closed. Latency,
   `impersonate`, `connect-flood` and `connect-repeat` are unchanged;
4. **test an elevated host** with a non-elevated same-user intruder on
   Windows 11 x64, to confirm what mandatory integrity control allows
   there.

Items 1 and 2 add to design §3.3 and change no accepted requirement. The
maintainer made both **mandatory** (P04-D3).

They are tested against:

- same-user malicious processes;
- pipe impersonation;
- unauthorized second instances;
- replay;
- privileged and unprivileged process interactions (TPT-023 to TPT-026).

A design where worker-to-host authentication succeeds over an
unauthenticated host-to-worker channel is not accepted.

## 4. PR slices

Each slice is one small PR with its own tests. The order follows the
dependencies; nothing merges before its predecessor.

**[Maintainer decisions, 2026-12-21](../review/owner-decisions-2026-12-21.md).**
Later slices may merge while G1-5's TPT-013, TPT-017 and TPT-021 remain
open. All three must still pass before the G1 gate. TPT-017 passes for the
[installed files and the environment](#g1-7-verified-launch), and stays open
for signed installs. TPT-013 needs enforcement of memory and scratch limits, tested
with test budgets; the product's numbers come from G2 measurement. The
[scratch limit](#g1-5-scratch-limit) and the
[memory limit](#g1-5-memory-limit) are built with test budgets. For
TPT-021, G1 offers no debug logs. The rule that worker text reaches no log
passes with a [Java worker](#g1-8-java-worker-launch) on Linux with the pinned
Temurin 21, and in a manual run on macOS with OpenJDK 27, which CI does not
repeat. The Java part also runs on Windows Server in CI. Windows desktop
editions stay open.

G1-5's TPT-014 left `PLUGIN_NOT_INSTALLED` to G1-7, where it is now
[built](#g1-7-verified-launch).

| # | Slice | Content | Exit tests |
|---|---|---|---|
| G1-1 | Dependencies (OWN-11) | `go.mod` additions per the dependency review; `docs/DEPENDENCIES.md` entries; govulncheck clean on the default and DuckDB builds plus `GOOS=windows,darwin` | `go mod verify`, govulncheck, `make license-check` |
| G1-2 | Contract | `proto/gopmgr/interop/v1`, pinned generators, committed generated code, drift check in CI, schema lint (no `Any`, no opaque authoritative bytes), golden compatibility fixtures | TPT-010, TPT-011 |
| G1-3 | ipc, Unix | UDS endpoint in a private `0700` directory; owner and mode checks; `SO_PEERCRED` / `LOCAL_PEERPID` peer check before HTTP/2; one-shot listener; cleanup | TPT-006, TPT-008, TPT-018, TPT-020 |
| G1-4 | ipc, Windows | `npipe-async` endpoint with user-only DACL, instance limit, first instance, remote rejection, `GetNamedPipeClientProcessId` peer check; one-shot | TPT-006, TPT-009, TPT-018, `second-instance` |
| G1-5 | Supervisor | Launch with fixed argv and clean environment; Job Object (Windows) or process group (Unix); bootstrap over stdin (INT-02); capped, unpersisted stdout and stderr; §5.1 grace, escalation and bound M; fail-closed containment | TPT-007, TPT-013, TPT-014, TPT-017, TPT-021, TPT-022 |
| G1-6 | Job lifecycle | D-06 states; cancellation; exit-code and status mapping to `interop.*` codes and ADR-008 keys; no raw worker text in user messages | TPT-012, TPT-014 |
| G1-7 | Registry | Manifests embedded in or verified against the signed release; capability filtering by version and direction; unknown mandatory schema or protocol major rejected | TPT-015, TPT-016, TPT-017 |
| G1-8 | Fake worker and the G1 suite | Java fake worker (test only), the bridge under BR-1 to BR-9 (with BR-6a, BR-6b and BR-7a), and the full §5 suite in CI on every reachable platform | TPT-003, TPT-004, TPT-012, TPT-013, TPT-018, TPT-019 |
| G1-9 | Worker-disabled regression | GoPMgr with workers disabled: full existing suite, frontend smoke, release checks | Existing gates |

### G1-2 wire contract

The source is `proto/gopmgr/interop/v1`. The illustration in the
[implementation plan §3.2](adr-010-implementation-plan.md#32-proposed-protobuf-rpc-shape)
predates the contract review. Its field numbers were never deployed.
The host exposes the service and the worker opens the bidirectional
stream. Each direction has its own sequence. The host associates business
records and commands with the admitted operation and job.

**Admission and negotiation.** The one-time worker call-metadata proof and
transport peer check remain as specified in [transport design §3.3](adr-010-g1-transport-design.md#33-admission-rules-every-transport).
The first worker event is `WorkerHello`, with worker identity, version
ranges and worker nonce. On successful negotiation, the first host event
is `HostHello`, with the selected protocol and record schema versions,
effective limits, operation ID and host proof. The nonce and proof use
lowercase hexadecimal text.
The host proof retains the inputs defined in transport rule 7. No launch
credential is present in this IDL. The worker must verify the host proof
before acting on operational messages. A host that finds no supported
version overlap ends the RPC with gRPC status before any business payload.
The Go host selects the highest shared unsigned V1 minor and record
schema version. It uses the host minor range sent in bootstrap and the
host's configured record schema range. Both worker protocol endpoints
must use major 1. Minor zero is valid. Record schema zero is reserved.
Malformed offers and empty intersections are rejected before HostHello.
A worker that rejects the selection also sends no business payload.
The host waits for [worker confirmation](#g1-host-proof-wire-format)
on the admitted stream before sending operational commands.
Stream credits grant incremental application-level bytes and messages
in the direction identified by the envelope arm. Session ceilings and
operational admission remain host decisions.

| Wire surface | Source and meaning |
| --- | --- |
| `SourceKey`, `SourceReference`, `ProjectHeader` | D-08 keeps source artifact, source UID, namespace and family distinct. A lineage hint is an artifact-scoped observation. Only the host confirms lineage and assigns project identity. External and unavailable references retain their observed state without synthetic IDs. |
| `TaskRecord`, `RelationshipRecord`, `ConstraintRecord` | Hierarchy, ordinal, numeric display identifier and outline code are independent observations. Work-package and summary classifications can coexist. References to a parent, constraint target, link endpoint or assignment task name the task family. Source outline labels grant no authority over the host WBS. |
| `CalendarRecord`, `CalendarException`, `ResourceRecord`, `AssignmentRecord` | Base calendars, exceptions and independent resource identity are retained. Calendar fields reference calendars and resource fields reference resources. Work retains its source unit, with no assumed conversion to an eight-hour day. |
| `BaselineRecord`, `BaselineValue`, `TimephasedSeries`, `TimephasedSegment`, `CostRecord` | Baseline references name baseline keys and interval references name series keys. Series keep their native half-open boundaries and exact units/scales. Owner fields retain the family of the source entity referenced. Imported cost and rate observations do not create cost-control transactions or host rates. |
| `CustomFieldDefinition`, `CustomFieldValue`, `NoteRecord` | Definitions carry a producer type and an optional typed interpretation. A custom-field value references the definition family and the producer entity it describes. Unavailable oneof values cannot use the present state. |
| `FieldObservation`, `EvidenceChunk` | D-09 keeps source presence, transformation, representation, editing, export, validation, severity and provenance independent. `source_field` is a stable producer field key within the record family. `source_locator` identifies the reader's source location separately. An original scalar lexeme is a single source observation; its typed interpretation stays in the modeled field. Evidence chunks are explicitly labeled, non-authoritative and subject to the host's evidence policy. |
| `InspectAssessment`, `JobCompleted`, `JobFailed` | Inspect results separate format from version confidence. Counts, resource estimates and warnings are advisory worker observations. Partial inspection is informational and ends with failure, without a success digest. Each job has one terminal outcome. |
| `ExecuteCommand`, `JobProgress`, `SourceBlock` | Operation, artifact, correlation, idempotency, deadline, bounded upload and progress are separate. Admission and a complete stream grant no authority to activate a project. |

In a local reference, the known artifact, namespace, UID and family
together scope identity. A record's own key must name its record family.
An omitted protobuf field conveys that no value was transmitted. A
zero, empty textual value or false sent in an explicit-presence field can
be distinguished from omission. Implicit scalars use their protobuf
defaults. An `ObservedCount` for a given family can report zero, and an
unreported family has no `ObservedCount` entry. Known source absence, explicit null, unsupported, unreadable and unknown
have separate representations in `FieldObservation` or the narrower
unavailable oneof arms. An unspecified observation enum grants no
interpretation. Conflict, range, reference and capability validation
belong to the receiving implementation. Serialization alone cannot make
an invalid record acceptable.

Normalized durations and lag use signed millionths of working days,
assignment units use integer millionths, and normalized money uses signed
hundredths with separate currency. Original source decimal text and unit
can remain present when the exact normalized value is unavailable. Civil
time keeps source date, clock, zone and offset distinct. The host's format
gate, SQLCipher storage, calculation outputs, receipts and audit chain
remain outside this worker contract.

An assessment-only success can complete without a logical digest. A
successful record stream requires a logical digest, which identifies its
independent canonicalization version. Deterministic protobuf serialization does not provide that
canonicalization. Before the host accepts a logical digest, the receiver
must implement the canonical ordering, boundary framing and duplicate
validation required by [implementation plan §3.3](adr-010-implementation-plan.md#33-flow-control-and-state-safety).
No worker digest is by itself evidence of accepted or persisted data.

**Generation and verification.** On Linux amd64, run
`python3 scripts/interop-contract-codegen.py provision .tmp/interop-codegen`
once. Use `write` in place of `provision` to regenerate from that directory,
or `check` to compare all committed outputs without writing to the checkout.
The native tools are checksum-pinned and the Go plugins are module-pinned.
The Go descriptor code contains the pinned generator's `unsafe.StringData`
and `unsafe.Slice` views of generated string constants. Those views feed the
protobuf runtime's descriptor builder and compression code. They do not
reference incoming worker data. Retain the generated code as emitted and
review generator upgrades before changing the pins.

Run `go test ./internal/interop/contract/...` for the descriptor checks
and wire fixtures. CI also compares against the base revision's compiled
descriptor when available. A removed field number must be reserved.
Reassignment of an existing tag or direct use of a reserved tag fails
the comparison. The synthetic adjacent versions exercise retained
field data and open enum numbers. They are fixtures for the first
contract, so they do not establish compatibility with a released worker.
Run `bash scripts/check-interop-java.sh` with the pinned JDK and Maven on
PATH to compile the Java bindings and read the same fixtures. These checks
cover the protobuf contract. Live authentication and transport qualification
remain in the later G1 suites.

### G1-3 Unix listener

`internal/interop/ipc` implements the host-side Unix transport on Linux
and macOS. Each worker invocation receives a fresh 0700 directory under
the short system temporary path and a 0600 Unix socket. The transport
returns its ID and local address. The supervisor will serialize these
values in the one-shot bootstrap and publish them after registering the
launched child's PID. It must keep the child unreaped until the endpoint
closes.

The listener checks the kernel-reported PID during admission with
`SO_PEERCRED` on Linux and `LOCAL_PEERPID` on macOS. Connections refused
before PID registration or due to unavailable or mismatched credentials
are closed and counted. The first admitted connection closes the kernel
listener and belongs to the accepting caller. Closing the endpoint
unblocks pending accepts and leaves the admitted connection available
to that caller.

Cleanup works relative to the opened operation directory and checks
filesystem identities before removal. It removes the recorded socket
and only an empty original directory. Cleanup checks ownership and identity
even when the mode has tightened. Unexpected entries stay in place, and
cleanup failures are returned. Identity comparisons detect observed
path changes. The pathname checks and removals are separate operations,
so they do not establish an atomic guarantee against concurrent
modification by the same OS user.

Native socket tests run with `go test -race ./internal/interop/ipc`.
They cover permissions, PID checks, one-shot admission, listener
shutdown and scoped cleanup. This evidence covers the socket layer of
TPT-006, TPT-008 and TPT-018. Protocol authentication, process
supervision, worker bootstrap and packaged gRPC operation are tested in
later slices, including TPT-020 for bootstrap behavior.

### G1-4 Windows pipe listener

The Windows preview endpoint uses one local byte-mode named pipe instance
with a protected current-user DACL and kernel-enforced remote-client
refusal. Admission compares the kernel-reported client PID with the
registered worker PID. The supervisor must hold the child's process
handle until the endpoint closes. Refused clients are disconnected from
the same instance. After the first admission, the connection owns the handle
and the listener stops accepting.

The listener serializes connect operations. A pinned, event-backed
overlapped connect remains owned by `Accept` until Windows reports
completion. Shutdown requests cancellation before waiting for completion.
An unexpected cancellation error is returned to the caller while the
outstanding operation retains cleanup ownership. go-winio manages stream
I/O and deadlines after handoff. The only `unsafe` operation computes the
compile-time size of Windows' typed security-attributes struct.

The Windows preview job runs native race tests against kernel pipe
attributes, a child-process round trip, and endpoint shutdown. That
evidence has a Windows Server preview scope. Windows 11 desktop
interoperability, elevated and unelevated split-token behavior, and
signed installation remain qualification gates.

### G1-5 Unix process ownership

The Unix process primitive starts the worker in a private process group
with none of the user's environment and explicit stdin, stdout and stderr files. It
observes the leader's exit before reaping it. This lets the supervisor
close IPC admission and finish group termination while the leader still
reserves its PID. A single lifecycle owner treats a lost child as an
ownership failure.

Linux observes exit with `waitid(WEXITED | WNOWAIT)`. On macOS, blocking
`waitid` can report a stopped child even with `WEXITED`. The macOS
implementation uses a kqueue exit notification, then confirms terminal
status with `waitid`. If the exiting child is already unavailable for
kqueue registration, `waitid` verifies that it is still a direct child
and waits for terminal status. macOS can also report `EPERM` for a
group whose only member is the unreaped leader. The fallback verifies
the leader's exit and sole membership before accepting that result.

The Unix supervisor creates the endpoint and registers the launched PID
before returning the listener. A single owner terminates the group,
closes admission and reaps the leader. The listener closes before reap
to preserve the PID admission invariant in transport §3.3. Callers
cancel their admitted RPC stream before requesting shutdown.

Shutdown callers share the provisional one-second grace and two-second
wait bounds. A cancel command starts the same period when the host sends it.
The host stays connected meanwhile, so that the worker can answer, and the
scratch and memory limits still apply. If the session ends earlier, the worker
gets no second period. A job that completes in spite of the command lifts it.
That the host stays connected and that a completed job lifts the period are
interpretations of 2026-12-25 of [transport
§5.1](adr-010-g1-transport-design.md#51-grace-period-escalation-and-shutdown-bound-g1-q5).
The maintainer has not confirmed them yet. No host code sends the command.

After the bound expires, the supervisor continues cleanup
and refuses new launches of that plugin until the overdue child is
reaped. Other plugins and healthy concurrent runs remain eligible within
the [worker limit](#g1-5-worker-limit).
A confirmed ownership loss prevents numeric process-group signaling and
leaves the affected plugin unhealthy.

Native Go tests exercise PID admission, launch rollback, normal and forced
exit, stopped workers and group cleanup after leader exit. Virtual-time
tests check the caller deadline and delayed-reap quarantine. Full G1-5
qualification remains open.

### G1-5 Windows process ownership

The bootstrap, diagnostic and session sections below describe code shared
by both platforms, except where they say Unix. Windows supplies its own
launch, termination and pipes.

The supervisor creates a kill-on-close Job Object, creates the worker
suspended, assigns it to the job and only then resumes it. A failed
assignment or resume ends the worker and fails the launch. The worker
gets the fixed argv, three standard streams and three variables:
`SystemRoot`, which Winsock needs, and `TEMP` and `TMP`, both set to the
launch directory. No other handle is inherited. Escalation is
`TerminateJobObject`, which also reaches descendants of a worker that has
exited. The job handle stays open until the worker is reaped, so a host
that dies first still ends the tree. One gap remains: a host that dies
between creating the worker and assigning it leaves a suspended process
that never ran and that no job ends.

Transport §6 asked G1 to evaluate assigning the job at creation. Go
1.27.5 does not offer that in `syscall.SysProcAttr`, and calling
`CreateProcess` directly with an attribute list needs `unsafe.Pointer`,
which this repository forbids. The approved suspended sequence therefore
stays. The one call that needs the address of a structure, setting
kill-on-close, is a short C function; a build without cgo refuses every
launch.

`os.Pipe` has no deadlines on Windows, and the bootstrap write and the
diagnostic drain rely on them. Both use a private pipe with the same
name, access and single-instance rules as the worker endpoint. The host
end is overlapped, so deadlines work; the worker end is an ordinary
blocking handle. The input pipe is created for both directions, because
Go cannot detect overlapped mode on a write-only handle. The worker still
gets a read-only end.

The shared supervisor tests run on Windows, with native tests for the
tree, the launch inputs and the pipes. The Windows preview job runs them
under the race detector. This is Windows Server evidence: Windows 11
desktop and packaged qualification stay open (§7).

### G1-5 Unix worker diagnostics

The supervisor gives stdout and stderr independent private pipes and
drains both beyond the provisional 64 KiB limit. Each final summary
reports bytes observed within the window, excess bytes, and whether the
stream reached EOF. The host discards the worker text after reading it.
No worker text is exposed through the summary, logged, or persisted.

After process cleanup, both readers share one deadline: a provisional
250 ms before the shutdown deadline, so the caller receives a drain error
instead of a bare timeout. If cleanup has already passed that point, the
drain stops at once and may report an incomplete count for a closed
stream. On spontaneous exit the readers get one provisional kill-to-reap
interval. An open writer at the drain deadline yields an incomplete count
and a diagnostic error. If cleanup outlasts the shutdown deadline, the
caller's timeout still comes before the final counts.

A descendant that left the process group can outlive the worker and hold
its output open. By maintainer decision on 2026-12-21, the plugin then
cannot launch again until every writer has closed the output; meanwhile the
supervisor keeps discarding it, so the writer is not blocked. The caller
still gets its result at the deadline. If a read fails, closure is
unproven and the plugin stays blocked until the host restarts. An escaped
descendant that holds neither stream is not detected.

Native tests verify distinct counts above pipe capacity, bounded worker
cleanup when a writer stays open, and the block on launches until it
closes. The Unix increment covers the default
host path, which Windows shares over its own pipes. G1 offers no debug
logging ([decision](../review/owner-decisions-2026-12-21.md)).

### G1-5 Unix worker bootstrap

The host creates a private stdin pipe, registers the child PID, writes
one length-prefixed V1 protobuf frame, and closes its writer before
publishing the run. The frame is at most 4,096 bytes including the
unsigned-varint prefix. It contains the operation and worker IDs,
transport and endpoint, V1 protocol minor range, fresh 32-byte launch
credential, and an expiry 60 seconds from preparation. A write deadline
uses that same expiry. Setup, registration and write errors go through
launch cleanup.

The generated bootstrap message is separate from the gRPC session
messages. The host clears the frame after use and clears the key on
launch failure. After successful publication the Unix run owns the key
until one trusted claim, expiry, shutdown or observed process exit.
Claim checks the same millisecond deadline sent to the worker, even
when the expiry callback is delayed. The claimant owns clearing the
buffer at the end of the handshake. The native Go fixture verifies
the metadata and EOF before connecting to the registered Unix endpoint,
then checks that exactly one of two concurrent claims receives the
frame's key.

The wire expiry remains a supervisor backstop through READY. Claiming
the key transfers ownership and leaves the timer armed. The session
caller can complete startup once, after it observes verified READY on
the admitted stream and before wire expiry. Explicit shutdown and
observed exit retire the timer, even after key transfer.

Expiry before completion starts the existing shutdown sequence and
records `PLUGIN_START_FAILED`. The grace and caller bounds start at
the wire expiry, even if the timer callback runs late. Claim, READY
confirmation and shutdown all check the absolute deadline. A shutdown
requested before expiry uses its own start time. The process owner
still closes the endpoint before reaping and preserves worker exit
classification and cleanup errors.

Virtual-time supervisor tests cover an unclaimed key, a claimed key
without READY, and READY before or at expiry. They also check
shutdown and observed exit after a claim. The Unix gRPC session runner
uses a separate caller-supplied handshake deadline.

The Java contract module provides the worker-side reader. It accepts one
canonical frame of at most 4,096 bytes and reads at most one extra byte
to confirm EOF. It closes the input on every outcome and checks expiry
after successful closure. Stdin closure and the write deadline belong
to the host. The reader itself does no transport I/O. It recognizes
absolute Unix addresses and the local named-pipe prefix, with no
Windows runtime evidence. Refusals use exit-code categories 20
(malformed) and 24 (expired) without including the frame or I/O error
details. After reaping a Unix worker, the supervisor maps exits 20 and
24 to `PLUGIN_START_FAILED` with distinct refusal and expiry reasons.
It preserves any cleanup errors alongside that classification.

A literal wire fixture and boundary tests exercise the Java reader.
The Java startup adapter returns the reader's rejection status or
hands valid startup metadata to the worker and returns its status.
A test-only JVM entry point verifies the three outcomes through real
stdin and OS process exit, including empty stdout and stderr. The
production worker entry point and the mutual authentication exchange
remain open. Claim handles key ownership only. Session code must
still enforce the peer and proof checks before processing operations.

### G1-5 typed startup failures

These failures before READY report `PLUGIN_START_FAILED` with a fixed
reason, joined with its cause, in addition to refusal and expiry of the
bootstrap:

- the endpoint did not open;
- the worker process did not start, which includes a missing worker
  executable and a failed containment step;
- the started worker could not be registered or given its bootstrap;
- the handshake deadline passed before READY;
- the worker exited by itself, left the stream, broke the message sequence
  or failed its proof before READY.

The host decides this before it closes the connection, because closing it
can make a healthy worker exit too. The host's own refusal of a worker's
hello, such as a version mismatch, is not a startup failure, because a
retry cannot help. Neither is a shutdown that the host requested.

A refusal because the plugin is quarantined is not a startup failure, even
when the quarantine begins while another worker is starting, because
`PLUGIN_START_FAILED` allows a retry. The caller's own cancellation or
deadline stays the caller's in the error, although
[its code](#g1-6-failure-codes) before READY is the same. If a failed launch is also not reaped in
time, the error matches both the startup failure and the unhealthy
worker. The unhealthy result takes precedence, and G1-6 must check it
first.

This covers the missing-executable, handshake-timeout and broken-runtime
parts of TPT-014 on the host. The last uses a real Java launcher that
cannot create its VM, through
`scripts/check-interop-java.sh --session`. Failures after READY and
version mismatch are covered under
[G1-6 failure codes](#g1-6-failure-codes), and the retry under
[G1-6 bounded retry](#g1-6-bounded-retry). `PLUGIN_NOT_INSTALLED` comes from
the [verified launch](#g1-7-verified-launch).

Plan B.9 lists a JVM failure under `PLUGIN_START_FAILED`, while transport
§5 maps a worker that starts and then exits with an unlisted code to
`PLUGIN_UNHEALTHY`. The maintainer [decided on 2026-12-21](../review/owner-decisions-2026-12-21.md)
that B.9 applies before READY, whatever the exit code, because no job or
source has been sent and a retry is safe. This includes code 3 (JVM out of
memory), whose `RESOURCE_LIMIT` message would blame a file that was never
read. After READY, §5 applies unchanged.

If the caller cancels at the moment a worker fails, the error can match both
the cancel and a startup reason. The cancel takes precedence. A startup
failure that leaves the plugin quarantined also matches the unhealthy worker,
which takes precedence over a retry.

### G1-5 worker limit

The supervisor never runs more workers than the host's limit. The check and the reservation are one step, before the
endpoint opens or a process starts. The host supplies the limit; without
one, no worker starts. No number is set here: it depends on the
memory budget, which
[OWN-10](../review/ADR-010-v2.2-ACCEPTED-OWNER-DECISIONS.md) reserves for
a decision based on measurement.

A worker counts until it is reaped and its output has closed
([MEM-07](resource-resilience.md)). A quarantined worker therefore keeps
its slot, and one that is lost for good keeps it until the host restarts.
Other plugins stay eligible during a quarantine only while a slot is free.
At the limit, a quarantined plugin is still refused as unhealthy, because
waiting for a slot would not help it.

Two leftovers are not counted: an escaped descendant that holds neither
output stream, and, on Windows, a suspended worker that never ran and
could not be ended after its launch failed.

At the limit, a job waits for a free slot and then reports `PLUGIN_BUSY`,
as the maintainer [decided](../review/owner-decisions-2026-12-21.md). This
is not a startup failure, because nothing started, and the `RESOURCE_LIMIT`
message would blame the file. The wait ends when a slot comes free, at a
limit that the caller supplies, or when the caller cancels or its deadline
passes. It must be bounded, because lost workers can hold every slot until
the host restarts. Waiting jobs are not queued in order: when a slot comes
free they all try again. A retry after a failed start does not wait again.
The waiting time has no value yet. The maintainer
[approved the wording](../review/owner-decisions-2026-12-21.md) of the
message.

This covers the worker-count part of TPT-013 and cleanup after a crash or
shutdown while other workers run. The [scratch limit](#g1-5-scratch-limit)
and the [memory limit](#g1-5-memory-limit) are separate. The value of every
limit stays open.

### G1-5 scratch limit

The host creates one private directory for each worker. It is the worker's
working directory and, on Windows, also `TEMP` and `TMP`. The policy of each
[release](#g1-7-worker-registry) sets a limit in bytes; without one, no worker
starts. All workers together can use the worker limit times the largest one. No
number is set here, as for the worker limit.

The worker's owner adds up the directory every 100 ms. It counts logical
file sizes plus 4 KiB for each entry, so that many empty files also reach the
limit, and it follows no links. A worker over the limit is ended at once,
without the grace period. After READY the job reports `RESOURCE_LIMIT`; before
READY no file was sent, so it is a failed start. A cancel or the caller's
deadline outranks the limit. Once the host has the final result, the limit no
longer applies, so it cannot turn a finished job into a failed one.

If the directory cannot be measured ten times in a row, or is no longer
where the host created it, the host ends the worker and reports its own
fault. It never treats an unmeasured worker as one within its limit.

The directory is deleted after the worker is reaped. If another program still
holds a file in it, the job keeps its result, the plugin stays quarantined
with its slot taken, and the host tries again until the directory is gone. The
maintainer [approved this retry](../review/audit-owner-decisions-2026-12-24.md#1-scratch-directory-retry)
on 2026-12-24. If the job fails, its error includes the system's reason, without
the name of the file, which can hold project text.

This is a check at intervals, not containment:

- a worker can pass the limit by what it writes between two checks, and
  during the grace period, when nothing is measured;
- a file that was deleted while still open is not counted, nor is anything
  written outside the directory;
- where the temporary directory is held in memory, as `/tmp` often is on
  Linux, scratch uses memory that no worker process shows;
- a host that crashes leaves the directory behind, with whatever plain text
  the worker put there. Nothing sweeps it at the next start yet;
- the directory has mode `0700` on Unix. On Windows it has the access rules
  of the user's temporary directory.

A JVM ignores the working directory for temporary files, so a Java worker's
[fixed arguments](#g1-8-java-worker-launch) include two flags for them.

### G1-5 memory limit

The policy of each [release](#g1-7-worker-registry) sets a second limit in
bytes, for the memory of a worker and everything it started. Without it, no
worker starts. All workers together can use the worker limit times the largest
one. No number is set here.

The worker's owner measures memory in the same check as scratch, before it.
Most rules are the same: the worker is ended at once, the job reports
`RESOURCE_LIMIT`, a breach before READY is a failed start, a cancel or the
caller's deadline outranks it, and a final result that the host has stands.
Ten measurements that fail in a row end the worker as a host fault. Memory
and scratch are counted apart, so that one that works cannot hide the other.

Each system counts something different, so G2 needs a number for each:

| System | What is measured | Shared memory |
|---|---|---|
| macOS | The physical footprint of each process in the worker's group, as Activity Monitor shows it. It includes compressed and swapped memory | As the system attributes it |
| Linux | `VmRSS` plus `VmSwap` of each process in the group | Counted once for each process |
| Windows | The most memory that the Job Object's processes ever had committed together | Commit, not use: a process can commit memory that it never touches |

Windows also refuses memory above a hard cap, a quarter over the limit. A
worker that asks for too much at once then fails by itself before the next
check. So the host reads the figure once more after the worker has left. If
the worker left by itself after READY and was over its limit, the job reports
`RESOURCE_LIMIT` instead of a crash. This last look applies on every system.
The Windows figure can include a request that was refused. This is not
documented; it was
[observed on one Windows build](https://learn.microsoft.com/answers/a/13094597)
in a Microsoft Q&A answer. It means that a worker that was refused memory and
coped with it can still be ended.

This is a check at intervals on macOS and Linux, not containment:

- a worker can pass the limit by what it takes between two checks, and a
  large scratch directory makes that time longer;
- a descendant that left the group is not counted;
- scratch held in memory, as described above, is not counted;
- the system can end a process for lack of memory before the host looks. The
  last look then finds nothing, and the job reports a crash.

cgroup v2, which the v2.1 plan names for Linux, stays with
[later security work](adr-010-g1-transport-design.md#6-process-tree-and-resources).
The Java heap limit (`-Xmx`) is one of a Java worker's
[fixed arguments](#g1-8-java-worker-launch).

### G1 host-proof wire format

**Approved 2026-12-20.** The maintainer approved the encoding below for
G1 and separately approved `WorkerHealth(READY)` as the worker's
confirmation on the same admitted stream.
[P04-D3](../review/ADR-010-G1-P04-authorization-decision.md),
[transport rule 7](adr-010-g1-transport-design.md#33-admission-rules-every-transport)
and [TPT-025](../testing/adr-010-test-strategy.md) require proof of
the launch credential bound to the nonce, operation, and host direction.
The current protobuf carries the fields required by the approved encoding.

- Generate a fresh 32-byte worker nonce with the platform CSPRNG for
  each handshake. `WorkerHello.nonce_hex` and `HostHello.proof_hex`
  each carry exactly 64 characters from `[0-9a-f]`.
- Use the 32 bytes from the private bootstrap as the HMAC-SHA-256 key.
  Encode the full 32-byte tag in lowercase hex. The exact input is
  the ASCII label `GoPMgr/interop/v1/host-proof`, one `00` byte, the
  32 decoded nonce bytes, then the nonempty UTF-8 bytes of the operation
  ID from the validated bootstrap. Preserve those ID bytes exactly,
  including Unicode form. The bootstrap frame cap already bounds
  their length. The fixed label and nonce width determine the
  boundaries of the three input fields.
- The worker checks that `HostHello.operation_id` matches the bootstrap
  ID byte for byte and compares the decoded tag using a constant-time
  library comparison. The worker keeps its operational command gate
  closed until this check and the negotiated-version checks succeed.
  Use standard-library HMAC and the existing lowercase-hex convention.
  See [RFC 4231](https://www.rfc-editor.org/rfc/rfc4231) and
  [RFC 4648 §8](https://www.rfc-editor.org/rfc/rfc4648#section-8).

The host continues to require OS peer admission before HTTP/2 and the
single-use worker metadata proof before invoking the `Connect` handler.
Confirm the production metadata format against the G0 implementation
and retain a distinct host direction label. Keep the nonce and proof
scoped to the admitted RPC and discard the launch credential when the
handshake succeeds, fails, or is cancelled.

After receiving `HostHello`, the worker sends `WorkerHealth(READY)` on
that stream only after verifying the host proof and the negotiated
protocol and record schema versions. The host waits for this confirmation
before marking the session READY or releasing operational commands.
An early READY, a READY on another stream, or a missing READY leaves
the command gate closed. This uses the existing protobuf event.

**Synthetic interoperability vector.** The example operation ID is
`op-é` with precomposed U+00E9, encoded as `6f702dc3a9`.
The Go and Java standard libraries produced the same tag independently
from the specified fields and the literal input bytes, respectively.

| Field | Hexadecimal bytes |
| --- | --- |
| Key | `000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f` |
| Label and separator | `476f504d67722f696e7465726f702f76312f686f73742d70726f6f6600` |
| Nonce | `202122232425262728292a2b2c2d2e2f303132333435363738393a3b3c3d3e3f` |
| Operation ID | `6f702dc3a9` |
| Expected tag | `7fa1097b13855c94e4a4a691a173284bd080fe5293299846e7c2dd00b7dfcb61` |

The Go encoder and JVM verifier are checked against this literal
vector. The JVM fixture also covers nonce and tag mismatches,
noncanonical encodings, and exact operation ID binding. The JVM readiness
check evaluates the host's first response using the exact offer sent
on that stream. It yields a READY event only after verifying the
proof, checking the selected protocol against the bootstrap and
worker ranges, and checking the selected record schema against the
worker's range. Protobuf version numbers are compared as unsigned
values. Record schema zero is reserved for an unspecified version.
The Go host exchange reads the worker hello, sends the proof and waits
for READY on that same gRPC stream before returning success. The
in-memory gRPC fixture demonstrates observed message order, refusal
of READY as a first event, independence of two streams on one
connection, and cancellation while waiting for READY. The session caller still owns transport admission,
the credential, the handshake deadline and operational command
release. The session runner supplies a stream with envelope validation. Run a real Go-to-Java Unix
session for admission, one-time proof use, cancellation and the
operational command gate. Check that
a valid same-stream READY releases commands, and that early,
wrong-stream, or absent confirmation keeps them blocked. The vector
checks serialization and calculation for one input. Runtime
authentication, deadline enforcement and platform qualification require
separate execution evidence.

The Go Connect interceptor uses the G0 metadata key `x-g0-proof` and
the lowercase hexadecimal HMAC-SHA-256 tag over the UTF-8 bytes of
`gopmgr-g0spike/connect/v1`, NUL, launch operation ID, NUL, launch
worker ID, in that order. Each worker launch gets its own interceptor.
Exactly one matching metadata value admits one Connect handler.
Rejected metadata leaves admission available, and handler failure after
admission leaves it spent. The gRPC fixture uses a literal tag computed
independently from the G0 transcript. Supervisor registration must still
put the interceptor behind OS peer admission and shut down the server
when the worker's handshake budget expires. The session runner below
handles those obligations. The Java Unix fixture sends the metadata on
its generated Connect call.

### G1-5 Unix gRPC session

The supervisor serves one registered `WorkerSession.Connect` on the
PID-checked Unix listener with a 4 MiB send and receive limit. The
metadata interceptor gates handler entry. The handler checks the
`WorkerHello` identity against the launch record, sends the host proof
and waits for same-stream READY. The supervisor checks both the wire
expiry and the caller-supplied handshake deadline under its lifecycle
lock. The launch key is cleared before handing the stream to its
continuation, or during teardown if startup fails.

The session runner owns the gRPC server and the admitted socket.
Cancellation closes that socket before stopping the server, including
while gRPC is waiting for the HTTP/2 preface. Closing the listener after
admission still leaves the admitted stream usable. The runner joins
the server and handler before returning and requests bounded worker
shutdown. The negotiated entry point uses the launch's protocol range.
The caller supplies supported record schema bounds, effective limits,
a nonempty host-assigned job ID and a continuation that returns on
stream cancellation. The continuation receives a typed stream with
envelope validation in both directions. It may use one sender and one
receiver concurrently and must join them before returning.

Each direction starts at sequence 1 and advances by one for every
message. WorkerHello, HostHello and the worker's initial READY are
session-scoped and use an empty job ID. Subsequent events and commands
must carry the exact host-assigned ID. A wrong or missing ID, gap,
duplicate, zero, or overflow ends the session. The runner withholds
the invalid payload and preserves the failure even if the continuation
ignores its read or write error.

A validated Execute starts the job once its send succeeds. A receiver
with a job payload arriving during that send waits for its outcome.
A failed send ends the session, and a second Execute is refused before
transport. Job records, progress, assessments, source credit and terminal
results can reach the continuation only while the job is running.
The first JobCompleted or JobFailed closes job-data delivery. Worker
health messages are independent of the job result. A dispatched job
whose continuation returns normally without a terminal result fails
the session. JobFailed is a delivered failed job result. The continuation
owns its application-level handling, including payload and digest
validation. Stream cancellation still follows the supervisor's shutdown
path.

An invalid envelope before READY is a startup failure. After READY it ends
the session with its own gRPC status.

After its terminal result the worker keeps the stream open until the host
closes it ([decision](../review/owner-decisions-2026-12-21.md)). A worker that exits first
can fail the session if the host has not read its result yet. Once the host
has read it, the host's own work on it decides the job.

Run `go test -race ./internal/interop/supervisor -run 'TestWorkerSession'`
on macOS, Linux and Windows. The native Go subprocess checks the host proof and
acknowledges a fixture command on the admitted stream after READY.
Other cases check missing proof, stalled READY, pre-canceled startup
and cancellation after the server starts reading the preface. A native
worker with a disjoint record schema range receives no HostHello, and
the host stops before the continuation. Native envelope cases
verify the continuation receives no payload for a wrong or missing job
ID or a duplicate or skipped sequence. The worker also observes closure
before an outbound command with a different job ID. Native lifecycle
cases cover records and completion before Execute, successful record and
completion delivery, a second terminal result, records after JobFailed
and an executed job ending without a result. Controlled tests hold the
Execute send while a completion is read and check both send outcomes.
They also verify that duplicate Execute never reaches transport.

For the cross-language fixture, put pinned Temurin 21 and Maven 3.9.11
on PATH and run `bash scripts/check-interop-java.sh --session`
on macOS, Linux or Windows. This compiles the test-only Java peer and launches
it through the same Go process owner. It reads the private stdin frame,
opens a generated Connect RPC over a JDK NIO Unix socket with the
worker metadata proof, verifies the host proof, checks the negotiated
selection and limits, and sends READY. The host sends a fixture command
after READY and checks the Java acknowledgement and
[how the job ends](#g1-8-java-worker-launch) on that stream. The negative fixture supplies a deliberately unsupported protocol
selection through the lower-level exchange. Java verifies that host proof and
withholds READY. Go checks the distinct worker exit
status and confirms the continuation never ran. CI runs this check on
Linux and on Windows Server, where the [pipe bridge](#g1-8-java-pipe-bridge)
takes the socket's place.

Both cases use synthetic job data and fixed fixture versions. The
packaged Java worker, application integration and Windows desktop
qualification still require their own evidence.

### G1-6 flow control

Each side sends source blocks or records only
against credit from the other. The [contract](../../proto/gopmgr/interop/v1/session.proto)
states what each message costs (TPT-012). `transfer.go` in the supervisor runs one job
on these rules:

- One goroutine sends and one receives. The receiver returns a record's credit
  after the host has accepted it, so a slow host slows the worker, and the
  records under way never exceed the host's window.
- The sender never waits for source credit while it holds a grant for the
  worker. The worker may need that grant before it can return source credit,
  and both would then wait forever.
- The host refuses its own message without credit before it is sent. A worker's
  record without credit, or a zero or overflowing grant, is `PROTOCOL_ERROR`.
- A send can wait in the transport because the worker stopped reading. The
  receiver closes the connection when the job ends, which releases it. What the
  host was still sending when the final result arrived is dropped without a
  fault on either side.
- `JobCompleted` before the last source block is sent is `PROTOCOL_ERROR`: the
  worker cannot have read the whole source. This is an interpretation of the
  contract, which was silent. `JobFailed` can come at any time.

The caller must give a window of at least the largest message. Its source must
not block without end, because Go cannot interrupt a `Read`; a file is fine.
Nothing calls `transfer` in the app yet, and the size of the window is a G2
measurement. The other `SessionLimits` are sent to the worker but not enforced.
The host counts a message's size after decoding it. A worker that repeats a
field on the wire can therefore send more than it is charged for, up to the
transport's 4 MiB for each message.

| Peer | Where it ran | What it shows |
|---|---|---|
| Native Go worker that keeps its own account of both credits | macOS, Linux; Windows in CI's preview job | A source of 1 MiB with three records per block and a window of two. Cancel, worker crash, refused record, truncated source and early results while the other side waits or a write is stuck |
| Java worker with a 32 MiB heap | Linux | A source of 48 MiB, 1 MiB of diagnostics and a slow host. Cancel while both sides wait |

### G1-6 failure codes

Every failed launch or session ends in one plan B.9 code and its
translation key. The supervisor records who ended the work, and
`internal/interop/job` maps that to the code. Neither uses text from the
worker or from gRPC. If several reasons apply, the first one here wins:

| Order | What the host saw | Code |
|---|---|---|
| 1 | GoPMgr has the worker's release turned off | `PLUGIN_NOT_AVAILABLE` |
| 1 | The registry calls the worker incompatible, or it offers nothing although its release is on | `PLUGIN_INCOMPATIBLE` |
| 1 | The plugin is quarantined, also when that follows a cancel (transport §5.1) | `PLUGIN_UNHEALTHY` |
| 1 | The worker's directory is absent, also when the caller canceled | `PLUGIN_NOT_INSTALLED` |
| 1 | The worker's files are not those of the release, also when the caller canceled | `PLUGIN_SIGNATURE_INVALID` |
| 2 | The caller canceled, the host shut the worker down, or it sent a cancel | `USER_CANCELLED` |
| 2 | The caller's deadline passed after READY | `RESOURCE_LIMIT` |
| 2 | The worker passed its [scratch](#g1-5-scratch-limit) or [memory limit](#g1-5-memory-limit) after READY and the host ended it, and the caller had not canceled | `RESOURCE_LIMIT` |
| 2 | The caller's deadline passed before READY | `PLUGIN_START_FAILED` |
| 2 | No worker slot came free in time, or before the caller's deadline | `PLUGIN_BUSY` |
| 3 | The worker offered no usable protocol or record schema version | `PLUGIN_INCOMPATIBLE` |
| 4 | The worker failed before READY | `PLUGIN_START_FAILED` |
| 5 | The worker broke the session rules, including the message size limit | `PLUGIN_UNHEALTHY` |
| 6 | The worker reported `JobFailed` | From the table below |
| 7 | The worker left | From its exit code, transport §5 |
| 8 | Anything else, such as host faults while preparing a launch or a worker that cannot be measured | `INTERNAL` |

| `JobFailed` code | Code |
|---|---|
| Unsupported format | `INPUT_UNSUPPORTED` |
| Unreadable source, invalid record | `INPUT_INVALID` |
| Password required | `INPUT_PROTECTED` |
| Resource limit | `RESOURCE_LIMIT` |
| Unsupported capability or record schema | `PLUGIN_INCOMPATIBLE` |
| Worker failure, unspecified or unknown | `PLUGIN_UNHEALTHY` |
| Cancelled or deadline, when the host sent neither | `PLUGIN_UNHEALTHY` |

Three points follow from the transport:

- The worker is the gRPC client, so it cannot send a status. "Typed gRPC
  status if one arrived" in transport §5 can only mean `JobFailed`.
- gRPC reports a lost worker as `Canceled`. Only the host's own cancel
  counts as one, so a crash is never shown as "Import cancelled".
- An exit code counts only if the worker left first, before its final
  result. A worker often exits because the host closed the session.

The choices for invalid record, capability, record
schema and unasked cancel or deadline, and the split of the caller's
deadline at READY, are interpretations of 2026-12-21. The maintainer
[accepted them](../review/signed-documents-and-workers-owner-decisions-2026-12-22.md)
on 2026-12-22.

Still open in G1-6:

- how long a job waits for a worker slot, and a status for the user while it
  waits. The supervisor does not tell its caller that a job is waiting;
- the `STALE_SESSION` code. The caller's cancel cause is kept in the error,
  but nothing sets that cause yet;
- the values that some messages need, such as `{resource}`, `{needed}` and
  `{formats}`. `JobFailed` does not carry them.

### G1-6 bounded retry

A worker that fails to start is replaced once, as plan B.9 allows. No other
failure is retried, and neither is a start that ended because the caller
canceled or its deadline passed. Nothing was sent to a worker that never
reached READY, so the job runs at most once.

Each attempt has its own process, endpoint, credential and handshake time,
and the first worker must be reaped before the second starts. A plugin that
could not be reaped is quarantined instead. The caller's deadline covers
both attempts together. The second attempt's result is reported, unless the
host had no room left for it; then the first failure is. A cancel that
arrives during a failed launch is reported as a cancel.
The retry starts at once: a missing file or a broken runtime will not
recover by waiting, and the caller sees the failure sooner.

### G1-7 worker registry

`internal/interop/registry` decides what each bundled worker may be used
for. The [verified launch](#g1-7-verified-launch) takes a worker from it. No
product code calls either yet.

The host passes in the manifests from its own signed release. The registry
searches no directory. A manifest grants nothing: a worker offers a
capability only if its manifest claims it, the host lists it as tested for
exactly that worker release, operation, direction, format and version family,
and the release's stage turns it on. Writing native `.mpp` is never offered,
even if both sides list it.

The host has one policy for each release: its stage, its limits and what it
passed ([decision](../review/owner-decisions-2026-12-22.md)). A manifest
cannot state any of them. A release without a policy is off.

| Stage | Offers |
|---|---|
| Off, the default | Nothing, so the worker is never started |
| Inspect only | `schedule.inspect`, reading |
| Import | `schedule.inspect` and `schedule.import`, reading |

No stage offers an export or an operation that GoPMgr does not know. An export
needs a new stage. The stage decides what the registry offers. Code that sends
a job must still take the capability from that list. The host's code sets the
stage, and there is no user setting.

| Manifest | Result |
|---|---|
| Unknown manifest schema, or no protocol version, record schema or transport in common with the host, including an empty or reversed version range | The worker is listed as incompatible and offers nothing. Other workers are unaffected |
| Readable, but of a release that is off | The worker is listed as off, even if it is also incompatible, because another version would not help |
| Malformed: an unknown, repeated or missing member, an invalid name, or an ID that another worker has | Loading fails. The release itself is broken |

The rules for protocol and record schema versions are those of the session
handshake, from the same function. The `permissions` of the
[proposed manifest](adr-010-implementation-plan.md#31-minimal-general-registry-schema)
are left out: the host's policy is fixed, so a manifest could only repeat
it. The manifest differs in two more ways, which the maintainer
[accepted](../review/signed-documents-and-workers-owner-decisions-2026-12-22.md).
It is JSON rather than
YAML, because Go's standard library reads it strictly and YAML
would add a parser to the product. Each format lists its version families,
which the proposed manifest did not have.

Where each attribute that [D-02](ADR-010-plugin-architecture.md#d-02--internal-capability-registry-exists-from-the-first-version)
names is handled:

| Attribute | Where |
|---|---|
| Worker ID, version, protocol range, capabilities, transport per platform | This registry |
| Executable location, trusted provenance | [Verified launch](#g1-7-verified-launch) |
| Vendor | Host code, beside the list of the worker's files. No worker is bundled yet, so none is recorded |
| Resource policy | This registry holds the memory and scratch limit of each release, and the supervisor enforces them. The limit on simultaneous workers stays one number for all. No values are set; they come from G2 |
| Lifecycle status | Supervisor |
| Rollout state | The stage of each release, in this registry |

TPT-016 passes at this level. For TPT-015, two test workers with different
IDs and capabilities go from their manifests through this registry and the
verified launch, and each runs a job in the same supervisor. No code in it
knows either worker.

### G1-7 verified launch

A worker starts only from files that match the release. For each worker, host
code supplies a `Bundle`: the release, an absolute directory, the size and
SHA-256 of every file, the program and its fixed arguments. Nothing in it is
read from the manifest or from the worker's directory.

The supervisor checks the directory before every start, also before a retry
and after a wait for a slot. It does so before it creates an endpoint, a
credential or a process. Reading and hashing a trimmed Java runtime of 47 MB
took about 25 ms on an Apple Silicon Mac with its files cached, so no result
is kept.

| What the host finds | Result |
|---|---|
| No directory | `PLUGIN_NOT_INSTALLED` |
| A link or file in place of the directory. In it, a changed, missing, extra or renamed file, an extra directory, or a link, wherever it leads | `PLUGIN_SIGNATURE_INVALID` |
| A file that cannot be read | `INTERNAL`, because the files may be right |
| A worker with a readable manifest whose release is off | `PLUGIN_NOT_AVAILABLE`, before any file is read |
| A worker that the registry calls incompatible, or that offers nothing although its release is on | `PLUGIN_INCOMPATIBLE`, before any file is read |
| Files of another release, a relative directory, or a program that is not listed | `INTERNAL`. The host's own data is wrong |

None of these starts a worker or is retried. The worker gets no variable
from the user's environment, such as `JAVA_TOOL_OPTIONS` or `LD_PRELOAD`.
On Linux the host itself sets one, `LC_ALL=C.UTF-8`
([reason](#g1-8-java-worker-launch)).
TPT-017 says that an injected environment refuses the launch. Plan §3.4 and
ADR10-005 say to strip it, and the host does that, because a user may have
such a variable for another program.

**What this does not protect against.** A program that runs as the same user
can change a file after the check and before the worker opens it. A JVM opens
its files by path, so the host cannot close that gap by holding them open.
The operating system's own signature check is separate and is not tested
here. The version and digest in the worker's hello are its own claim, and the
host does not use them.

**What packaging must do.** No worker is bundled yet. These facts were measured
on macOS, on 2026-12-22 with OpenJDK 27.0.1.1 unless a date is given:

- Signing changes a program's digest. So the worker's files are signed first,
  then listed, then the list is built into GoPMgr, and the app is signed last
  without signing the worker again. Since 2026-12-25 `scripts/wails-build.sh`,
  `scripts/package-macos.sh` and `scripts/package-macos-installer.sh` sign the
  app without `--deep`, which signed programs in `Contents/Helpers` and
  `Contents/MacOS` again and dropped their entitlements. A test puts a signed
  program in `Contents/Helpers`, runs both package scripts with the real
  `codesign` and an ad-hoc signature, and finds it byte for byte the same.
- `codesign` does not look at an unsigned program under `Contents/Resources`:
  signing the app succeeds, and so does `codesign --verify --deep --strict`
  (measured 2026-12-25, macOS 27). In `Contents/Helpers`, `Contents/MacOS` and
  `Contents/Frameworks` signing fails instead. So packaging has to verify each
  worker file's signature itself, or put the worker in one of those places.
- `jlink` puts links in the runtime's `legal` directory. Packaging has to
  replace them with copies and keep every license text.

Still open:

- plan B.9 asks for a security event when files do not match. The failure
  names the first difference, but no product code receives it yet;
- signed installs on each system, which TPT-017 also needs.

### G1-8 Java worker launch

This is the first G1-8 slice. A Java worker starts from its own checked
files: a trimmed Java runtime and its jars. `Bundle.JavaArguments` returns its
fixed arguments. It names no worker, so the supervisor stays neutral. No
product code calls it yet.

| Argument | Without it |
|---|---|
| `-Xmx`, from the host | The heap grows to a share of the machine's memory |
| `-XX:+ExitOnOutOfMemoryError` | Exit code 1, a crash, in place of 3, `RESOURCE_LIMIT` |
| `-XX:-CreateCoredumpOnCrash` | A crash of the runtime aborts and hands a core file to the system. It can hold project data and the launch credential. With the flag the runtime exits with 1, and its crash report stays in scratch, which is deleted |
| `-XX:+DisableAttachMechanism` | A program of the same user can load code with the JDK's own tools. This is no protection from one that uses a debugger |
| `-XX:-UsePerfData`, `-Djava.io.tmpdir=.` | Files outside the scratch directory |
| `-cp` with the full path of each named jar | Java would use the working directory, which the worker can write to |

The host refuses to make the arguments without a heap limit, without a jar,
for a jar that is not in the bundle's list, and for a path that contains the
class path separator (`:` or `;`), because Java would split it there. The heap
limit is the caller's input and must leave room below the worker's memory
limit, which its [release's policy](#g1-7-worker-registry) sets. Nothing
compares the two.

**A user's directory with a name that is not ASCII.** Java on Linux could not
load its jars from one, because the worker had no locale. No Java worker
could have started there. The host now sets `LC_ALL=C.UTF-8` for workers on Linux. macOS does not
need it. On Windows the test uses a name with `ö`, which the system's code
page has. Java's launcher there converts its arguments to that code page, so a
directory with a character outside it is expected to fail. That is not tested,
and packaging has to deal with it.

**How a Java worker ends**, measured on macOS (OpenJDK 27.0.1.1) and Ubuntu
26.04 (Temurin 21.0.12.1) on 2026-12-22, each time without a forced exit:

| Event after READY | Worker's exit code | Failure |
|---|---|---|
| Job completed | 0 | None |
| Heap full | 3 | Exit, which maps to `RESOURCE_LIMIT` |
| Uncaught exception, or a crash of the runtime | 1 | Exit, which maps to `PLUGIN_UNHEALTHY` |
| The caller cancels, or the host sends a cancel command | 21 | Canceled |

In each case the worker first prints a line of project text to both streams,
writes it to a file and, for the exception, puts it in the message. The text
is in no error or log of the host, and the worker's directory is gone
afterwards.

Run `bash scripts/check-interop-java.sh --session` (or `--offline`, which
[repeats the tests without a network](#g1-8-offline-runs)) with the pinned
Temurin 21 and Maven 3.9.11 on PATH. The worker's source is in
`workers/fake-worker/`, which uses the shared code and two test classes of
`workers/contract/`. With `jlink`, the script builds its
directory as a release would lay one out, under a name that is not ASCII. CI runs it on Linux and, over the
[pipe bridge](#g1-8-java-pipe-bridge), on Windows Server. The macOS
results come from a manual run in which OpenJDK 27's `javac --release 21`
took Maven's place, and the wire fixture, which needs JDK 21, did not run.

### G1-8 Java pipe bridge

Netty has no channel for a Windows named pipe. `PipeBridge` in
`workers/contract/` carries one gRPC connection over one pipe. gRPC connects to
an address inside the Java process, and the bridge moves the bytes with
`AsynchronousFileChannel`. Nothing listens outside the process, and there is
no other transport to fall back to. It is shared code for every Java worker,
so it is beside the contract and not in a worker's own directory.

One thread, the bridge's event loop, owns all state, runs gRPC's transport and
gets every completion from the JDK. This is how it meets the
[bridge rules](adr-010-g1-transport-design.md#7-requirements-for-java-pipe-bridges):

| Rule | In the bridge | Check |
|---|---|---|
| BR-1 | The event loop only starts operations. Closing the pipe can wait, so a thread of its own does it | The event loop answers while the host reads nothing |
| BR-2 | One read. The next one starts when gRPC's side has the bytes | The test pipe reports a second operation in flight |
| BR-3 | gRPC's side is paused above 1 MiB of waiting bytes and resumed at 256 KiB | 8 MiB sent to a stalled host: at most 1 MiB and one block wait, and all bytes arrive later |
| BR-4 | A second connection is closed and counted | The first connection still works |
| BR-5 | `close` takes at most 0.6 seconds, below the second that the host waits before it ends a worker. A completion that comes later still releases its buffer | Buffers are released in both cases |
| BR-6, BR-6a | The event loop is the pipe's own executor, so the JDK gives the pipe its own completion port. The loop ends after the last completion | On Windows the worker reports a completion-port thread that is still there. The same check has to find one for a channel without its own executor |
| BR-6b | An exception in any task reaches the thread's handler. Netty alone would only log it. The test worker then exits with its own code | A planted exception fails the bridge check and the real worker |
| BR-7 | Every failed operation, and a write that moves no bytes, is recorded and closes the bridge | Both sides close without a call to `close` |
| BR-7a | An empty buffer is dropped and counted | The test pipe reports an empty write |
| BR-8 | `diagnostics()` returns the counters and the first failure | All of the checks above read it |
| BR-9 | gRPC's end of the connection comes from `channelFactory()`. It fails a write itself once the bridge has stopped | A write before gRPC's side closes, and one after it but before gRPC is told, both fail as on a socket. 30 real workers are canceled while data moves |

When the host closes a pipe, Windows reports a failed read. One failure at the
end of a session is therefore normal, and the supervisor's verdict does not
depend on it. Nothing sends these numbers to the host yet.

The bridge checks run on every system against a test pipe that behaves as the
JDK's does. 28 planted faults each fail one. The [Java worker
tests](#g1-8-java-worker-launch) run over a real pipe in the Windows preview
job, with the pinned Temurin 21 and the trimmed runtime. On
Windows a crashed runtime exits with 1 with or without a dump, so the test does
not prove the core-file argument there. A dump would be in scratch, which is
deleted. That job is a Windows Server machine: it is
no evidence for the desktop editions.

**The rows of [transport design section
8](adr-010-g1-transport-design.md#8-regression-tests-required-before-a-windows-transport-is-finalized).**
The `TestJavaWorker…` tests run where the Java worker check runs: the Windows
preview job, CI on Linux, and by hand on macOS. So do the bridge checks and the Java bootstrap fixture. The other
Go tests run on every system unless the table names one.

| Row | Tests |
|---|---|
| Handshake, duplex | `TestJavaWorkerMovesMoreThanItsHeap`; `TestJavaWorkerLeavesInTimeWhenCanceled` makes 50 new connections (`connect-repeat`). V1 has no `ping` command |
| Backpressure | `TestJavaWorkerMovesMoreThanItsHeap`, `TestJavaWorkerEndsWhileBothSidesWait`; 20 cancels while the host reads nothing and the worker has shown that its writes wait. There gRPC's window is full. Windows only: `TestJavaWorkerLeavesWithAStuckWrite` cancels 20 more while [a write is stuck in the pipe itself](#g1-8-stuck-write) |
| Bridge regressions | The bridge checks above |
| Cancellation latency | The 50 runs of `TestJavaWorkerLeavesInTimeWhenCanceled`. None may need the host to end the worker, which it does after one second (G). The log has p50, p95 and p99 from the cancel to the end of the session, which includes the host's cleanup. On Windows the worker also looks, before each exit, for a completion-port thread that still waits; it would then exit with another code. Other threads are not listed |
| Process tree | `TestJavaWorkerLeavesNoProcess`: the worker's child ends with a worker that crashed and with one that ignored the cancel. `TestWorkerJobEndsWholeTree` (Windows only) |
| Abnormal JVM exit | `TestJavaWorkerOutcomes`, `TestJavaWorkerReportsBrokenRuntime`; in place of `kill`, a crash that the host has to notice and the worker of `TestJavaWorkerLeavesNoProcess` that the host ends |
| Peer identity | `TestJavaWorkerConnectsPastIntruders`: up to 50 connections from a process that is not the worker, here the test itself. The first comes before the worker and uses the stolen credential. The endpoint closes each one before the protocol, and the job completes. The worker can take the one Windows instance from those that still wait, so the test asks for at least 10. The pairing tests are for `npipe-dual`, which G1 does not use |
| Credential protection | `TestJavaWorkerCannotConnectAgain`: ten calls with the used proof, then a second connection. `TestWorkerAdmissionOnGRPCStream` for a missing, malformed or wrong proof, `TestWorkerSessionWaitsForReady` for a worker that sends none. In place of the leak detector, `TestWorkerReceivesOnlyLaunchInputs` (Windows only) checks arguments and variables, and `TestWorkerReceivesNoneOfTheUsersEnvironment` (macOS and Linux) the variables only. No test searches for the credential itself |
| Endpoint squatting | Windows only: `TestPipeRefusesANameInUse`, and `TestPipeTakesNoSecondInstance`, which tries it from another process. On macOS and Linux the socket is in a new private directory with a random name; no test tries to take that name first |
| Resource exhaustion | `TestJavaWorkerSendsTooLargeMessage`, `TestJavaWorkerOutcomes`, `TestJavaWorkerConnectsPastIntruders` |
| Concurrency | `TestJavaWorkersAtOnce`: four transfers of different content that all wait for each other before the first block |
| Bootstrap | `TestSupervisorReportsTypedBootstrapExit`, `TestWorkerSessionClassifiesStartupFailure`, `TestWorkerSessionWaitsForReady` for the handshake limit, `TestLaunchFailureKinds` and `TestJavaWorkerReportsBrokenRuntime` for a missing or broken runtime, and the Java bootstrap fixture |
| Packaging | Every `TestJavaWorker…` test also runs [without a network](#g1-8-offline-runs), on a trimmed runtime that the check builds. The installed release package is open: [blocked](../testing/adr-010-g1-blocked.md) |
| Signed execution, desktop editions | Open: [blocked](../testing/adr-010-g1-blocked.md) |

`TestJavaWorkerOpensNoTCPSocket` looks at the worker's sockets during a
transfer (TPT-020). It first has to find one of its own.

Still open in G1-8, so the Windows transport is not final:

- the offline runs from the installed package;
- the numbers of [section 5](#5-test-plan) on approved hardware. The times
  above are from CI and development machines;
- Windows 11 desktop, and a signed, installed worker.

### G1-8 stuck write

A worker's write can wait in two places. Usually gRPC's flow control holds it
back, and the pipe stays almost empty. If the host stops reading the pipe, the
write is stuck in Windows. The worker then cannot finish it and must still
leave within a second. `TestJavaWorkerLeavesWithAStuckWrite` tries this over a
real pipe:

1. The host stops reading. A layer of the test around the connection does this,
   because gRPC itself always reads on.
2. The worker starts a call with 2 MiB of metadata, which gRPC's flow control
   does not count. The pipe holds 64 KiB.
3. The worker reports a write that has been in the pipe for 200 ms. In a control
   run the host reads on, and there must be no such write.
4. The job is canceled, ten times in each of two ways. When the caller cancels,
   the host closes the pipe. After a cancel command the host's end stays open,
   so the worker closes a pipe that still has its write.

The worker has to exit with 21 by itself. After a cancel command the host ends
it after [one second](#g1-5-unix-process-ownership), which fails the test.
A bridge that had to give up on the write makes the worker exit with 38.

Three faults were planted on macOS, with the bridge over a socket: a host that
reads on, a close that waits for the write, and a cancel command held back
behind it. Each fails the test, so it can fail. Only the Windows preview job
shows that Windows ends the write. macOS and Linux workers do not use the
bridge.

### G1-8 offline runs

`bash scripts/check-interop-java.sh --offline` runs the Java worker tests twice,
with a network and without one. CI uses it on Linux and on Windows Server; on
macOS it is run by hand. The first run stays, because a worker that tries the
network and ignores the failure could pass the second.

| System | Block | Who is behind it | What the block leaves |
|---|---|---|---|
| Linux | A network namespace of its own, made by `bwrap`, which needs no root | Host and worker | A loopback interface of its own |
| macOS | `sandbox-exec` denies IP traffic | Host and worker | Listening on loopback, and name lookups, which a system service makes |
| Windows | Two firewall rules, in and out, for the worker's own `java.exe`. They need an administrator | The worker | Not checked: loopback, and name lookups by a system service |

The worker's own `java` first has to reach a public address, then has to fail
behind the block, and has to reach it again at the end. Otherwise the check
fails. It also fails without the tool for the block: there is no fallback to an
ordinary run.

On macOS and Linux, a planted worker that needs the network passes the first run
and fails the second, and a block that blocks nothing fails the check. On macOS a
missing tool and skipped tests were planted too, and each fails it. On Windows
no fault was planted.

### G1-9 workers disabled

**What "disabled" means today.** GoPMgr has no switch for workers, because
nothing in the app uses them: for macOS, Linux and Windows, none of the app's
packages is one of `internal/interop`. The registry has a stage "off", but only
its own tests read it. So G1-9 ran the ordinary app, which has no worker code in
it. This tests what G1 did change for the app: the versions of the libraries that
both share, and the build.

The built macOS app confirms it: its program contains no text naming an
`internal/interop` package (a search for `internal/db` finds 369), and the bundle
has no `.jar` file or Java runtime. gRPC and protobuf are in it through Apache
Arrow.

A change that connects the app to the supervisor cannot pass unnoticed: it makes
`code-map/package-dependencies.json` stale, and `make verify` fails.

**Results, 2026-12-23, at commit `3dc9d51e`** (workers absent; engine SQLCipher
4.21.0):

| Check | macOS 27 (arm64) | Ubuntu 26.04 (amd64) |
| --- | --- | --- |
| `make verify`: full suite, frontend smoke test | passed | passed |
| `make check-release`: race detector, production build, encrypted database, PDF/A and PAdES checks | every step passed, the last two in a second run | passed |

- On macOS `make check-release` stopped at the PDF/A step, because the worktree
  had no veraPDF 1.30.4. With it in place, `make check-pdfa` and
  `make pades-harness-tests`, the only steps left, passed.
- An earlier attempt at `6cd061e0` passed `make verify` on both and stopped early
  in `make check-release` on both. NVD had changed an advisory's version range
  that day. The cause was not in the workers or in G1; `3dc9d51e` records the new
  review.
- The Windows installer script was not compiled (`GOPMGR_SKIP_NSIS_COMPILE=1`).

**Windows, 2026-12-23, at commit `f510fd2b`** (workers absent; engine SQLCipher
4.22.0; Windows Server 2025, image `windows-2025-vs2026`;
[run 51495369304](https://github.com/draconianneocoder-cpu/GoPMgr/actions/runs/51495369304)):

| Check | Result |
| --- | --- |
| Production build of the app | passed |
| Go tests of the 62 packages that `make test` covers (2 have no tests) | 6,843 tests and subtests passed, none failed, 65 skipped |
| Frontend type checks, tests and smoke test | passed |

The job "Windows test suite" repeats this on every pull request. It runs
`go test` itself, not `make test`: Make's environment wrapper ends before the
tests do on Windows.

What those results leave out:

- **Skipped, with the reason in the log:**
  - 22 need the Java worker, which the Windows preview job runs.
  - 16 use Unix permission bits: 8 only check that a file or folder is private,
    and 8 need one that its own account cannot read or change.
  - 5 use a shell script in place of GnuPG.
  - 6 are for macOS.
  - 3 need a native window (the bridge, file dialog and About tests), so nothing
    has tested the app's own window on Windows.
  - 13 others need Unix file locks, a named pipe in a folder, `/dev/fd`, deleting
    an open file, `..` after a link, a folder name with invalid bytes, a POSIX
    shell, `lp`, a memory reading that GoPMgr does not have on Windows, a GnuPG
    key or a protocol file supplied by hand, or are helpers that another test
    starts.
- **Left out inside tests that pass.** 25 comparisons of a file's Unix mode in
  tests that check more than the mode, and the named pipe in
  `TestCopyTree_SkipsSymlinksAndIrregularFiles`.
- **Not compiled on Windows, so not in the skip count.** 24 tests in files for
  Unix, macOS or Linux only. 13 cover the Unix worker process and socket, which
  have Windows counterparts of their own. The other 11 cover macOS file flags,
  named pipes and device files, reading a folder as a file, and a folder whose
  changes cannot be made durable.

The first run, at `1a422d54`, had 166 failures and one package that did not
compile. One failure was a defect on every platform
([REL-20](../STATUS.md)). The rest were in the tests.

**Not established:**

- **Windows release checks.** `make check-release` (race detector for the whole
  app, PDF/A and PAdES validators, packaging) has not run on Windows, and
  nothing has run on a desktop edition.
- **Workers present but switched off.** The first change that connects the app
  to the supervisor has to repeat G1-9 with the stage set to "off".

## 5. Test plan

**Pyramid.**

- **Unit:** table-driven tests per package. Admission decisions,
  descriptor parsing, exit-code mapping, grace-timer arithmetic and the
  lifecycle transitions.
- **Integration:** real grpc-go against the real Java fake worker, over
  each platform's transport. This is the G0 scenario set, rebuilt on the
  production code, not the spike.
- **System:** the packaged, signed app on owner-provided machines (TPT-002
  signed clause, Windows 11 x64). BLOCKED until resources exist (§7).

**Carried from G0** (design §8; each must pass on the production code):

- handshake, duplex, ping, `connect-repeat` (50 launches, zero failures);
- backpressure, `cancel-backpressure`, bridge self-tests including the B9
  empty-buffer test;
- cancel × 30: p50, p95 and p99 within G, with no escalation;
- the at-exit native-wait check (W2) and the uncaught-exception check
  (B8);
- `tree-kill`, `crash`, `kill`, `oom`;
- `impersonate`, `connect-flood`, `bad-credential`, `replay` × 10, and
  the leak detector with its self-check;
- `squat`, `second-instance`, `oversize`, `concurrent`;
- `bootstrap-*`, `handshake-timeout`, `missing-jvm`;
- offline runs (network namespace, `sandbox-exec`, firewall), each proved
  by NetCheck.

**New in G1:**

| Test | What it proves | ID |
|---|---|---|
| Race detector | The supervisor, ipc and job packages under `-race`, in unit and integration runs, on every platform the race detector supports | — (engineering rule) |
| Grace escalation | A fake worker that ignores cancel is killed at G, reaped within K, and reported `PLUGIN_UNHEALTHY` if not reaped by M; the escalation is counted | TPT-013 |
| Mutual authentication | A server that cannot prove the credential gets no worker action beyond hello | TPT-018 |
| Elevated host (Windows) | An elevated host with a non-elevated intruder, on Windows 11 x64 | TPT-009, TPT-018 |
| Containment wording | No UI or document string calls the worker sandboxed or contained (G1-Q2) | TPT-019 |
| Protocol compatibility | N, N−1 and N+1 golden fixtures; reserved field numbers | TPT-010 |

**Coverage target:** every exported function in `internal/interop/...` is
covered by a unit test. Every admission and lifecycle branch is covered by
a test that would fail if the branch were removed. The existing coverage
ratchet applies.

## 6. Gates per PR

- `go test ./internal/interop/...` and `go test -race` on it;
- `gofmt`, `go vet`, govulncheck;
- the Java fake worker's build and its unit tests;
- the G1 integration suite in CI on Linux x64, Linux arm64, macOS arm64,
  Windows x64 and Windows arm64 runners. These are evidence for the
  hosted images only. Owner-machine rows stay BLOCKED;
- `make license-check`, REUSE, `git diff --check`;
- for G1-9: `make check-release`, `make frontend-smoke` and the full
  existing suite with workers disabled.

## 7. Blocked items and the resources they need

| Item | Needed for | Resource | Status |
|---|---|---|---|
| Windows 11 x64 desktop | Any Windows desktop claim (G1-Q4) | A hosted larger runner with the Windows 11 desktop image, a self-hosted runner, an Azure VM, or an owner device | **BLOCKED** |
| Windows 10 x64 | Not a G1 target since 2026-12-05 ([DEC-CI-PLATFORMS](../review/owner-decisions-2026-12-05.md), superseding decision 5 below) | None | **WITHDRAWN** |
| macOS 27 arm64 | GoPMgr's minimum since 2026-12-08 (macOS 26 from 2026-11, formerly macOS 13 in this row). Non-GUI tests run on hosted macOS 27 (`xcode-27` since 2026-12-22, `macos-26` before), built for the same macOS 27 minimum (a macOS 26 test floor until 2026-12-22), in the existing Assurance job's coverage pass, which since 2026-12-22 runs on `main` after each merge ([decision](../review/macos-check-after-merge-owner-decision-2026-12-22.md); accepted as DEC-CI-PLATFORMS' macOS job, [2026-12-15](../review/owner-decisions-2026-12-15.md)). There is no local macOS 26 host; native qualification runs only on the owner's Mac mini on macOS 27 | Hosted runner for tests; the owner's Mac mini for native checks | Tests: after each merge, when GitHub has a machine; not a required check. Before it, on the local Mac. Native: not started (host available since 2026-12-08) |
| FreeBSD | Planned intended target since [2026-12-15](../review/owner-decisions-2026-12-15.md). G1-3 would need a FreeBSD peer-credential check (`LOCAL_PEERCRED` or `getpeereid`) beside `SO_PEERCRED` and `LOCAL_PEERPID` | No hosted runner; a VM action needs owner approval. Wails v3 and SQLCipher feasibility unchecked | **NOT STARTED**; not a G1 target until decided |
| Developer-ID test signing | Team-ID library validation and notarization behavior | A test signing identity held in a signing service or CI secret store. **No private key in the repository, fixtures, logs or chat** | **BLOCKED** |
| Authenticode test signing | Signed execution on Windows; WDAC behavior | A test signing service and a WDAC test VM | **BLOCKED** |
| Approved hardware profiles (OWN-10) | Final G, K and M; design §4.1 | Owner decision after S0 | **BLOCKED** |
| Production signing and notarization | Release only | Separately authorized credentials | Out of G1 |

## 8. Decisions (answered 2026-10-26)

The maintainer's dispositions are in the
[P04 authorization](../review/ADR-010-G1-P04-authorization-decision.md):

| # | Decision | Disposition |
|---|---|---|
| 1 | P04 slices | **APPROVED**, in order, small PRs |
| 2 | OWN-11 dependencies | **CONDITIONALLY APPROVED**: security, licensing, compatibility and reproducible-build checks; patched x/net and x/text; full graph in `docs/DEPENDENCIES.md` |
| 3 | Windows admission additions | **APPROVED, mandatory** |
| 4 | G, K, M and the 20 % threshold | **PROVISIONALLY APPROVED** for engineering and measurement. Finalized only on representative hardware. An unreaped process stays unhealthy, and M is no OS guarantee. Results over the threshold are investigated |
| 5 | Windows 10 x64 | **RETAINED** in the support target. Its tests stay BLOCKED until run. *Superseded 2026-12-05 by [DEC-CI-PLATFORMS](../review/owner-decisions-2026-12-05.md): no longer a G1 target* |
| 6 | Resources | **PENDING AVAILABILITY**: see the [BLOCKED list](../testing/adr-010-g1-blocked.md) |
| 7 | TPT-002 wording | **APPROVED**: "selected UDS runtime"; no coverage reduced |
| 8 | Replay testing | **APPROVED**: two required tests, TPT-023 and TPT-024 |

The questions as asked:

1. **Authorize slice P04** as planned in §4, in that order.
2. **Approve the OWN-11 dependency slice** per the dependency review.
3. **Approve the two Windows admission additions** in §3: the instance
   limit, and mutual authentication.
4. **Approve the provisional bounds** in design §5.1 (K = 1 s, M = 2 s)
   and the §4.1 performance budgets.
5. **Decide whether Windows 10 x64 stays** in the support matrix.
6. **Choose the resources in §7.** Name which machines and signing
   services the project will provide, or confirm they stay BLOCKED.
7. **TPT-002's wording** names "native Netty runtime". With JDK NIO
   preferred (G1-Q3), propose reading it as "the selected UDS runtime".
   That is an ACR-level wording change, not a weakening: the
   signed-installed-app check still applies in full.
8. **How G1 shows TPT-007 replay on a one-instance pipe.** On the prototype
   a second connection cannot open, so the G0 `replay` scenario cannot
   reach the server's single-use check. It FAILs there, and G0 keeps that
   FAIL. Proposed for G1:
   - test the server's check on a test-only listener that accepts many
     connections;
   - test the production listener for "second connection refused".
   This adds a test layer and drops none.
