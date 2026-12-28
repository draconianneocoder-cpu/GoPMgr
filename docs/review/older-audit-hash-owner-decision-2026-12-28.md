<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decision, 2026-12-28: old audit events that only look changed

**Status:** decided by the maintainer on 2026-12-28, from three rated options.
**Scope:** REL-53 in [STATUS](../STATUS.md#known-defects). Other events, new
events and the file format stay as they are.

The hash of an audit event covers Go's JSON text. Since Go 1.27 that text has the
character U+FFFD for each byte that is not valid UTF-8; before, it had the escape
`\ufffd`. Releases up to v1.1.0-alpha.1 stored the full path of a signed file, which
on Linux need not be valid UTF-8, so such an event no longer matched its hash.

| Subject | Decision |
| --- | --- |
| An event whose text is not valid UTF-8 and whose hash does not match | Also compare the hash with the older form, and accept the event if that matches |
| Every other event | Only the current form, as before |

**What this still detects:** every change that the current form detects in the same
event. Neither form tells one invalid byte from another. The current form also
cannot tell an invalid byte from a real U+FFFD; the older form can. That was so
before this decision. The option as offered said that any other change is still
detected, which was too strong.

**Not chosen:** reporting such events as "cannot be confirmed", which adds a third
result to understand; and only documenting the case, which keeps the false alarm.
