<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decisions, 2026-12-25: new projects, sign-in and Mac signing

**Status:** decided by the maintainer on 2026-12-25. The maintainer chose each
answer from rated options.
**Scope:** the first two follow from the
[macOS 27 window check](../testing/macos-27-window-check-2026-12-24.md). The
third orders the open ADR-010 G1 work. None of them authorizes a release, a
signing identity or G2 work.

| Subject | Decision | Effect |
| --- | --- | --- |
| Time zone of a new project | The computer's time zone, when GoPMgr offers it | Each time zone belongs to one country's calendar, so the calendar follows the zone: a computer set to Paris starts with the French holidays. Otherwise a project starts with the United States and America/New_York, as before. The user can change both. Existing projects keep what they have |
| Capital letters in usernames | They still count | A failed sign-in says so, in the same words for every failure, so it does not tell whether the name exists |
| Next G1 task | How the Mac app is signed | The packaging scripts sign with `codesign --deep --force`, which can sign a program inside the app again and so change it |

**Not chosen:** asking for a time zone every time, or keeping New York; ignoring
capitals in usernames, or leaving the message as it was; running the release
checks on Windows, or a time limit after a cancel command, as the next G1 task.
The last two stay open.
