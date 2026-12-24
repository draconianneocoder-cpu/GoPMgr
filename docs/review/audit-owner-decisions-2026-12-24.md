<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decisions, 2026-12-24: worker cleanup, damaged data and Six Sigma

**Status:** decided by the maintainer on 2026-12-24, from rated options.
**Scope:** four questions that the review of the 2026-12-23 code audit left
open. Each needed a decision because the fix changes an accepted design or
what users see.

| Question | Decision |
| --- | --- |
| [1. Retrying to delete a worker's scratch directory](#1-scratch-directory-retry) | Approved as an exception to "no retries" |
| [2. A chart or document with damaged data](#2-damaged-charts-and-documents) | Show an error and block saving |
| [3. The SIPOC readiness check](#3-sipoc-readiness) | Require an element in every category |
| [4. Unsaved Six Sigma text](#4-unsaved-six-sigma-text) | Ask, as the rest of the app does |

## 1. Scratch directory retry

The [G1 transport design](../design/adr-010-g1-transport-design.md#5-lifecycle)
allows no retries and no open-ended waits when a worker ends. The supervisor
does retry one step: if another program still holds a file in the worker's
scratch directory, it tries to delete the directory again every 250 ms until
it is gone.

**Decision:** this retry is an approved exception, on these conditions, which
the code already meets:

- It starts only after the worker's process has ended, and it does nothing but
  delete the directory that the host made for that worker.
- It does not delay the job's result past the shutdown bound M, or by more than
  125 ms if the worker itself ended late.
- The plugin stays quarantined, with its slot taken, until the directory is
  gone, so no other worker of that plugin starts until then.

`TestScratchThatCannotBeDeletedKeepsTheSlot` covers the retry and the
quarantine. Ending and reaping a worker stay without retries. If GoPMgr quits first, the directory stays on the disk; nothing
removes it later yet.

## 2. Damaged charts and documents

An editor that could not read the stored data showed a blank form, and the next
save, timed or typed, replaced what was left.

**Decision:** the editor says that the data is damaged and offers nothing to
edit, save or export. This also ends the WBS editor's recovery, which replaced
damaged data with a blank chart as soon as it opened. To get the content back,
the user restores a backup.

## 3. SIPOC readiness

The Define check asks for an element in each SIPOC category, but it counted
elements, so five suppliers passed.

**Decision:** each of supplier, input, process, output and customer needs at
least one element. Some projects that passed before no longer do. An element
without a description still counts.

## 4. Unsaved Six Sigma text

Leaving a Six Sigma project, or advancing its phase, dropped unsaved text
without asking.

| Option | Outcome |
| --- | --- |
| Ask to save or discard, as the rest of the app does | **Chosen** |
| Save on a timer | Not chosen |

The numbers entered in the Measure phase and for a Pareto chart are never
stored, so the prompt does not cover them.
