<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# ADR-010 G1 worker connection design (transport-neutral)

**Status:** the basis for G1 implementation. Dated 2026-10-25 and
updated 2026-10-26 with:

- the maintainer's answers to Q1–Q5 (§9);
- the [P04 authorization](../review/ADR-010-G1-P04-authorization-decision.md).

Rules 6 and 7 are mandatory. §5.1's bounds are provisional.\
**Authority:**

- the [maintainer's G0 Windows transport decision](../review/ADR-010-G0-windows-transport-decision.md)
  authorizes transport-neutral G1 *design* work;
- the [maintainer's direction on the G1 open questions](../review/ADR-010-G1-open-questions-decision.md)
  answers Q1–Q5 and keeps `npipe-async` as the preferred Windows
  candidate.

**Authorized since 2026-10-26:** G1 slices G1-1 to G1-9 and the OWN-11
dependencies, under conditions (P04-D1, P04-D2).

**Still not authorized:**

- finalizing the Windows transport, which still needs §8 on the claimed
  platforms;
- MPXJ import;
- database migrations;
- release-readiness claims.

**Evidence:** the [G0 Windows transport report](../testing/adr-010-g0-windows-transport-report.md),
the [transport matrix](../interoperability/transport-matrix.md) and the
[G0 evidence report](../testing/adr-010-g0-evidence.md).

## 1. Purpose

G1 builds the registry, supervisor, job lifecycle and generated contract
(plan §3). This design keeps all of that independent of the local IPC that
carries the gRPC connection. The Windows transport can then be finalized,
or changed through an accepted ACR, without touching the code above it.

It specifies one host interface, one worker interface, the lifecycle
around them, and the regression tests a transport must pass before G1 may
ship it. It does **not** pick the Windows transport.

## 2. Fixed constraints

| Source | Constraint |
|---|---|
| OWN-02, D-03 | Native gRPC over HTTP/2, with one generated service contract on every OS |
| OWN-03 | No stdio business protocol and no automatic TCP fallback |
| INT-02 | A one-shot stdin bootstrap carries the endpoint and the credential, never business data |
| D-05 | Private, unpredictable, operation-scoped endpoints, OS peer checks and a single-use credential |
| D-06 | The lifecycle states, bounded resources, and no orphaned process, goroutine or endpoint |
| Decision 2026-10-25 | Windows priority stays as approved:<br>- `npipe-async` is the preferred candidate, conditionally;<br>- `npipe-dual` is a tested alternative;<br>- AF_UNIX is a verified alternative |

## 3. Shape

```text
            Go host                                     Java worker
 ┌───────────────────────────────┐            ┌──────────────────────────────┐
 │ registry ─ supervisor ─ job   │            │ job handlers                 │
 │              │                │            │      │                       │
 │              ▼                │            │      ▼                       │
 │   ipc.Transport / Endpoint    │  local IPC │  WorkerTransport             │
 │   (one per platform, fixed)   │◀══════════▶│  (chosen by the descriptor)  │
 │              │                │  HTTP/2    │      │                       │
 │              ▼                │            │      ▼                       │
 │   grpc.Server (generated)     │            │  ManagedChannel + stubs      │
 └───────────────────────────────┘            └──────────────────────────────┘
          │ stdin: bootstrap (once, ≤ 4 KiB, expires)  ▲
          └────────────────────────────────────────────┘
```

The host owns the endpoint and is the gRPC server. The worker connects as
the client (plan §2.2). Nothing above the `ipc` package knows the
transport's name.

### 3.1 Host interface (illustrative, `internal/interop/ipc`)

```go
// Transport creates endpoints of one kind. A build registers exactly one
// per platform (§4).
type Transport interface {
	ID() string // "uds", "npipe-async", "npipe-dual", "af-unix"
	Listen(scope Scope) (Endpoint, error)
}

// Endpoint is one operation's private IPC endpoint.
type Endpoint interface {
	// Descriptor goes into the bootstrap: transport ID and address only.
	Descriptor() *contractpb.EndpointDescriptor
	// Listener admits only the expected peer, once (§3.3).
	Listener() net.Listener
	// Expect sets the launched child's PID. It is called once, right after
	// the process starts. Until then every connection is refused.
	Expect(pid int) error
	// Close removes the endpoint and any OS object it created. It is
	// idempotent and bounded.
	Close() error
}
```

### 3.2 Worker interface (illustrative)

```java
interface WorkerTransport {
  String id();
  /** Opens the channel within the deadline, or throws; never retries forever. */
  ManagedChannel open(EndpointDescriptor d, Deadline openBy) throws TransportException;
}
```

- **Implementations:** Netty UDS (epoll, kqueue or JDK NIO), the
  overlapped-pipe bridge and the two-connection pipe bridge.
- **Selection:** by the descriptor's transport ID. An unknown ID ends the
  worker with the bootstrap exit code (20).
- **Close:** `shutdownNow()`, then a bounded wait for termination, then the
  transport's own resources (§6).

### 3.3 Admission rules (every transport)

1. **Peer check at accept time.** It runs before any byte reaches HTTP/2.
   The OS-reported peer PID must equal the launched child's.
   - The PID cannot be reused while the check matters: on Unix the child
     stays unreaped; on Windows the host holds its process handle.
   - With `npipe-dual`, *each* half is checked as it is accepted. G0 found
     a pairing listener that checked only after pairing, which let a
     foreign half spoil the worker's pair.
2. **One-shot listener.** Once the worker's connection is admitted (the
   pair, for `npipe-dual`), the endpoint stops accepting and closes the OS
   listener.
   - This matters on Windows: go-winio v0.6.4 creates pipe instances
     without limit (`maxInstances` is `0xffffffff` in `pipe.go`).
   - Closing the listener does not end the admitted connection: grpc-go's
     `Serve` returns, and live connections continue until `Stop`.
3. **Credential proof.** HMAC proof in call metadata, accepted once, checked
   before any handler runs (G0 design, unchanged).
4. **Refusal before `Expect`.** A connection that arrives before the child's
   PID is known is refused. The worker's open retry covers this. The retry
   is bounded (G0: 5 ms rising to 200 ms, 5 s in total).
5. **Pairing deadline (`npipe-dual` only).** A half whose partner does not
   arrive within the deadline is dropped (G0: 3 s). Refusals and timeouts
   are counted and reported.
6. **Instance limit (Windows; mandatory, P04-D3).** The host
   creates the pipe with exactly the instances its transport needs (1 for
   `npipe-async`, 2 for `npipe-dual`), with first-instance creation and
   remote-client rejection.
   - Rule 2 closes the listener only *after* admission. Before that,
     go-winio's unlimited instances and a DACL that grants the user generic
     access let any same-user process add an instance of the name. The
     worker's open may then reach that process.
   - The JDK opens pipes without `SECURITY_SQOS_PRESENT`, so such a server
     could also impersonate the worker at `SecurityImpersonation` level.
   - The G0 `second-instance` scenario tests this. At `d37425a` it FAILs
     with go-winio's listener and PASSes with the one-instance prototype
     `npipe-async-single` on all three Windows runners (G0 report §14.3).
7. **Host proves itself (mandatory, P04-D3).** Before the worker acts on any
   command, the host proves knowledge of the credential to the worker:
   an HMAC over a worker nonce, the operation ID and a host label.
   Today only the worker proves itself. With this rule, a server that is
   not the host learns nothing and can drive nothing.

Rules 6 and 7 add to the accepted design and remove nothing. The
maintainer made both mandatory (P04-D3).

- A worker-to-host authentication that succeeds over an unauthenticated
  host-to-worker channel is not accepted.
- **Why a production listener refuses before the protocol layer** (P04-D8):
  - rule 6 leaves exactly one pipe instance, and the host holds it, so a
    second client cannot connect at all;
  - rule 1 refuses a foreign peer at accept time, before any byte reaches
    HTTP/2.
- So a second client cannot reach the server's single-use proof check
  (rule 3) through the production listener. The admitted worker can, with
  another call on its own connection, and G1 tests that. A replay by another
  client is tested separately on a test-only listener that admits many connections (TPT-024). The refusal itself is
  tested on the production listener (TPT-023).

## 4. Transport selection

- **One transport per platform per release,** fixed in the build and
  listed in the release notes. The supervisor never tries a second
  transport at run time.
- **Failure is typed.** A transport that fails to start is
  `PLUGIN_START_FAILED` (one bounded retry, plan B.9). A platform with no
  accepted transport is `TRANSPORT_UNAVAILABLE`. GoPMgr's other features
  are unaffected.
- **No fallback (G1-Q1, APPROVED).** Each platform and release uses
  exactly one explicitly selected, validated transport. There is no silent
  fallback to another native transport, to loopback TCP, or to a stdio
  business protocol. A fallback would double the security surface on every
  machine, hide real failures, and make support reports depend on which
  path happened to run.
- **Changing a transport** needs an evidence-backed decision by the
  maintainer: the §8 tests on the new transport, and an ACR when the change
  departs from OWN-02's order.

| Platform | Approved order (unchanged) | G1 status |
|---|---|---|
| Linux x64 | UDS | **JDK NIO preferred** (G1-Q3). Final selection after the §4.1 comparison with Netty epoll |
| macOS arm64 | UDS | **JDK NIO preferred** (G1-Q3). Final selection after the §4.1 comparison with Netty kqueue. NIO extracts no native library, so nothing extra to sign or notarize (dependency report §2.1) |
| Windows x64 | 1. named pipe; 2. AF_UNIX | **`npipe-async` preferred**, conditionally (retained 2026-10-26). `npipe-dual` and AF_UNIX are evaluated alternatives, never automatic fallbacks. Not final until §8's tests pass on the platforms the release claims |

These are the platforms `docs/INSTALL.md` advertises. Linux arm64 and
Windows arm64 are tested in G0 but not advertised; macOS on Intel is
neither (dropped from G0 on 2026-10-26).

### 4.1 Final selection on Linux and macOS (G1-Q3)

JDK NIO is the approved direction because it removes native-library
packaging, signing and maintenance. Final selection needs evidence on the
approved hardware profiles (OWN-10) that NIO is equivalent to Netty
epoll/kqueue on three counts:

| Count | Evidence required | G0 status (hosted runners) |
|---|---|---|
| Correctness | Every §8 row passes with each implementation, on the jlink image, offline | Both pass every G0 scenario on Linux x64, Linux arm64 and macOS arm64 |
| Security | Same admission rules (§3.3) and peer checks. The host owns the socket and checks the peer, so the Java side changes only how it connects. NIO removes one surface: native transports extract a `.so` or `.dylib` to a temporary directory and load it | Admission scenarios pass on both. At `3cf2aa0`, both pass on a jlink image ad-hoc signed with the hardened runtime and only `allow-jit`, on macOS 14 and 15. An ad-hoc signature has no Team ID, so Team-ID library validation stays **BLOCKED** on a test Developer ID |
| Performance | Within the budgets below on each profile | See the G0 report §9 and §10 |

**"Acceptable performance" budgets** (provisionally approved, P04-D4; a
result over a budget is investigated, never waived):

- cancel → exit p99 within G (§5);
- handshake p99 within the handshake deadline;
- duplex throughput and ping RTT p95 no worse than 20 % of the native
  transport's, on the same profile;
- worker RSS within the D-06 memory policy.

At `473708f` on hosted runners, NIO meets these with one exception:

- Duplex: Linux x64 118 against 125 MiB/s; macOS arm64 129 against
  119 MiB/s.
- The exception is macOS arm64 ping RTT p95: 649 against 436 µs, 49 %
  worse. The p50 values are equal (307 against 316 µs).

The comparison across rounds is in the G0 report §9.1. Hosted runners are
not the approved profiles, so final selection stays **BLOCKED** until
OWN-10 names them.

## 5. Lifecycle

The D-06 states, with the transport events that move between them:

| From → to | Event | Bound (proposed) |
|---|---|---|
| VERIFIED → STARTING | The supervisor creates the endpoint, then starts the process (Windows: suspended → Job Object → resume) | Fails closed if the tree cannot be owned |
| STARTING → CONNECTING | `Expect(pid)`, then the bootstrap is written and stdin closed | Bootstrap expires after 60 s (G0) |
| CONNECTING → AUTHENTICATED | Peer check, then credential proof | Handshake deadline, set from G0 cold-start p95 plus margin (G0 Windows p95 ≈ 1 s) |
| AUTHENTICATED → READY | Capabilities exchanged and the host receives [`WorkerHealth(READY)`](adr-010-g1-implementation-plan.md#g1-host-proof-wire-format) on the admitted stream after worker verification of the host proof and negotiated versions | Handshake deadline |
| RUNNING → DRAINING | Host cancel, user cancel, deadline or stale session | — |
| DRAINING → EXITED | Worker exits by itself | Grace period G (below) |
| DRAINING → EXITED (forced) | G expires: kill the whole tree, then reap | Kill-to-reap bound (G0: within 5 s) |
| any → EXITED | Process exits on its own (crash, OOM) | The host waits on the process handle or `wait`; no polling |

**Cancellation is deterministic:**

1. The host closes the connection. It may send a cancel command first.
2. The worker sees the command, or `UNAVAILABLE`, and exits with code 21.
   *Corrected 2026-12-22: G0 reset the stream and expected `CANCELLED`. The
   G1 host closes the connection, which a Java worker sees as `UNAVAILABLE`.
   The maintainer [confirmed this](../review/signed-documents-and-workers-owner-decisions-2026-12-22.md).
   The command stays optional. No host code sends one yet.*
3. The host waits at most G on the process itself, using a timer and the
   process wait, never a sleep loop.
4. When G expires, it ends the tree.
5. Then it reaps the process, closes the endpoint and removes scratch
   files.

There is one escalation step, with no retries and no open-ended waits. The
spike's 15 s grace is a test bound, not a proposal.

*Exception approved 2026-12-24: if another program still holds a file in the
scratch directory, the host keeps trying to delete it. This does not delay the
job past M, and the plugin stays quarantined until the directory is gone
([decision](../review/audit-owner-decisions-2026-12-24.md#1-scratch-directory-retry)).*

*Decided 2026-12-25: if the host sends a cancel command first, G starts with the
command and the host stays connected until the worker leaves or G ends. A job
that completes in spite of the command lifts the deadline
([decision](../review/worker-cancel-owner-decisions-2026-12-25.md)).*

### 5.1 Grace period, escalation and shutdown bound (G1-Q5)

The maintainer approved a bounded grace period with a provisional minimum
of 1 s. The final value comes from representative p99 measurements on the
approved hardware.

| Bound | Rule | Provisional value | Status |
|---|---|---|---|
| G, grace period | max(1 s, 4 × worst p99 cancel → exit) | 1 s. The worst G0 p99 so far is 117 ms (macOS 15, NIO, signed jlink image, `3cf2aa0`); 4 × that is under 1 s | Minimum approved. Final value **BLOCKED** on OWN-10 profiles |
| K, kill → reap | max(1 s, 4 × worst p99 kill → reap) | 1 s. G0 measured 7–16 ms on every runner | **Provisionally approved** (P04-D4). Final value **BLOCKED** on OWN-10 profiles |
| M, maximum shutdown | G + K | 2 s | **Provisionally approved** (P04-D4). It bounds how long GoPMgr waits, not when the OS ends the process |

**Escalation policy** (approved for engineering, P04-D4). One timer per worker, started at
cancellation; no retries, except to
[delete scratch files](../review/audit-owner-decisions-2026-12-24.md#1-scratch-directory-retry):

1. **t = 0.** The host closes the connection, and the worker enters
   DRAINING.
2. **Exit before G.** This is the normal end. The supervisor records the
   cancel → exit latency.
3. **At G.** The supervisor ends the owned tree: `TerminateJobObject` on
   Windows, `kill(-pgid, SIGKILL)` on Unix. It records a
   `shutdown_escalated` diagnostic with the session's counters.
4. **Reap within K.** The supervisor waits on the process handle, or
   `wait`, never a sleep loop. It then closes the endpoint and removes
   scratch files.
5. **Not reaped by M.** The supervisor fails closed. It reports
   `PLUGIN_UNHEALTHY` and refuses new launches of that plugin until the
   process is reaped. The supervisor keeps waiting for the reap; it owns
   that wait, and the wait ends when the process does. On Windows the job
   handle stays open, so kill-on-close still ends the tree when GoPMgr
   exits.

**When GoPMgr quits,** every running worker gets this sequence at once, so
GoPMgr stops waiting after M.

- M is **not** a guarantee that the operating system has ended the
  process.
- A worker not reaped by M is reported as unhealthy, and that is recorded
  in diagnostics.
- On Windows, closing the job handle still ends the tree when GoPMgr
  exits.

**No hidden slowness:**

- G changes only through a recorded decision that cites p99 on the approved
  profiles.
- An escalation in the §8 cancel test fails the test. Raising G to make it
  pass is not allowed.
- In production, escalations and both latencies go into diagnostics, so a
  slow worker is visible rather than waited out.

**Exit codes** (worker contract):

| Code | Meaning | Host code (plan B.9) |
|---|---|---|
| 0 | Done | — |
| 20 | Bootstrap refused (malformed, wrong version, unknown transport) | `PLUGIN_START_FAILED` |
| 21 | Cancelled | `USER_CANCELLED` or the cancelling cause |
| 22 | Request rejected | `INTERNAL` with an error ID, unless a typed status says more |
| 23 | Worker error | Typed gRPC status if one arrived; otherwise `PLUGIN_UNHEALTHY` |
| 24 | Bootstrap expired | `PLUGIN_START_FAILED` |
| 3 | JVM out of memory (`-XX:+ExitOnOutOfMemoryError`) | `RESOURCE_LIMIT` (memory) |
| other, or killed | Crash or forced exit | `PLUGIN_UNHEALTHY` |

Codes 20 and 24 belong to the bootstrap only until the host confirms READY.
After that, the host does not report them as `PLUGIN_START_FAILED`.

Two [maintainer decisions of 2026-12-21](../review/owner-decisions-2026-12-21.md) complete
this table. It applies only after READY: a worker that ends by itself before
READY is `PLUGIN_START_FAILED`, whatever its code. A worker that has sent its
final result keeps the stream open until the host closes it, then exits.
Which failure wins when several apply, and what "typed gRPC status" means
here, is in the [G1 plan](adr-010-g1-implementation-plan.md#g1-6-failure-codes).

## 6. Process tree and resources

**Windows:**

- The worker starts suspended, joins a Job Object with kill-on-close, and
  then resumes. If the assignment fails, the launch fails.
- G1 should evaluate assigning the job at creation through a
  process-thread attribute list. That would remove the suspend-and-resume
  step and the thread snapshot the spike uses to resume. Check what the Go
  version in use supports before relying on it. *Evaluated 2026-12-21: Go
  1.27.5 does not support it, so G1-5 keeps the suspended sequence
  ([record](adr-010-g1-implementation-plan.md#g1-5-windows-process-ownership)).*
- The job carries a memory limit
  ([behavior](adr-010-g1-implementation-plan.md#g1-5-memory-limit)). It can
  also carry an active-process limit, a candidate for D-06 resource policy.
  Their numbers come from G2 measurement.

**Unix (G1-Q2, CONDITIONALLY APPROVED):**

- For the **trusted bundled worker**, G1 uses a process group and
  deterministic termination. The worker leads its own group, and the host
  ends the tree with `kill(-pgid, SIGKILL)`.
- **Documented residual:** a descendant that calls `setsid` leaves the
  group, so the group kill misses it. The bundled worker starts no children
  in normal operation, so any child means the worker is misbehaving.
- **No containment claim.** G1 documentation, release notes and UI must not
  describe this as process containment or sandboxing.
- **Later security work** evaluates Linux cgroup v2 confinement and other
  OS controls, for example making the host a child subreaper.
- **Third-party workers** must pass their own sandbox and containment
  gates before release. This decision does not cover them.

**JVM flags** ([built and tested](adr-010-g1-implementation-plan.md#g1-8-java-worker-launch)
on macOS, Linux and Windows Server; on Windows the test does not prove the
core-file flag):

- `-XX:+DisableAttachMechanism`;
- `-XX:+ExitOnOutOfMemoryError`;
- an explicit `-Xmx` from the host, below the memory limit of the
  [release's policy](adr-010-g1-implementation-plan.md#g1-7-worker-registry);
- `-Djava.io.tmpdir=.`, because a JVM ignores the working directory for
  temporary files, and `-XX:-UsePerfData`, because its performance file goes
  to the system's temporary directory. Without both, files escape the
  [scratch limit](adr-010-g1-implementation-plan.md#g1-5-scratch-limit);
- `-XX:-CreateCoredumpOnCrash`, added 2026-12-22, because a core file can hold
  project data and the launch credential;
- no inherited `JAVA_TOOL_OPTIONS`, `_JAVA_OPTIONS` or `CLASSPATH`.

**Per-connection limits.** These are G0 candidates; G2 measurement sets the
final values:

| Limit | G0 value |
|---|---|
| Message size | 4 MiB, enforced: G0 `oversize` gets `RESOURCE_EXHAUSTED` |
| Bootstrap | 4 KiB, 60 s expiry |
| Captured stdout and stderr | 64 KiB each, not persisted |
| Connections | One admitted connection; for `npipe-dual`, one pair |
| Streams | A low concurrent-stream limit on the server, sized for one `Connect` stream plus control calls |

## 7. Requirements for Java pipe bridges

These rules come from the G0 bridge review, except BR-9. They apply to any transport
that bridges an OS handle into gRPC through an in-JVM channel.

| ID | Requirement | Why (G0) |
|---|---|---|
| BR-1 | Nothing blocks the Netty event loop: no blocking `put`, no `Future.get()`, no sleep | B1, B2, B5 |
| BR-2 | At most one read in flight; issue the next read only when gRPC has taken the last one | Bounded memory toward gRPC |
| BR-3 | Bounded write queue with high and low water marks that toggle `autoRead`. `LocalChannel` gives no write backpressure, so the bound must be explicit; HTTP/2 flow control then holds the sender | B1 |
| BR-4 | One gRPC connection per pipe; refuse a second at once | B4 |
| BR-5 | `close()` is idempotent and bounded. It releases every buffer, including one whose I/O completes after close. A completion that arrives after the event loop has stopped runs its cleanup inline | B3, B5 |
| BR-6 | **Each `AsynchronousFileChannel` gets its own executor, shut down with the channel.** The JDK's default completion-port thread waits in native code forever. HotSpot's `VM_Exit` then waits up to 30 × 10 ms for it, which is the ≈ 480 ms Windows exit delay | W2 root cause |
| BR-6a | Shut that executor down **only after every issued operation has delivered its completion.** Use a bounded wait woken by the last completion. The JDK hands aborted operations' failures to the executor from its completion-port thread, possibly after `close()` returns. A shut-down executor makes that thread die with `ShutdownChannelGroupException`, and the operation's handler never runs | B8 (found in G0 on Windows) |
| BR-6b | Any uncaught exception on any worker thread fails the test run, even if the session succeeded | B8 was visible only on stderr |
| BR-7 | No swallowed errors: every I/O failure closes the bridge and is counted | B6 |
| BR-7a | Never issue a zero-length pipe write; drop empty buffers. grpc-netty writes an empty buffer when a client transport starts. `LocalChannel` merges it into the next buffer only when both are queued. Read alone, it reached the overlapped channel, which completes a zero-length write with 0 bytes, and the bridge then closed the connection | B9 (found in G0 on Windows; intermittent, 1–3 of 10 second connections) |
| BR-8 | The bridge exposes counters (refused children, autoRead toggles, peak queued bytes, late completions, forced pool shutdowns, dropped empty buffers) and the exception behind any I/O failure, for the supervisor's diagnostics | Evidence for §8; B9 was found from the recorded exception |
| BR-9 | After the bridge has stopped, what gRPC still writes fails with an `IOException` that is not a `ClosedChannelException`. gRPC then reports `UNAVAILABLE`, as it does for a socket | Found in G1 on 2026-12-23: 8 of 30 canceled Windows workers took a host that had left for a defect. The same failure on macOS showed `UNKNOWN` |

**How the G1 bridge meets BR-6 and BR-6a** (2026-12-23): the channel's own
executor is the bridge's event loop, not a second thread. The reason for BR-6
still holds: a channel that is opened with any executor gets a completion port
of its own, and that port's thread ends with the channel. The loop stops only
after every operation has completed, within a bounded wait, and a completion
that comes later still runs. See the
[implementation plan](adr-010-g1-implementation-plan.md#g1-8-java-pipe-bridge).

**Note on blocking pipes:** a synchronous Windows `ReadFile` is not
cancelled by closing the handle from another thread. A blocking bridge
(`npipe-dual`) therefore depends on the far end closing to free its
reader. The host's tree kill guarantees that ending.

## 8. Regression tests required before a Windows transport is finalized

The maintainer's decision requires documented fixes *and* passing
regression tests. A transport is finalized for a platform only when every
row passes on that platform, on the production implementation, not the
spike.

| Area | Test (G0 scenario or new) | Test IDs |
|---|---|---|
| Handshake, duplex, ping | `handshake`, `duplex`, `connect-repeat` (50 fresh connections, zero failures) | TPT-003, TPT-004, TPT-012 |
| Backpressure | `backpressure`, `cancel-backpressure`, `bridge-selftest` | TPT-012 |
| Bridge regressions | The `bridge-selftest` empty-buffer test (B9); the stderr uncaught-exception check (B8); the at-exit native-wait check and the `npipe-async-default` control (W2) | TPT-012, TPT-013 |
| Cancellation latency | `cancel`, at least 30 runs, with p50/p95/p99 within the G budget and no escalation (§5.1). The at-exit thread list must name no thread blocked in a native wait. The list samples stack tops, so a thread caught for an instant in a native intrinsic (an `Unsafe` CAS) can appear; G0 saw that once in about 40 Linux runs, with no exit delay | TPT-012, TPT-013 |
| Process tree | `tree-kill`, `crash` (a grandchild must not survive) | TPT-013, TPT-014 |
| Abnormal JVM exit | `kill`, `crash`, `oom` | TPT-013, TPT-014 |
| Peer identity | `impersonate`, `connect-flood`, pairing unit tests | TPT-018 |
| Credential protection | `bad-credential`, `replay`, leak detector with self-check | TPT-007, TPT-020 |
| Endpoint squatting | `squat`, `second-instance` (rule 6) | TPT-008, TPT-009 |
| Resource exhaustion | `oversize`, `oom`, `connect-flood` | TPT-013 |
| Concurrency | `concurrent` (four sessions) | TPT-012, TPT-018 |
| Bootstrap | `bootstrap-*`, `handshake-timeout`, `missing-jvm` | TPT-022, TPT-014 |
| Packaging | All of the above on the release's jlink image, offline | Plan §2.2 |
| Signed execution | All of the above from the signed, installed app. Development uses controlled test-signing. Production signing and notarization need separately authorized credentials (G1-Q4) | TPT-002 (signed-app clause) |
| Platform coverage (G1-Q4, P04-D5) | Windows 11 x64 desktop, required before any broad Windows desktop claim. Windows 10 x64 is no G1 target since 2026-12-05 ([DEC-CI-PLATFORMS](../review/owner-decisions-2026-12-05.md), which supersedes P04-D5). Windows 11 arm64 wherever arm64 is advertised (it is not today). Unavailable coverage is reported BLOCKED; no supported platform is dropped silently | TPT-003, TPT-004 |

The G1 status of each row is in the
[implementation plan](adr-010-g1-implementation-plan.md#g1-8-java-pipe-bridge).
The results of the spike are in the [G0 Windows transport report](../testing/adr-010-g0-windows-transport-report.md).
Every unrun row is BLOCKED.

## 9. Maintainer decisions on the open questions (2026-10-26)

Recorded in [ADR-010-G1-open-questions-decision.md](../review/ADR-010-G1-open-questions-decision.md).

| # | Question | Decision | Applied in |
|---|---|---|---|
| Q1 | May the supervisor fall back from one native transport to another at run time? | **APPROVED:** no. Exactly one explicitly selected, validated transport per platform and release. No fallback to another native transport, loopback TCP or stdio | §4 |
| Q2 | Is the Unix `setsid` escape an accepted residual for G1? | **CONDITIONALLY APPROVED** for the trusted bundled worker, with no containment claim. cgroup v2 and stronger controls in later security work. Third-party workers need their own gates | §6 |
| Q3 | Netty native (epoll, kqueue) or JDK NIO on Linux and macOS? | **APPROVED DIRECTION:** prefer JDK NIO. Final selection after a correctness, security and performance comparison on target hardware | §4, §4.1 |
| Q4 | Which machines and signing identities serve as validation profiles? | **APPROVED TEST POLICY; RESOURCES PENDING.** Windows 11 x64 desktop required; Windows 10 x64 while supported (*superseded 2026-12-05 by [DEC-CI-PLATFORMS](../review/owner-decisions-2026-12-05.md): no longer a G1 target*); Windows 11 arm64 where advertised. Missing coverage is BLOCKED. Controlled test-signing for development | §8 |
| Q5 | Grace period G before the tree kill? | **APPROVED DIRECTION:** bounded, provisional minimum 1 s, final value from p99 on approved hardware, with an escalation policy and a maximum shutdown bound | §5.1 |

**Answered on 2026-10-26** ([P04 authorization](../review/ADR-010-G1-P04-authorization-decision.md)):

- K and M, and the §4.1 budgets: provisionally approved;
- Windows 10 x64: retained (*superseded 2026-12-05 by [DEC-CI-PLATFORMS](../review/owner-decisions-2026-12-05.md)*);
- P04 and OWN-11: approved, with conditions;
- rules 6 and 7: mandatory.

**Still open:**

- the approved hardware profiles (OWN-10), which fix G, K and the §4.1
  comparison;
- the validation machines and signing services
  ([BLOCKED list](../testing/adr-010-g1-blocked.md)).

## 10. What stays out of G1

- No new transport beyond those evaluated in G0.
- No run-time fallback between transports (G1-Q1).
- No TCP, and no stdio business protocol.
- No change to the Windows priority.
- No production dependency without its OWN-11 slice and a
  `docs/DEPENDENCIES.md` record.
