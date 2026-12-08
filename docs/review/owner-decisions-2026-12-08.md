<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decisions, 2026-12-08: two escrow defects

**Status:** decided by the maintainer on 2026-12-08; implemented the same day.
**How:** the maintainer chose one option for each defect from rated options.
**Repository state when decided:** `main` at `c6e9da14`.
**Context:** two defects found while testing the escrow error paths (PR 327).
This note records a change to the succession behavior of
[ADR-005](../design/ADR-005-super-administrator-and-succession.md). It does not
edit that record's decided text.

## Decisions

| Defect | Chosen option | Behavior now |
| --- | --- | --- |
| ESC-01: a pin of a nonexistent escrow key stopped the first administrator key being made, and only a log line said so | Record the refusal durably | The account history gets one `escrow_key_mismatch` event naming it, from sign-in, first-account creation or claiming the administrator role. Sign-in still succeeds. The pin is neither deleted nor repaired |
| ESC-02: a key replacement skipped a standby with no personal key, reported success and recorded nothing | Refuse the replacement | A replacement that is to keep such a standby fails, names them and changes nothing. The super administrator has them sign in once, or changes the standby |

## Limits

- ESC-01 is recorded once per account name (again only after that name is
  deleted). If the pin were cleared, a key made, and the database tampered with
  the same way again, no second event would be written.
- ESC-02 covers a replacement that names the standby to keep. A replacement
  that does not keep them, and the automatic replacements after a takeover or a
  removed key holder, give the standby no new key, as before.
