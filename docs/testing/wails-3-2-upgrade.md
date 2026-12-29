<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Wails 3.2.0 upgrade evidence (2026-12-28)

GoPMgr moved from Wails 3.1.0 to 3.2.0 (released 2026-12-23), at the owner's
request. The Go module, the `wails3` program and the `@wailsio/runtime` npm
package move together. The generated bindings are identical. No GoPMgr source
code changed; three comments that name the version did.

## Changes in Wails that reach GoPMgr

| Change | Effect on GoPMgr |
|---|---|
| Quitting now closes every window at once, after GoPMgr has shut down. Before, the closes were queued and then lost | On Linux, closing the last window asks a second time whether to quit. GoPMgr then answers yes, because its work has already stopped. Read in the source and tried in the real app; see below |
| On Windows, closing the last window runs the shutdown steps, and one quit asks once | GoPMgr asks before it closes. Read in the source only |
| On Linux, closing a window now ends its web page process | Applies. No process was left behind |
| On macOS 26 and later, a page is drawn while it loads | Applies: GoPMgr needs macOS 27 |
| An answer that cannot be written as JSON now fails the call. Before, it arrived empty | Applies to every call |
| A crash inside a call's own handling now fails that call instead of ending the app | Applies to every call |
| An answer is written as JSON once in a release build. Before, it was also written for a debug log that nothing shows | Uses less memory for large answers. Read in the source; the [memory inventory](memory-inventory.md) was not measured again |
| Large events are no longer lost without a message | GoPMgr's events are small |
| Requests are still limited to 64 MiB | [MI-4](../STATUS.md) stays open |
| Backspace fix in the Edit menu on Linux | Not used: GoPMgr has that menu on macOS only |
| Updater, tray, single-instance and new native-window features | Not used |

Two facts that GoPMgr relies on were checked again in 3.2.0. A cancelled file
dialog on Windows still returns the text `cancelled by user`. The macOS main
window still shows no `alert`, `confirm` or `prompt` box, so the lint rule
against them stays.

**Two more modules are linked**, although GoPMgr does not use the feature that
needs them: `github.com/ebitengine/purego` v0.11.3 (Apache-2.0; macOS and Linux)
and `golang.org/x/term` v0.49.0 (BSD-3-Clause). Both were already in the module
graph. They are in the notices and the SBOM.

## Real app on Ubuntu 26.04

`make build` output of commit `b9b47ecb`, on throwaway data, in a private X11
display without a window manager, driven through the accessibility interface and
real key events. GTK 4.22.4, WebKitGTK 2.52.6.

| Check | Result |
|---|---|
| Create an account and a project, sign in again | Pass |
| Save through the system file dialog; cancel it | Pass |
| Close the window while that dialog is open | Refused, as intended |
| Ctrl+Q with an unsaved stakeholder, then Cancel | The app stays open and keeps the draft |
| Edit it further, close the window, then Save and continue | Exit status 0; the full text is there after a restart |
| Ctrl+Q with another draft, then Discard | Exit status 0 |
| Close the window as soon as it appears (three times) | Exit status 0 |
| Stop with `SIGTERM` | Exit status 0 |

After every exit, no app or web page process was left.

## Quit scenarios in the isolated shell

The [native shell](../../spikes/wails-v3-shell/README.md) runs twelve ways to
close, quit, fail and be stopped. All twelve pass with 3.2.0 on macOS 27.3.1 and
on Ubuntu 26.04, with the race detector on.

On this Ubuntu host the app crashes on opening its window when the test
display has no GLX. That is not new: 3.1.0 fails in the same way, and both
versions pass with GLX. The cause was not looked for; the host's graphics
libraries were updated on 2026-12-07. The shell's instructions now turn GLX on.

## Real app on macOS 27.3.1

The build of commit `b9b47ecb`, on throwaway data, driven in the background.

| Check | Result |
|---|---|
| First picture taken after a start | The finished page, in dark colours |
| Sign in, open a project | Pass |
| Save a report through the system dialog | Pass; the PDF is there and readable by the owner only |
| Quit GoPMgr while that dialog, or the About box, is open | Refused, as intended. The app goes on after the dialog is closed |
| Quit GoPMgr with an unsaved stakeholder, then Cancel | The app stays open and keeps the draft |
| Edit it further, close the window, then Save and continue | Exit status 0; the full text is there after a restart |
| Quit GoPMgr with another draft, then Discard | Exit status 0; the draft is not there after a restart |
| Quit GoPMgr about a second after the start | Exit status 0 |
| Close the window with nothing unsaved | Exit status 0 |
| Stop with `SIGTERM`, once after the start and three times during it | Exit status 0 |

On macOS the log has no "exited cleanly" line after an exit. An app built with
3.1.0 from the commit before this change behaves the same.

## Calendar library 2.1.38

`github.com/rickar/cal` moved from 2.1.37 to 2.1.38 on the same day. Every day from 1990 to 2060
was compared for the nine countries that GoPMgr supports. Only these United
Kingdom days differ, and all are corrections of real bank holidays:

| Days | Before | Now |
|---|---|---|
| 2002-06-03, 2002-06-04, 2011-04-29, 2012-06-04, 2012-06-05, 2022-09-19 | Working day | Holiday |
| 2002-05-27, 2012-05-28 | Holiday | Working day |

GoPMgr calculates a schedule's dates each time it shows them. So a United
Kingdom schedule that covers one of these days shows different dates after the
update, without an edit. Opening it saves nothing. Saved baselines, levelled
start dates and issued documents keep the dates they have; a baseline can then
show a difference of a day. The "levelling is out of date" notice does not
appear for this, because it follows the project's country and not its list of
holidays.

## Limits

- On macOS, a short flash before the first finished picture would not have been
  seen. The quit command was given through the menu, not with Cmd+Q.
- No package was built or installed with 3.2.0. The
  [package checks of 2026-12-25](native-qualification-2026-12-25.md) used 3.1.0.
- Wayland, a real Linux screen and a Linux window manager were not used.
- No Windows desktop has run this version. CI builds it and runs the tests there.
- The tests above came before newer versions of chart.js, Vite and other npm
  packages were merged into this change. The combined build was tried on macOS
  only: sign in, open a project, draw a bar chart, quit.
- Svelte stays at 5.61.1. Version 5.63.0 marks older syntax as deprecated, which
  gives 77 warnings in 35 files, and GoPMgr's type check does not allow warnings.
