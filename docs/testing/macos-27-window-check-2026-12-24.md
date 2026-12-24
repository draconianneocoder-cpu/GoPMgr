<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# macOS 27 window check, 2026-12-24

The app had been built and opened on macOS 27, but nobody had looked at what
its window shows. This check did. The screens work. It also found three
defects, which are fixed, and two points that are still open.

This is not a release check: no `.dmg`, no installed copy and no signed
release was tested.

## What was tested

| | |
| --- | --- |
| Host | Mac mini, arm64, macOS 27.3.1 (26C91) |
| First pass | `make build` of `main` at `fbd5a4f4` |
| Second pass, with the fixes | `make build` of `c5768bb51889a369cd5ae9581666801c2bf418c9`; executable SHA-256 `9ed7c5a12316d570ab3b134cd718cb7c7ca2b835ddc9b30a9fb68ae299043d26` |
| Bundle | `LSMinimumSystemVersion` 27.0.0; executable minos 27.0, sdk 27.3; `codesign --verify --deep --strict` passes (ad-hoc signature) |
| Data | throwaway accounts and projects, started with `scripts/launch-isolated-native.sh`, which blocks the real data folders |

The window was driven with real clicks and key presses sent to the app in the
background.

## First pass

These screens drew correctly: sign in, create account, recovery codes, reset
password, Portfolio, the four new-project steps, dashboard, Pareto chart
editor, the Six Sigma suite and its Define phase, App Settings (dark and
light), Help and Admin.

These actions worked:

- The first account was created. The Save panel stored its recovery codes in a
  file only its owner can read, and the app showed where.
- A Pareto chart saved itself, and leaving with an unsaved row asked first.
- Unsaved Six Sigma text was asked about on leaving the project, on closing
  the window, on advancing the phase and on quitting. After "Save and
  continue" and a restart, the text was there.

## What it found

**macOS changed exact text (REL-40).** When the cursor leaves a text box,
macOS corrects what was typed. The username `screencheck` became
`Screencheck`, and sign-in then failed, because usernames are case-sensitive.
A password changed the same way while it was shown. With both password boxes of
a new account shown, both could change alike and still match.

**The app showed internal names (REL-41)**, such as `six_sigma`.

**A Six Sigma badge said "Completed" too early (REL-39)**, already merged in
pull request 445.

Still open:

- A new project starts with the time zone America/New_York, not the computer's
  own. Which it should be is a product decision.
- A page once opened scrolled down, where the page before it had been. Seen
  once and not reproduced.

## Second pass

Display name still allows correction, so it was used as the control: the same
word, typed the same way, at the start and again after the other boxes.

| Box | Typed | After leaving it |
| --- | --- | --- |
| Display name (control), before the others | `screencheck` | `Screencheck` |
| Create account: Username | `screencheck` | unchanged |
| Create account: Password, shown | `screencheck` | unchanged |
| Create account: Confirm password, shown | `screencheck` | unchanged |
| Display name (control), after the others | `screencheck` | `Screencheck` |
| Create account: Password, shown | `a--b "c"` | unchanged |
| Display name (control) | `a--b "c"` | `a—b "c"` |
| Reset password: Username, Recovery code (left with Tab) | `screencheck` | unchanged |
| Sign in: Username; Password, shown | `screencheck` | unchanged |

All boxes were left with a click unless the table says otherwise. The last two
rows come from a second start of the same build, without a control of their
own. The sign-in boxes are the ones that changed in the first pass.

The new account was stored as `screencheck`. macOS left the quotation marks
alone in the control too, so this says nothing about quotation marks.

An older account signed in with its username as typed. The project header read
"Initiation · Six Sigma". The charter that had said "Completed" with only a problem
statement now said "In progress"; its business case had been added since.

## Not tested

- The other boxes changed for REL-40: the App Settings password form, Admin, the
  first sign-in form, the names of stakeholders and resources, and the signing
  settings. Component tests cover them, and they use the same three attributes
  as the boxes above. The stakeholder name was changed after this check.
- The names shown in the new-project steps. Component tests cover them.
- Saving recovery codes as a PDF, and the messages for damaged data (REL-35).
- The app on Linux or Windows.
