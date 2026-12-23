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
| `make engine-advisories-check` | None | An engine file (`sqlite3.c`, `sqlite3.h`, `flags.go`, `gopmgr_rng.c`, every LibTomCrypt `.c` and `.h` file, and `sqlite3_opt_unlock_notify.c`) differs from the reviewed hash, even at the same version; `third_party/go-sqlcipher` holds a source, header, SWIG interface or `.syso` object the go command would compile, include or link that the record does not pin, or holds a subdirectory; a version macro differs from the record; the SBOM's native entries for the engine's module name other components, versions or CPEs; the record does not cover exactly SQLite, SQLCipher and LibTomCrypt under their CPE names, or breaks another of its rules | `make test`, so `make verify` and CI (`TestVendoredEngineIsTheReviewedOne`) |
| `make engine-advisories` | `services.nvd.nist.gov` | The offline check fails; NVD lists a CVE that applies to a reviewed version without a `not_affected` disposition, or whose versions cannot be compared; a reviewed CVE no longer applies or has no readable change date; NVD's answer is missing or incomplete ("no verdict"); or `reviewed_on` is more than 90 days old, or after today | `make check-release`, so every tag's preflight; and whenever someone runs it |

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

**When the gate fails in a tag's preflight,** find its message here. Never
skip the scan. A fix that changes a file needs a commit and a new tag; the tag
that failed is not reused.

| Message | What to do |
| --- | --- |
| "no verdict" | Re-run the job later: NVD refused, failed or was unreachable, or its list changed while it was read. If the same message returns, use the rows below that start with "no verdict" |
| "no verdict": "lists no CVE for" | Correct the product's CPE name in `reviewed.json`, `engineComponents` in `record.go`, that package's tests and `tools/sbom/components.json`; NVD may have renamed it |
| "no verdict": "from this computer's clock" | Correct the clock. If it is right, NVD or a proxy is serving an old copy: wait |
| "no verdict": "more than 20 pages", or "response larger than" | Raise the limit in `nvd.go` |
| "no verdict": "not an NVD CVE API 2.0 page", "response lacks", "do not add up", "has no CVE ID", "does not parse", or a 3xx or 4xx status other than 403 and 429 | NVD's address or format changed: repair the client |
| "no verdict": "reviewed advisories missing from its list" | Look each up at NVD. If it was rejected, or no longer names the product, remove its disposition, after checking any CVE or CPE name that replaced it. If it still names the product, NVD's list is incomplete: do not release; the scan needs repair |
| "no longer apply by version" | Read the entry and the vendor's advisory again. If several entries lost their ranges at once, NVD's data changed form: repair the scan. If the engine is still not affected, remove the disposition and set `reviewed_on`; if it is affected, upgrade |
| "cannot be compared" | Read the entry at NVD. Teach `match.go` a form it does not know. If NVD's data is missing or contradicts itself, report it to NVD and wait. A disposition does not clear it |
| "no readable change date" | As for "cannot be compared"; the form is `nvdTimeLayout` in `nvd.go` |
| "without a disposition", or "days ago, more than" | Follow "When an advisory appears" below |
| "is after today's UTC date" | Correct `reviewed_on` |
| "components lacks", "components has" or "but the review does not cover it" | Put the component back as it was. If the engine really gained or lost one, see "The components" below |
| "the vendored engine is not the reviewed one", or another error in `reviewed.json` | Restore the file, or review the engine as below |

NVD's limit for clients without an API key applies to the hosted runner's
shared address. Supporting a key would put a secret into `release.yml`, which
is not authorized.

**Duration.** A normal run takes about 20 s. Each attempt may take up to 90 s
and a request makes up to four attempts, so one slow request can take about
7 minutes, or 12 if NVD asks for the longest wait each time, and a run whose
three requests all do so about 36 minutes before it reports.

## What the scan decides

For each component it reads every CVE NVD lists for the product, whatever the
version (`virtualMatchString=cpe:2.3:a:<vendor>:<product>`), and compares the
versions itself. It never asks NVD about a version: see "The false clean
result of 2026-12-22" below. That is three requests when each list fits one
page, 7 s apart.

**A complete answer or none.** The scan stops with "no verdict" when:

- NVD lists nothing for the product: the CPE name is probably wrong;
- a reply is not a CVE API 2.0 page (wrong `format` or `version`, missing
  counts or timestamp, counts that do not add up, a result without an ID);
- a page is empty before the total is reached, the total changes between
  pages, or a CVE appears twice: the list changed while it was read, and
  another entry may have moved past a page boundary unseen;
- the list runs to more than 20 pages;
- NVD's time on a page does not parse, or is more than 24 hours from this
  computer's clock: an old copy may lack new CVEs;
- the reply is a redirect, which is not followed, so the answer always comes
  from the address printed;
- a reply is larger than 32 MiB;
- a request still fails after its retries, or the run is cancelled.

Nothing was decided then, and only the components read before it are listed.
Once all lists are read, "no verdict" also means that a list lacks a CVE that
has a disposition. Either the list is incomplete, though its counts add up, or
NVD withdrew or renamed the entry.

**Retries.** NVD allows a client without an API key five requests in a rolling
30 s. A failed connection, a 5xx response, and a 403 or 429 (the rate limit)
are retried up to three times. The waits are 10, 20 and 40 s; after a 403 or
429 at least 30 s, or the seconds in `Retry-After` if longer. A `Retry-After`
over 2 minutes ends the scan at once, as does any other status.

**Each CVE** is then decided from NVD's configurations. Versions compare as
dotted numbers, missing parts as zero.

- **Applies** when a `vulnerable` match for the component covers the version
  (`versionStart`/`versionEnd`, Including or Excluding). A match that omits
  `vulnerable` counts as vulnerable, and a vendor or product of `*` as the
  component. LibTomCrypt's copy is later than its release, so a range that
  starts after 1.18.2 covers it too.
- **Applies, for a person to judge,** when a configuration is negated, or when
  nothing covers the version but the status is not `Analyzed` or `Modified`:
  NVD may still change the versions. A disposition answers both.
- **Cannot be compared** when NVD's data is missing (no configurations, none
  naming the component, or an empty one), contradicts itself (an exact version
  with a range, two starts or ends, or a range that holds no version), or does
  not parse, unless another match applies. A disposition does not clear this:
  it judges a range and does not stand in for one the scan could not read.
- **Does not apply** otherwise: every match for the component excludes the
  version, or is `vulnerable: false` (the engine as the platform of another
  product's bug).

**A reviewed CVE must keep matching.** The engine files are pinned to the
review, so a disposition stops matching only when NVD's data changes, as it did
on 2026-12-22, or when the engine is upgraded. The scan fails when a CVE with a
disposition no longer applies or has no readable change date.

One thing only warns: NVD changed a dispositioned CVE on or after the review
day.

### The false clean result of 2026-12-22

Until 2026-12-22 the scan asked NVD for the CVEs matching one exact version.
Through 2026-12-07 NVD's answer included the version ranges covering it. By
2026-12-22 it held only entries that name exact versions, so
CVE-2026-119586 (SQLite through 3.54.1) and CVE-2019-17362 (LibTomCrypt
through 1.18.2) disappeared and the scan passed. It printed that NVD "no
longer returns" both, but only as warnings; that is now a failure. Both were
already reviewed as `not_affected`. When NVD changed is not known, and no
announcement of it was found. `make engine-advisories` results from after
2026-12-07 and before this fix are not evidence that no advisory applies.

## The components

The scan reads NVD's lists only for the components in `reviewed.json`. Until
2026-12-23 (UTC) nothing required all three, so with SQLCipher deleted from the
record both the offline check and the scan passed without reading its CVEs. The
same held when it was deleted from the SBOM too, or given SQLite's CPE name in
both.

The offline check now compares three lists, and the scan runs it first:

- `engineComponents` in `record.go`: each component's name, CPE vendor and CPE
  product;
- `components` in `reviewed.json`;
- the entries in `tools/sbom/components.json` whose `parent_module` is the
  engine's module.

When an upgrade adds or removes a component, change all three and the
component names in the package's tests, in the same commit as the new review.
The check cannot tell from the C code which projects it came from: a new
source file fails until it is pinned, and naming its project is then up to the
reviewer.

## LibTomCrypt's version

The vendored copy is upstream's develop branch at `cfbd7f8d` (2020-08-29,
[MAINTENANCE](../../third_party/go-sqlcipher/MAINTENANCE)). Its `tomcrypt.h`
defines `SCRYPT` as `"1.18.2-develop"`. GitHub's comparison of `v1.18.2` with
that commit reported it 595 commits ahead and none behind, so it contains all
of the 1.18.2 release.

The record therefore holds two values. `version` is `1.18.2`, the release
compared with NVD's bounds: NVD's ranges give release numbers, so a CVE listed
through 1.18.2 is found. A CVE that starts in a later release may come from a
develop commit the copy has, so it applies until a disposition says why not.
`version_label` is `1.18.2-develop`, the exact text the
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

**SBOM readers.** Since 2026-12-07 the SBOM gives LibTomCrypt a CPE, so a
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
   evidence you checked.
4. Check that each existing disposition still holds, and read SQLite's CVE page
   for CVEs published since the last review: NVD cannot match a CVE it has not
   analysed yet (see Limits).
5. Set `reviewed_on` to today's UTC date.

For a review that is only out of date, do steps 4 and 5.

## Evidence, 2026-12-23 (UTC), SQLCipher 4.22.0

SQLCipher 4.22.0 with SQLite 3.55.0, on macOS 27, from the branch carrying the
upgrade ([upgrade evidence](../testing/sqlcipher-4-22-upgrade.md)).

| Query | NVD returned | Applies |
| --- | --- | --- |
| `sqlite:sqlite`, any version | 77 | none at 3.55.0 |
| `zetetic:sqlcipher`, any version | 2 | none at 4.22.0 |
| `libtom:libtomcrypt`, any version | 3 | CVE-2019-17362 (through 1.18.2): `not_affected` |

`make engine-advisories` passed. The five advisories marked **Present** in the
section below all end before 3.55.0, so the upgrade fixes them. NVD still has no
version data for them. Five FTS5 advisories (CVE-2026-152923 and -154739 to
-154742) also cover 3.55.0; GoPMgr does not compile FTS5. A build that sets the
`sqlite_fts5` or `fts5` tag would need a later engine first.

## Evidence, 2026-12-23 (UTC), after NVD changed a version range

At 20:43 UTC NVD changed the versions of CVE-2026-119586 from "through 3.54.1"
to 3.29.0 up to 3.40.0 and 3.53.1 up to 3.54.1, both excluding the end. It then
no longer covered SQLite 3.54.1, so `make engine-advisories` stopped with "no
longer apply by version" on macOS 27 and Ubuntu 26.04, at `6cd061e0`. NVD's
description still says "through 3.54.1".

The disposition is removed because the engine is still not affected. That does
not rest on NVD's new range: the flaw is in the command-line shell's `.recover`
command, and `sqlite3.c` contains none of `.recover`, `.system`, `shell_exec`
or `sqlite3_recover_init`. If NVD widens the range again, the scan fails until
a disposition is added back. CVE-2019-17362 still applies by version and is
still `not_affected`: no file in `third_party/go-sqlcipher` names
`der_decode_utf8_string`.

NVD lists these newer SQLite CVEs as "Awaiting Analysis", without versions for
the scan to compare. They were found by keyword and read by hand. SQLite's CVE
page did not list them. A disposition for one would stop the scan ("missing
from its list"), so they are recorded here:

| CVE | Part of SQLite | In GoPMgr's engine (3.54.1) |
| --- | --- | --- |
| CVE-2026-145576, -156327, -156332 | `zipfile` and SHA1 extensions, command-line shell | No: not in `sqlite3.c` |
| CVE-2026-152923, -154739, -154740, -154741, -154742, -156330 | FTS5 | Not compiled: no build sets the `sqlite_fts5` or `fts5` tag |
| CVE-2026-156335 | `SQLITE_ENABLE_HIDDEN_COLUMNS` | Not compiled: no build sets it |
| CVE-2026-145577 | Authorizer | Fixed in 3.54.0 |
| CVE-2026-156329 | `VACUUM` on a crafted schema | **Present.** The published case did not reach it, see below |
| CVE-2026-156328 | R-Tree, crafted table | **Present.** GoPMgr creates no R-Tree table |
| CVE-2026-156333, -156334 | FTS3 and FTS4, crafted table | **Present.** GoPMgr creates no FTS table and runs no `MATCH` |
| CVE-2026-156331 | 100 or more nested `RIGHT JOIN`s | **Present.** GoPMgr's own SQL has none |

**CVE-2026-156329.** The published case crashed a program built from the
vendored `sqlite3.c` when one connection changed the schema and ran `VACUUM`.
When the file was closed and reopened first, `VACUUM` returned "database disk
image is malformed". A project file with the same planted row was refused by
the restore check, `OpenReadOnly` and `InitDB`, before any `VACUUM`. The reason
is general: on loading a schema SQLite rejects any row whose SQL does not begin
with "CR" (`sqlite3InitCallback`), and the flaw needs one that begins with
"INS".

**The other four are not shown to be unreachable.** GoPMgr looks for virtual
tables and views only when it restores a backup, not when it opens a project
file someone copied into place. SQLCipher 4.22.0 (2026-12-15, SQLite 3.55.0)
fixes all five, and its authors strongly recommend it to applications that open
untrusted databases. **The engine should be upgraded to it.** Until then, a
passing scan means only that no advisory NVD has analysed applies.

## Evidence, 2026-12-23 (UTC)

Run on macOS 27.3.1 arm64, Go 1.27.5, `main` at `de3b5dae` plus the change that
made the scan compare versions itself.

| Query | NVD returned | Applies |
| --- | --- | --- |
| `sqlite:sqlite`, any version | 77 | CVE-2026-119586 (through 3.54.1): `not_affected` |
| `zetetic:sqlcipher`, any version | 2 | none at 4.21.0 |
| `libtom:libtomcrypt`, any version | 3 | CVE-2019-17362 (through 1.18.2): `not_affected` |
| SQLite 3.54.1 (the old query) | 29, each naming exact versions other than 3.54.1 | CVE-2026-119586 missing |
| SQLCipher 4.21.0, LibTomCrypt 1.18.2 (the old query) | none | CVE-2019-17362 missing |

`make engine-advisories` passed and named both advisories as reviewed; the
scan before the change passed minutes earlier without them. The six answers,
cut to the fields the scan reads, are the test fixture
`tools/engine-advisories/testdata/nvd-2026-12-23.json`. Reading the SQLite
list in pages of 30 gave the same 77 CVEs. A run at 01:21 UTC, with the page
time, redirect and data checks above added, listed the same counts and passed
naming the same two.

The sections below record what NVD returned to the old query on their dates.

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
by hand to re-confirm the API behaviour after any NVD change. (Superseded on
2026-12-22: the scan no longer uses NVD's version filter.)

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

- NVD's API documentation refused automated reading (HTTP 403). The matching
  described above was observed, not confirmed from documentation, and the
  rate limit is as NVD's site is quoted by a web search.
- The scan sees only what NVD matches to the CPE. A CVE NVD has not yet
  analysed usually has no configurations, so it is not returned; step 4 above
  is the manual cover for that backlog. This is residual risk. One that NVD
  does list for the product before finishing its analysis fails the scan until
  a person reviews it. An NVD keyword search
  on 2026-12-23 found two such entries: CVE-2026-51936 (SQLCipher before
  4.15.0, so not 4.21.0) and CVE-2026-146431 (Dropbear, partly from
  LibTomCrypt's ECDSA signing, which GoPMgr does not compile).
- A CVE filed under another CPE name is not returned either. One is known:
  CVE-2005-1600, under `libtomcrypt:libtomcrypt`, for LibTomCrypt 1.0 to
  1.0.2.
- An incomplete list that adds up and still holds every reviewed CVE is not
  noticed. SQLCipher has no reviewed CVE to miss. The same holds for a list
  of several pages in which one entry is removed and another added between two
  requests; on 2026-12-23 each list came in one page.
- Dispositions are keyed by CVE ID. If NVD widens a dispositioned CVE, the
  "changed after the review" warning is the only signal.
- No NVD API key is supported, so large result sets are slow. Advisories in
  other sources (GitHub, distributions) are not consulted.
