<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Vendored engine advisories (SEC-06)

GoPMgr compiles SQLite, SQLCipher and the LibTomCrypt code SQLCipher uses for
its cryptography from `third_party/go-sqlcipher` through cgo. `govulncheck`
cannot see that C code. `tools/engine-advisories` checks it against a reviewed
record, `tools/engine-advisories/reviewed.json`. This is step A4 of the
[response plan](../review/evaluation-2026-11-10-response-plan.md); LibTomCrypt
was added on 2026-12-07 as step A3 of the
[2026-12-05 plan](../review/pre-plugin-audit-response-plan-2026-12-05.md)
(finding N-1).

## Two checks

| Command | Network | Fails when | Runs in |
| --- | --- | --- | --- |
| `make engine-advisories-check` | None | An engine file (`sqlite3.c`, `sqlite3.h`, `flags.go`, `gopmgr_rng.c`, every LibTomCrypt `.c` and `.h` file, and `sqlite3_opt_unlock_notify.c`) differs from the reviewed hash, even at the same version; `third_party/go-sqlcipher` holds a source, header, SWIG interface or `.syso` object the go command would compile, include or link that the record does not pin, or holds a subdirectory; a version macro differs from the record; the SBOM's native entries name another version or CPE; the record breaks its own rules | `make test`, so `make verify` and CI (`TestVendoredEngineIsTheReviewedOne`) |
| `make engine-advisories` | `services.nvd.nist.gov` | The offline check fails; NVD lists a CVE that applies to a reviewed version without a `not_affected` disposition; NVD gives no answer ("no verdict"); or `reviewed_on` is more than 90 days old, or after today | `make check-release`, so every tag's preflight; and whenever someone runs it |

The owner decided on 2026-11-14 ([record](../review/owner-decisions-2026-11-14.md),
DEC-ADVISORY-SCAN) that the online scan is required in `check-release` before
every tag and fails on a review more than 90 days old. There is no skip mode.
`main` does not go red on its own: the offline check ignores the review's age
(`TestCheckIgnoresTheReviewsAge`), and pre-merge CI does not run the scan.

**Release host.** The decision says NVD must be reachable from the release
host. That means both the maintainer's machine running `make check-release`
and the hosted runner of `release.yml`'s preflight job, which runs
`make tag-preflight` and so `check-release`. No workflow was changed for this.

**The review's age** is counted in whole UTC calendar days from `reviewed_on`,
which is a UTC date, to today's UTC date: day 90 passes, day 91 fails. A
`reviewed_on` after today's UTC date fails too, so a maintainer east of UTC
should write the UTC date. An out-of-date review still queries NVD and prints
what it found, since that is what the next review reads; the scan then fails,
with any other failure listed alongside.

**Run it yourself:**

- before tagging, and keep the output with the release evidence; check that the
  review has enough days left for the tag's preflight to run, or review first;
- whenever the engine changes (the offline check forces a new review then);
- at least monthly while the engine is unchanged, so a new advisory is found
  before a release depends on it.

**When the gate fails in a tag's preflight:**

- "no verdict" (NVD refused, failed or was unreachable): re-run the job later.
  Never skip the scan. NVD's limit for clients without an API key applies to
  the hosted runner's shared address; supporting a key would put a secret
  into `release.yml`, which is not authorized.
- an advisory without a disposition, or an out-of-date review: follow "When an
  advisory appears" below, commit the new review, and tag again; the tag that
  failed is not reused.

**Duration.** A normal run takes about 30 s; one has taken 1 min 45 s. Each
attempt may take up to 90 s and a request makes up to four attempts with
waits of 10, 20 and 40 s, so one slow request can take about 7.5 minutes and a
run whose six requests all need their last attempt about 45 minutes before it
reports. In the run of 2026-12-07, with three components, NVD's timestamps
for its three version answers span 29 s.

## What the scan decides

For each component it first asks NVD how many CVEs it lists for the product
at any version; none means the CPE name is probably wrong, and the scan stops
with "no verdict" rather than pass for want of a match. It then asks for CVEs
matching the version's CPE (`virtualMatchString`) and reads every page: six
requests for the three components when each fits one page, 7 s apart. It
retries a 5xx response or a failed connection up to three times (after 10, 20
and 40 s); a 403, which NVD gives a rate-limited client, is not retried. Any
failure ends with "no verdict": nothing was decided, and only the components
queried before it are listed. Failures include NVD's 403, a reply that is not
a CVE API 2.0 page (wrong `format` or `version`, missing counts or timestamp,
counts that do not add up), and cancellation.

It then re-decides each CVE from NVD's configurations, and fails closed:

- applies when a `vulnerable` match for the component covers the version
  (`versionStart`/`versionEnd`, Including or Excluding; versions compare as
  dotted numbers, missing parts as zero);
- does not apply when every match for the component is `vulnerable: false`
  (the engine as the platform of another product's bug);
- applies when there are no configurations (NVD has not analysed it), none
  name the component, a configuration is negated, a match omits
  `vulnerable`, or a value does not parse.

Warnings, which do not fail the scan: a disposition NVD no longer returns or
that no longer applies, and a dispositioned CVE NVD changed on or after the
review day (or whose change date does not parse).

## LibTomCrypt's version

The vendored copy is upstream's develop branch at `cfbd7f8d` (2020-08-29,
[MAINTENANCE](../../third_party/go-sqlcipher/MAINTENANCE)). Its `tomcrypt.h`
defines `SCRYPT` as `"1.18.2-develop"`. GitHub's comparison of `v1.18.2` with
that commit reported it 595 commits ahead and none behind, so it contains all
of the 1.18.2 release.

The record therefore holds two values. `version` is `1.18.2`, the release NVD
is asked about: NVD's ranges compare release numbers, so a CVE listed through
1.18.2 is found. `version_label` is `1.18.2-develop`, the exact text the
header must define and the version the SBOM states; it must be `version`
followed by `-`. The SBOM's CPE names 1.18.2. A CVE introduced on the develop
branch after 1.18.2 and never in a release has no NVD range to match; the
completeness rule below limits that to the files GoPMgr compiles.

Only the files SQLCipher's LibTomCrypt provider uses are vendored: AES and
CBC, SHA-1, SHA-256 and SHA-512, HMAC, PBKDF2 (`pkcs_5_2.c`), Fortuna and the
descriptor registry. A `not_affected` reason that rests on code being absent
is enforced by the offline check, which fails when a C, C++, Objective-C,
assembly or Fortran source, a header, a SWIG interface or a prebuilt `.syso`
object is added to `third_party/go-sqlcipher` without a pin, or when that
folder gains a subdirectory. C written in the cgo preamble of a `.go` file
is not covered: only `flags.go` is pinned among the 31 `.go` files with
one. A reason that code is absent must also hold for those preambles; on
2026-12-07 none of them named DER or shell code (checked by hand, not by the
gate).

**SBOM readers.** Since this change the SBOM gives LibTomCrypt a CPE, so a
scanner that reads it will report CVE-2019-17362 against GoPMgr. Why it does
not apply is recorded only in `reviewed.json`; GoPMgr publishes no VEX
document.

## When an advisory appears

1. Read it, NVD's configurations and [SQLite's CVE page](https://www.sqlite.org/cves.html)
   (or SQLCipher's release notes, or LibTomCrypt's repository).
2. If the vendored engine is affected, upgrade it
   ([GOPMGR.md](../../third_party/go-sqlcipher/GOPMGR.md), Maintenance). There
   is no "accepted" disposition.
3. If it is not, add a `not_affected` disposition with the reason and the
   evidence you checked, then set `reviewed_on`.
4. Also read SQLite's CVE page for CVEs published since the last review: NVD
   cannot match a CVE it has not analysed yet (see Limits).

## Evidence, 2026-12-07, merged record

The two 2026-12-07 branches below were each scanned before they were merged,
so neither run covered SQLCipher 4.21.0 together with LibTomCrypt. Run on
macOS 27.2.1 arm64, Go 1.27.4, at `5093cb0` (the merge); this change does not
alter `reviewed.json` or any pinned file.

| Query | NVD returned | Result |
| --- | --- | --- |
| SQLite 3.54.1 | CVE-2022-31631, CVE-2026-119586 | As on 2026-11-13 |
| SQLCipher 4.21.0 | none | Pass |
| LibTomCrypt 1.18.2 | CVE-2019-17362 | Applies by its range; `not_affected` as below |

`make engine-advisories` passed: no advisory applies without a disposition.

## Evidence, 2026-12-07, SQLCipher 4.21.0 branch

SQLCipher 4.21.0 (SQLite unchanged at 3.54.1). Run on macOS 27.2.1, Go
1.27.4, from the branch carrying the refresh, before LibTomCrypt was added
to the record.

| Query | NVD returned | Result |
| --- | --- | --- |
| SQLite 3.54.1 | CVE-2022-31631, CVE-2026-119586 | As on 2026-11-13. The `not_affected` disposition was re-checked: the 4.21.0 `sqlite3.c` has no `.recover` or shell code |
| SQLCipher 4.21.0 | none | Pass |
| SQLCipher, any version (control) | 2 CVEs | Version filter still narrows |

`make engine-advisories` passed. [Upgrade evidence](../testing/sqlcipher-4-21-upgrade.md).

## Evidence, 2026-11-13

Run from an Ubuntu container, Go 1.27.4, `main` at `d764e50` plus this change.

| Query | NVD returned | Result |
| --- | --- | --- |
| SQLite 3.54.1 | CVE-2022-31631, CVE-2026-119586 | CVE-2022-31631 (a PHP bug; SQLite only as platform) does not apply. CVE-2026-119586 (the CLI shell's `.recover`, through 3.54.1) applies by its range and is dispositioned `not_affected`: SQLite calls it "Not a bug in the core SQLite library", and the vendored `sqlite3.c` has no shell code |
| SQLCipher 4.20.0 | none | Pass |
| SQLCipher, any version (control) | CVE-2020-27207, CVE-2021-3119 | Shows the version filter narrows |
| SQLite 3.33.0 and SQLCipher 4.4.2 (negative control: the engine shipped until 2026-11-10, in a scratch tree) | 18 and 1 | Fails: 18 advisories without a disposition, including CVE-2021-20227 and CVE-2025-6965 |

`make engine-advisories` passed on the real tree. The SQLCipher control is
now built into the scan; the version-filter comparison above can be repeated
by hand to re-confirm the API behaviour after any NVD change.

## Evidence, 2026-12-07, LibTomCrypt branch

Run on macOS 27.2.1 arm64, Go 1.27.4, `main` at `57cb5a4` plus this change,
so against SQLCipher 4.20.0, before the 4.21.0 refresh was merged.

| Query | NVD returned | Result |
| --- | --- | --- |
| LibTomCrypt, any version (control) | CVE-2016-6129, CVE-2018-12437, CVE-2019-17362 | RSA (through 1.17), ECDSA (through 1.18.1) and the DER decoder (through 1.18.2) |
| LibTomCrypt 1.18.2 | CVE-2019-17362 | Applies by its range; dispositioned `not_affected`: no vendored source defines `der_decode_utf8_string` or any DER code |
| SQLite 3.54.1 | CVE-2022-31631, CVE-2026-119586 | As on 2026-11-13 |
| SQLCipher 4.20.0 | none | Pass |
| The same run with the CVE-2019-17362 disposition removed | as above | Fails: `LibTomCrypt CVE-2019-17362` has no disposition |

`make engine-advisories` passed on the real tree, so `reviewed_on` moved to
2026-12-07 for all three components.

## Limits

- NVD's API documentation could not be read from the build environment. The
  matching described above was observed, not confirmed from documentation.
- The scan sees only what NVD matches to the CPE. A CVE NVD has not yet
  analysed has no configurations and is not returned; step 4 above is the
  manual cover for that backlog. This is residual risk.
- Dispositions are keyed by CVE ID. If NVD widens a dispositioned CVE, the
  "changed after the review" warning is the only signal.
- No NVD API key is supported, so large result sets are slow. Advisories in
  other sources (GitHub, distributions) are not consulted.
