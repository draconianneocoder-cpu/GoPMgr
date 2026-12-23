<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Release pre-flight checklist

Use this checklist from the exact commit that will be tagged. Do not convert a
missing validator, target machine, certificate, or signing credential into a
passing claim.

For a prerelease, first resolve the decisions and evidence matrix in
[next-alpha-release-plan.md](next-alpha-release-plan.md).

## Before tagging

1. Confirm the version of record in `internal/cli/parser.go` and `build/config.yml` (`info.version`).
2. Run the full local gate:

   ```sh
   make check-release
   ```

   It includes the online engine advisory scan (`make engine-advisories`),
   which needs `services.nvd.nist.gov` and fails when the review in
   `tools/engine-advisories/reviewed.json` is more than 90 days old. The tag's
   preflight runs it again on the hosted runner, so make sure the review has
   days to spare. A "no verdict" there is fixed by re-running the job, or by
   checking the reviewed advisories it says NVD's list lacks, never by
   skipping; see [engine advisories](engineering/engine-advisories.md).

3. Confirm the package and release documentation describe only verified
   platforms and known limitations.
4. Confirm the tracked license and release-reference records are current:

   ```sh
   make license-check
   make release-scope
   ```

5. Review [docs/beta-release-backlog.md](beta-release-backlog.md). Do not
   publish a wider beta while a P0 item is open.

## Signing and validation

- Confirm each installer has the expected platform signing or clearly retains
  its unsigned warning.
- Run `make check-pdfa`, `make check-pades`, and
  `make check-pades-external` when PDF or signing behavior changed.
- A self-signed PAdES fixture proves deterministic structure, not public trust.
  Run `make check-pades-trusted` with a separately supplied trusted sample
  before claiming certificate-chain validation.
- Record native installation, upgrade, and removal evidence for each package
  format that the release advertises.

## Tag and publication

The tag must match the version of record. Use `v<version-of-record>` for a
general release or `v<version-of-record>-<prerelease>` for a prerelease.

```sh
git tag "v<version-of-record>"
git push origin "v<version-of-record>"
```

The Release workflow repeats the release gate before packaging and creates a
draft release. Wait for every required package job, verify the draft's release
notes and uploaded artifact digests, and publish it only when the evidence and
limitations are accurate. Update `docs/published-release-tags.txt` only after
the GitHub release is public.
The workflow derives both package and manifest update channels from the first
SemVer prerelease identifier (`alpha` and `alpha.2` both use `alpha`); a clean
version tag uses `stable`.

## After publication

- Install and open every advertised package on its supported target.
- Preserve the resulting verification evidence outside source documentation if
  it contains machine-specific paths, account details, or credentials.
- Update user-facing installation guidance only with behavior that was
  actually verified.
