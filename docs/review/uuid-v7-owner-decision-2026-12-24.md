<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decision, 2026-12-24: version 7 UUIDs

**Status:** decided by the maintainer on 2026-12-24, from rated options.
**Scope:** the IDs of new database records and of items added in the chart
editors. No file format, schema or migration changes.

## Decision

New records and new chart items get a version 7 UUID (RFC 9562, section 5.7)
after the existing prefix, for example `prj_019b…`. This replaces the
preference for version 4 in the
[architecture directive of 2026-10-27](architecture-directive-2026-10-27.md).
The rest of that directive's rule stays: IDs are generated cryptographically,
the database enforces uniqueness, nothing falls back to a short ID, and
existing IDs and their references are kept.

## What follows from it

| Subject | Effect |
| --- | --- |
| Form | The prefix, an underscore and 32 lowercase hexadecimal digits, as before. The first 12 digits are the creation time in milliseconds |
| Randomness | 74 random bits instead of 128. A repeat needs the same millisecond and the same 74 bits, and a record that repeats an ID is still refused |
| Creation time | Anyone who sees an ID can read when its record was made. IDs appear in exports, calendar files included. An ID is not a secret and grants no access |
| Order | IDs sort by time only between milliseconds. Within one millisecond their order is random |
| Existing IDs | Never rewritten. Old and new forms stand side by side, and an ID is read as an opaque string |
| Speed | Not a reason for the change, and not measured |

## Not changed

- Account IDs and escrow key IDs keep their own random forms.
- The SBOM serial number stays version 4.
- WBS `copy_id` values keep their form.
- Risk Matrix rows (`R-1`) and Six Sigma fishbone causes (`cause-1`) keep
  their numbers. The Risk Matrix ID is shown to the user, who can edit it.

The generators, their tests and the handling of repeated IDs are described in
[Identifier generation](../testing/id-generation-128-bit.md).
