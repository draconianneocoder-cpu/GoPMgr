<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decisions, 2026-12-25: a cancel command to a plugin worker

**Status:** decided by the maintainer on 2026-12-25, from rated options.
**Scope:** two readings of the
[G1 transport design, §5.1](../design/adr-010-g1-transport-design.md#51-grace-period-escalation-and-shutdown-bound-g1-q5),
which says that the host closes the connection when it cancels a worker and
that one timer runs from then on. It did not say what holds when the host sends
a cancel command first. These decisions change no time bound and authorize no
release.

| Question | Decision | Effect |
| --- | --- | --- |
| Does the host stay connected after a cancel command? | Yes, for up to the grace period G | The worker can still answer, so the host learns that it canceled. The scratch and memory limits still apply. A worker that has not left by G is ended, as before |
| Does the timer still hold if the job completes in spite of the command? | No, a completed job lifts it | The result stands. A failed job, an earlier end of the session, a broken limit or a second command does not move the deadline |

**Not chosen:** closing the connection at once, which loses the worker's
answer; keeping the timer after a completed job, which can end a worker that has
just delivered its result.

The code has worked this way since pull request 457, so nothing changes in it.
`TestCancelCommandStartsTheGracePeriod` and `TestCancelCommandKeepsOneDeadline`
cover both decisions. No host code sends the command yet.
