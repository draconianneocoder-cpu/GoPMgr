<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Owner decision, 2026-12-09: a scoped token for CI tool provisioning

**Status:** decided by the maintainer on 2026-12-09.
**How:** the maintainer chose one of three rated options.
**Repository state when decided:** `main` at `85c0b0c0`.
**Context:** PR 336's Verify job failed in `make tools-install`. This record
changes the acquisition policy of [ADR-013 P1](../engineering/adr-013-provisioning.md),
which said the mise subprocess inherits no caller token. It does not edit
ADR-013's decided text.

## Finding

The wrapper runs mise 2026.11.0 in paranoid mode (`MISE_PARANOID=1`). In that
mode mise asks GitHub's API to confirm that an artifact has no attestation, which costs one
request for each artifact that has none recorded in `mise.lock`: shellcheck
and gitleaks. GitHub allows 60 unauthenticated requests an hour per address,
and hosted runners share addresses. On 2026-12-09 those two requests were
refused with a 403, and the install failed.

Measured on macOS 27.2.1 from an empty mise cache: `make tools-bootstrap` made
no GitHub API request, and `make tools-install` made exactly 2. The
unauthenticated count fell by 2, so mise used no stored credential.

## Decision

| Option | Rating (risk and effort, out of 5) | Outcome |
| --- | --- | --- |
| A. Pass the workflow's read-only token to mise in CI only | 4/5 | **Chosen** |
| B. Make provenance-API failures non-fatal | 3/5 | Not chosen. It covers only part of the failure: provenance the lock requires still needs the API when mise's own version service fails |
| C. Rerun the job when the limit is hit | 2/5 | Not chosen. The failure keeps recurring |

## Behavior now

- `scripts/engineering/provision.py` reads a token from exactly one variable,
  `GOPMGR_TOOLS_GITHUB_TOKEN`, and passes it to mise as `MISE_GITHUB_TOKEN`.
  - No other variable reaches mise: not `GITHUB_TOKEN`, `GH_TOKEN` or an
    existing `MISE_GITHUB_TOKEN`.
  - mise's gh CLI lookup and credential command are switched off.
  - An empty token, or one containing a space or a control character, or one
    that is not ASCII, is refused, and the refusal message does not show it.
- Bootstrap does not use the token: it downloads mise from a bare URL.
- In `.github/workflows/ci.yml`, only the two `make tools-install` steps set
  the variable, from `github.token`.
  - Bootstrap runs as a separate step without it.
  - The workflow's `permissions: contents: read` is unchanged.
  - The token expires when the job ends.
- Local runs set no token and behave as before.
- `make config-check` (part of `make verify`) holds that scope. In `ci.yml`
  the variable may appear only on a `make tools-install` step, set exactly to
  `${{ github.token }}` with nothing beside it. The name is refused anywhere
  else: another step's or a job's or the workflow's env, `run` text (an inline
  assignment or a `$GITHUB_ENV` write), a job container, and the other
  workflow files. Every env in `ci.yml` must be a literal string-keyed
  mapping, so an expression cannot hide what it sets. The two install steps
  must carry the token.
- Known limit: a step that builds the name at run time, from pieces, escapes
  that structural check. Review of workflow changes remains the control there.

## Accepted risk

The install step runs the pull request's own Makefile and `provision.py`. All
checkouts set `persist-credentials: false`, so this is the first CI step where
code from the pull request receives the workflow token. The token can only
read repository contents, and the repository is public. Fork pull requests
already get a read-only token. Every tool byte is still checked against the
committed SHA-256 values before use.

## Not covered

The macOS "Assurance checks" job was cancelled without ever being assigned a
runner on PRs 335 and 336. A token does not affect this. It is recorded as
CI-02 in [STATUS](../STATUS.md).
