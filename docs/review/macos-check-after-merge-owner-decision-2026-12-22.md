<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decision, 2026-12-22: the macOS check runs after the merge

**Status:** decided by the maintainer on 2026-12-22, from rated options.
**Scope:** the CI job "Assurance checks". It changes no other check and
authorizes no release.

| Subject | Decision | Effect |
| --- | --- | --- |
| License check | It moves to Ubuntu, as a job of its own | It still runs on every pull request |
| Coverage check on macOS | It runs on `main` after each merge, not on pull requests | A missing GitHub machine can no longer fail a pull request. A hosted Mac finds a problem only after the merge |
| Before each pull request | `make coverage-ledger-drift` runs on a local Mac, as `AGENTS.md` already requires | This is the only macOS evidence before the merge |

**Reason.** GitHub often has no free macOS Arm64 machine and cancels the job
after 15 minutes without starting it. On 2026-12-22 that ended nine attempts in
a row, the last one on the `xcode-27` image (CI-02 in [STATUS](../STATUS.md)).

**What it changes.** The job was guarded against any condition. It now must
have exactly the condition that runs it on every push. The other guards stay,
and each push to `main` has a run of its own. The decision of 2026-12-09
stands: no paid runner and no Intel runner.

**Options not chosen:** merging on the local results while the check stays red
on pull requests, and rerunning the job until a machine is free.
