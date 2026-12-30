<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GFDL-1.3-or-later
-->

# Dependencies

GoPMgr is a CGO-enabled Go and Svelte desktop application. Dependency
changes affect build reproducibility, release packaging, security
posture, and validator coverage, so keep them intentional and verified.

## Toolchain

- Go: 1.27.5 minimum from `go.mod`; CI and release workflows select that version.
- Wails: v3.2.0.
- Node frontend: Node.js 26 in CI/release workflows, with Vite 8, Svelte 5,
  TypeScript 6 and 7, and npm scripts in `frontend/package.json`. Browser storage
  code uses `window.localStorage`, and Vitest workers disable Node's
  process-wide Web Storage so jsdom remains the authoritative per-test browser
  environment.
- Python 3: standard-library metadata parsing/rendering for the native wrapper
  and `scripts/wails-build-config.py`; no PyYAML dependency is required.
- CGO: required for SQLite/SQLCipher and the standard Wails v3 native backend.
- Linux: GTK 4 and WebKitGTK 6.0 (`gtk4`, `webkitgtk-6.0` pkg-config modules).
  Debian/Ubuntu development packages are `libgtk-4-dev` and
  `libwebkitgtk-6.0-dev`; runtime packages are `libgtk-4-1` and
  `libwebkitgtk-6.0-4`. Minimum-target package qualification remains pending.
- CLI: task-local `.tmp/wails-v3/bin/wails3`, built from
  `github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0`. Current metadata authority
  is `build/config.yml` `info.version`.

The Wails migration was approved on 2026-11-03. Dated vulnerability and build
reports below describe their measured revisions and tags, not clearance of
the v3 graph. Refresh notices, SBOMs, advisories and native package evidence
before release. macOS 27 and Ubuntu 26.04 execution remain mandatory release
gates (macOS 27 is the macOS minimum since 2026-12-08; Ubuntu 26.04 is the Linux minimum since 2026-11-09); NSIS qualification is pending. Hosted workflow
execution is not authorized; use local macOS/local Ubuntu checks.

### Go security baseline, 2026-10-22

Go 1.27.3 includes the `crypto/x509` fix for
[GO-2026-6809](https://pkg.go.dev/vuln/GO-2026-6809). The previous Go 1.27.2
CI scan reported a call path from RFC 3161 token validation through PKCS#7
to `x509.Certificate.Verify`. Configured TSA trust chains containing
denylisted keys can now be rejected even when validating a token at its
historical generation time. This is an intentional trust-policy correction,
not a reason to bypass verification or restore the vulnerable toolchain.

Rebuild executables with Go 1.27.3 or later and replace running instances
to receive the fix; changing `go.mod` or updating the machine's Go
installation does not patch previously built binaries. No database or
wire-format migration is required. Keep
historical test reports at their measured versions. Local validation and its
platform/publication limits are recorded in
[the upgrade evidence](testing/go-1.27.3-security.md).

### Go security baseline, 2026-11-11

Go 1.27.4 fixes [GO-2026-6859](https://pkg.go.dev/vuln/GO-2026-6859),
published on 2026-11-11: an HTTP/1 server using `MaxBytesReader` or
`MaxBytesHandler` can panic when its handler reads the request body while
writing the response header. GoPMgr runs no such server, and
`govulncheck` reports the advisory because `net/http` symbols are reachable
through interface calls. The blocking scan fails on any standard-library
finding, so `go.mod` now requires 1.27.4; CI and the release workflows
read the version from it. As with 1.27.3, only rebuilt executables carry
the fix. `debian/control` requires `golang-1.27-go (>= 1.27.4)` to match;
a distribution that still ships 1.27.3 cannot build the package offline
until it updates. Verified locally on macOS with the Go 1.27.4 toolchain:
`govulncheck` v1.9.0 reports no findings, and `make verify` passes.

Go 1.27.4 also fixes CVE-2026-97038 by refusing linker inputs that carry
LTO intermediate code, with no opt-out. `github.com/gorules/zen-go`
v0.20.0, the newest release, ships its Rust engine as prebuilt libraries
containing LLVM bitcode on every platform, so GoPMgr could not be built
with a fixed toolchain while it depended on it. The dependency was removed
on 2026-11-11 by the owner's decision. `internal/templates` now evaluates
the Launchpad rule table in Go on every platform, as Windows builds already
did; the two evaluators agreed on all 729 inputs compared before removal,
and those answers are replayed by the package's tests. The evaluator
supports exact-match rows and one final blank fallback row, and refuses a
table that uses any other JDM feature. This also removes a 21 MB prebuilt
third-party library per platform from the build.

### Go security baseline, 2026-12-09

Go 1.27.5 includes six standard-library security fixes:
CVE-2026-97053 (`net/http` HTTPS proxy HTTP/2 connection pooling),
CVE-2026-97044 (`net/http` IDNA label-length CPU exhaustion),
CVE-2026-97050 (`encoding/json` legacy error-reporting memory/CPU exhaustion),
CVE-2026-97048 and CVE-2026-97049 (`mime/multipart`, `net/http`,
`net/http/httputil` header/parameter memory pinning), and
CVE-2026-97047 (`net/http` server trailer deduplication).
`go.mod` now requires 1.27.5 so CI and release workflows select it, and
`debian/control` requires `golang-1.27-go (>= 1.27.5)` to match. CI's
`golangci-lint` pin moves from v2.15.0 to v2.16.0 (built with Go 1.27.5).
In the same update, direct and non-Wails `golang.org/x/*` and gRPC modules
move to their newest stable releases (`golang.org/x/crypto` v0.61.0,
`golang.org/x/mod` v0.44.0, `golang.org/x/sys` v0.51.0,
`google.golang.org/grpc` v1.85.1, `golang.org/x/net` v0.65.0,
`golang.org/x/term` v0.49.0, and `golang.org/x/text` v0.45.0), with
`third_party/GO-MODULE-NOTICES.txt` regenerated and no new modules or
license changes in the dependency graph. As with earlier toolchain updates,
only rebuilt executables carry the fixes.

## Core Go Dependencies

- `github.com/wailsapp/wails/v3` v3.2.0 (since 2026-12-28;
  [evidence](testing/wails-3-2-upgrade.md)): desktop application/services runtime.
  Since 3.2.0 it also links `github.com/ebitengine/purego` (Apache-2.0, macOS and
  Linux) and `golang.org/x/term` (BSD-3-Clause).
  The matching `@wailsio/runtime` npm package is pinned to 3.2.0; generated
  bindings feed the frontend `desktop-api` namespace and narrow event adapter.
- `github.com/mutecomm/go-sqlcipher/v4`: SQLCipher-capable SQLite driver
  registered through `internal/sqlitedriver`. The published module stopped at
  v4.4.2 (SQLCipher 4.4.2, SQLite 3.33.0), so it is replaced by the
  runtime-only copy in `third_party/go-sqlcipher`: the v4.4.2 Go bindings and
  LibTomCrypt provider, the SQLCipher 4.22.0 engine (SQLite 3.55.0; upgraded
  2026-11-10, refreshed 2026-12-23) and failed driver-transaction cleanup. The encrypted file format
  is unchanged; provenance, hashes, the rebuild steps and the refresh procedure
  are recorded in `third_party/go-sqlcipher/GOPMGR.md`. govulncheck cannot
  see this C code; its advisories, LibTomCrypt's included since 2026-12-07,
  are reviewed with `tools/engine-advisories`
  ([procedure](engineering/engine-advisories.md)).
- `golang.org/x/crypto` v0.62.0 (since 2026-12-21; v0.61.0 from 2026-12-09): Argon2id and PKCS#12 support. From
  2026-11-05 GoPMgr used the owner-approved upstream commit
  v0.58.1-0.20261009181718-2f1f834330b2, which separated the deprecated
  OpenPGP module and resolved GO-2026-5932, because no fixed stable tag
  existed ([compatibility and validation](engineering/xcrypto-advisory-plan.md)).
  v0.59.0 is that stable tag: the six x/crypto packages GoPMgr links
  (argon2, blake2b, md4, pkcs12 and its rc2, ripemd160) are byte-identical to
  the approved commit, no OpenPGP code returns, and the remaining differences
  are in packages GoPMgr does not link (mostly ssh). Checked 2026-11-16.
  v0.60.0 changes none of the packages GoPMgr imports (`argon2`, `pkcs12`):
  its changes are in `ssh`, `ssh/agent` and `nacl/box` (low-order public keys
  now refused), which GoPMgr does not link. v0.61.0 changes only `go.mod` and
  `go.sum` (bumping `x/net`, `x/sys`, and `x/term`); all Go source files in
  `x/crypto` are byte-identical to v0.60.0.
  Outside `go.mod` and `go.sum`, v0.62.0 changes only the `ssh` packages,
  which GoPMgr does not link.
- `golang.org/x/sys`: Windows `MoveFileEx` with replace-existing and
  write-through flags for atomic canonical-path publication after SQLCipher
  migration.
- `github.com/digitorus/pkcs7`: CMS/PKCS#7 parsing and OID support for
  PAdES-related code.
- `github.com/digitorus/timestamp`: BSD-2-Clause RFC 3161 request, token, and
  test-fixture primitives. `internal/rfc3161` adds GoPMgr's HTTPS, response
  binding, TSA certificate, size, redirect, and optional trust-root policy.
- `github.com/go-pdf/fpdf`: PDF generation (community-maintained continuation
  of the archived jung-kurt/gofpdf; see ADR-003).
- `github.com/gomutex/godocx`: DOCX generation.
- `github.com/xuri/excelize/v2`: XLSX generation (released v2.11.1).
- `github.com/rickar/cal/v2`: Country holiday calendars. An update can change
  past or future working days, so compare the supported countries day by day, as
  for [v2.1.38](testing/wails-3-2-upgrade.md#calendar-library-2138).
- `gonum.org/v1/gonum`: Numerical/statistical support.
- `gopkg.in/yaml.v3` and `github.com/pelletier/go-toml/v2`: build-time
  configuration parsing for `make config-check`. These parser packages are
  imported only by the `tools/config-check` command and are not linked into the
  GoPMgr desktop binary.
- `github.com/apache/arrow-go/v18`: the Parquet reader behind the Go-native
  analytics engine's Parquet import (`internal/analytics`), which replaced
  DuckDB on 2026-11-02
  ([decision](review/ADR-012-DUCKDB-RETIREMENT-OWNER-DECISION.md)). Apache
  Software Foundation, Apache-2.0; an indirect dependency before the change,
  through DuckDB. Making it a direct dependency links 17 modules into
  release binaries that were not linked before (see
  [Arrow's linked modules](#arrows-linked-modules-2026-11-02)).
- `google.golang.org/grpc` and `google.golang.org/protobuf` support the
  [ADR-010 G1-2 worker contract](design/adr-010-g1-implementation-plan.md#g1-2-wire-contract).
  The generated bindings compile in the contract checks.
  [G1-4](design/adr-010-g1-implementation-plan.md#g1-4-windows-pipe-listener)
  uses the existing `github.com/Microsoft/go-winio` pin for overlapped
  stream I/O after the Windows endpoint admits the expected worker.
  Desktop worker integration is a later slice.

Check `go.mod` for the authoritative version list.

### ADR-010 worker interop dependencies (G1-1, 2026-10-26)

Approved by the maintainer under OWN-11, with conditions
([P04-D2](review/ADR-010-G1-P04-authorization-decision.md)).
The full review is in
[adr-010-g1-dependency-review.md](interoperability/adr-010-g1-dependency-review.md).

**G1-1 evidence.** The dependency-only slice retained its modules with a
tagged compile pin. The application package set was identical with and
without that slice on the reviewed Linux, macOS and Windows builds. See
the corrections below for later application and contract imports.

**Modules a G1 build will compile** (the same on Linux, macOS and Windows):

| Module | Version | License | Status |
|---|---|---|---|
| `google.golang.org/grpc` | v1.86.0 (reviewed at v1.84.0; raised from v1.85.1, same license and NOTICE, no new modules in the graph) | Apache-2.0, with `NOTICE.txt` | New direct |
| `google.golang.org/protobuf` | v1.36.12 | BSD-3-Clause | New direct |
| `github.com/Microsoft/go-winio` | v0.6.4 | MIT | New direct |
| `google.golang.org/genproto/googleapis/rpc` | v0.0.0-20260921155816-b14227669459 (raised with grpc v1.86.0) | Apache-2.0 | New indirect (`google.rpc.Status`) |
| `golang.org/x/net` | v0.65.0 (raised 2026-12-09 with x/crypto v0.61.0) | BSD-3-Clause | Existing. **Keep at v0.62.0 or later** (GO-2026-6603, -6610, -6611, -6612, -6617; raised 2026-11-02 for GO-2026-6860 and -6866 in `x/net/html`, which govulncheck found imported but not called) |
| `golang.org/x/text` | v0.45.0 | BSD-3-Clause | Existing. **Keep at v0.41.0 or later** (GO-2026-6629) |
| `golang.org/x/sys` | v0.51.0 | BSD-3-Clause | Existing |

**Versions raised in the module graph.** These modules were already in
GoPMgr's graph, declared by `arrow-go` (through DuckDB) and by Wails, but
no GoPMgr package compiled them:

- go-winio: v0.6.2 → v0.6.4;
- grpc: v1.78.0 → v1.84.0;
- protobuf: v1.36.11 → v1.36.12;
- genproto/googleapis/rpc: 2025-10-29 → 2026-07-06;
- go-cmp: v0.6.0 → v0.7.0, needed only by grpc's own tests. GoPMgr's code
  still uses no go-cmp.

**Graph-only additions.** gRPC's `go.mod` declares 32 more modules that
GoPMgr never compiles, for xDS, OpenTelemetry, OAuth2 and Google Cloud.
They are in the module graph only, recorded in `go.sum` where Go needs
their `go.mod` hashes:

- `cel.dev/expr`;
- `cloud.google.com/go/auth`, `cloud.google.com/go/compute/metadata`;
- `github.com/GoogleCloudPlatform/opentelemetry-operations-go/detectors/gcp`;
- `github.com/cncf/xds/go`;
- `github.com/envoyproxy/go-control-plane` (with `/envoy` and
  `/ratelimit`), `github.com/envoyproxy/protoc-gen-validate`;
- `github.com/felixge/httpsnoop`, `github.com/go-jose/go-jose/v4`;
- `github.com/go-logr/logr`, `github.com/go-logr/stdr`,
  `github.com/golang/glog`;
- `github.com/golang/protobuf` (grpc's tests only);
- `github.com/google/s2a-go`;
- `github.com/googleapis/enterprise-certificate-proxy`,
  `github.com/googleapis/gax-go/v2`;
- `github.com/planetscale/vtprotobuf`, `github.com/sirupsen/logrus`,
  `github.com/spiffe/go-spiffe/v2`;
- `go.opentelemetry.io/auto/sdk`, `go.opentelemetry.io/contrib/...` (two
  modules), `go.opentelemetry.io/otel` (with `/metric`, `/sdk`,
  `/sdk/metric` and `/trace`);
- `golang.org/x/oauth2`;
- `google.golang.org/api`, `google.golang.org/genproto/googleapis/api`.

A G1 package that would start compiling any of these needs a new review.

**Historical verification at G1-1 (2026-10-26, before the v3 migration):**

- `go mod verify` passes.
- All 12 new `go.sum` lines match `sum.golang.org`.
- govulncheck v1.9.0 (symbol scan):
  - the pinned set, for linux, darwin and windows: none;
  - the default build (`-tags webkit2_41`): none in GoPMgr's code;
  - `-tags duckdb,webkit2_41`: none.
- govulncheck module scan: one advisory, GO-2026-5932 (`x/crypto/openpgp`
  is unmaintained). It predates this change, and GoPMgr does not call it.
- A program that links grpc, protobuf and go-winio builds bit-for-bit
  identically from two cold caches with `-trimpath`. Checked for
  linux/amd64, linux/arm64, darwin/arm64, windows/amd64 and windows/arm64.
- `reuse lint`: compliant.

**Release notices (current packaging).**

- gRPC and genproto are Apache-2.0, and gRPC ships a `NOTICE.txt`.
- Package scripts copy SQLCipher, font, Go-module and frontend notices.
  `scripts/verify-module-notices.sh` checks the binary's linked modules
  before packaging. See [LICENSES.md](../LICENSES.md).

**Correction, 2026-11-02.** grpc, protobuf and genproto/googleapis/rpc are now
linked into release binaries: Apache Arrow's `parquet/pqarrow` package imports
`arrow/flight`, which imports them. GoPMgr starts no gRPC server or client
through that path; the G1 transport work is unchanged.
- Before G1 ships, regenerate the Go-module notices for the resulting linked
  package set and qualify its native packages. Notices do not themselves
  authorize redistribution or satisfy the independent LC-GATE.
- Production G1 worker release integration is still pending.

**G1-2 generation and fixture inputs.** The Go contract imports the existing
grpc and protobuf modules. The pinned generator script checks
`com.google.protobuf:protoc:3.25.9` and
`io.grpc:protoc-gen-grpc-java:1.85.1` by checksum and verifies the Go
generator modules for `protoc-gen-go v1.36.12` and
`protoc-gen-go-grpc v1.6.2`. The Java code under `workers/`
compiles with Temurin 21 and Maven 3.9.11. It uses protobuf-java 3.25.9,
grpc-protobuf and grpc-stub 1.85.1, Maven Compiler Plugin 3.15.0, and
Maven Dependency Plugin 3.8.1. These are build and test inputs. GoPMgr
keeps the contract isolated from the desktop runtime until a later G1
integration slice.

**Fake worker.** `workers/fake-worker/`, which is for tests only, adds
`grpc-netty:1.85.1`. It includes the unclassified
`netty-transport-native-unix-common` artifact. The worker uses JDK NIO sockets
or the pipe bridge and runs in a runtime that the check script makes with the
same JDK's `jlink`. Production packaging has its own native-library
requirements below.

**Pipe bridge.** `workers/contract/` uses `netty-transport` 4.2.22.Final
(Apache-2.0) outside its tests. This is the approved "latest 4.2.x patch when
G1-8 starts", checked on Maven Central on 2026-12-23, and OSV listed no
advisory for it that day. Netty's own BOM gives every Netty module this
version, also those that gRPC brings, and the check script refuses a mix. No
released worker contains it yet. The G0 spike stays on 4.2.17.Final.

**Production Java worker dependencies approved for G1-8 (no worker is packaged yet):**

- grpc-java 1.85.1;
- Netty, the latest 4.2.x patch when G1-8 starts (4.2.22.Final). NIO only, with no
  epoll, kqueue or unix-common native libraries;
- protobuf-java 3.25.x;
- Temurin 21 LTS for jlink, and Maven 3.9.x, both pinned and
  checksum-verified as in the G0 toolchain script.

The dependency review §3 lists the artifacts.
`spikes/adr010-g0-transport/worker/pom.xml` belongs to the isolated transport
proof, not a shipped worker.

### ADR-012 DataFusion spike (archived)

The DF0 Rust workspace and its four Apache-2.0 source overrides (Zstd
remediation, see the [Zstd assessment](testing/adr-012-df0-zstd-assessment.md))
were never part of the application build. They were removed with the spike on
2026-11-09 and are preserved at the tag `archive/adr012-datafusion-spike`
([DF0-G report](testing/adr-012-df0-g-report.md)). No Rust dependency is
part of GoPMgr today.

## Frontend Dependencies

Runtime:

- `chart.js`: Chart rendering in the frontend.
- `read-excel-file`: `.xlsx` parsing for the Sigma data import. Replaced
  the npm `xlsx` (SheetJS) package (commit `8d58828`), which was frozen
  at 0.18.5 with unpatched prototype-pollution and ReDoS CVEs — a
  permanent Dependabot dead-end since SheetJS ships fixes only via their
  own CDN, not npm. No ADR exists for this swap; legacy binary `.xls` is
  no longer supported as a result (`.xlsx`-only).

Development:

- Svelte 5, Vite 8, TypeScript 6 and 7, svelte-check, ESLint 10,
  eslint-plugin-svelte 3, Tailwind CSS 4, PostCSS, and
  `@tailwindcss/postcss`.

Check `frontend/package.json` for the authoritative version list.

### Advisory review, 2026-10-11

The frontend lockfile resolves `source-map-js` 1.2.2 and
`postcss-selector-parser` 7.1.6, removing the resolved package versions
listed by GHSA-68fv-2mgg-jv7q and GHSA-rj75-hqrm-r3gf without changing
manifest ranges. These are transitive
build/test/lint dependencies, not evidence of a desktop request-path exploit.
`npm --prefix frontend audit` checks the resolved dependency graph; it does
not inventory code embedded in published bundles. Magicast 0.5.4, used by
Vitest coverage tooling, still embeds source-map-js 1.2.1. The published
Magicast 0.5.5 bundle also contains that copy. Its attacker-controlled
indexed-map reachability has not been established; do not claim this copy
was fixed by refreshing the separately resolved package.

Vite 8.3.2 also embeds postcss-selector-parser 7.1.1 in its CSS Modules
pipeline. The published Vite 8.3.3 and 8.3.4 bundles retain the quadratic
index searches. Attacker-controlled CSS Modules therefore retain the
reported CPU-exhaustion path; a resolved-package refresh or override does
not replace that embedded code. No desktop request-path exploit was
established. Check the published bundle and exercise Vite's `.module.css`
pipeline before claiming an eventual fix. On 2026-11-09 the Vite 8.3.6 build
chunk (`dist/node/chunks/build.js`) names an embedded
`postcss-selector-parser@7.1.6`, the release the lockfile already resolves.
That is evidence of a version change in the bundle only; the `.module.css`
pipeline was not exercised.

The former Excelize v2.11.0 pin was affected by 15 package-level advisories
in the 2026-10-11 GitHub snapshot. The stable release list still ends at
v2.11.0. To include those upstream fixes, GoPMgr deliberately pins
`v2.11.1-0.20261003002531-6258dcebc4e2`, the immutable
[upstream revision](https://github.com/qax-os/excelize/commit/6258dcebc4e2a2aed985c38a08098dfd908521d1)
identified by the newest of those advisories. This is a pre-stable
pseudo-version, not a released v2.11.1. Its Go 1.26 minimum is satisfied by
the then-current Go 1.27.2 pin. It also raises `mscfb` to 1.0.8, `efp` to
0.0.2, `x/image` to 0.44.0, and `x/net` to 0.59.0.

This revision changes automatic float writing to 15 significant digits.
The schedule exporter therefore writes Go's shortest round-trip decimal
representation through `SetCellDefault` for all six finite numeric columns,
retaining numeric cells without the automatic truncation. Only formatted
floats reach this API, never user text. NaN and infinity retain text cells;
IDs/titles remain strings and Critical remains boolean. Raw worksheet XML
tests detect truncation independently of Excelize's reader, alongside
sheet/order/metadata/formula checks. A separate
regression verifies overflowing column rejection with valid boundary controls;
it does not independently exercise all 15 advisory fixes. GitHub alert closure
requires a dependency refresh after publication and is separate evidence.

GoPMgr's production Excelize caller constructs new XLSX exports with internal
sheet and cell coordinates; it does not open supplied workbooks or evaluate
formulas. Sigma XLSX import instead uses `read-excel-file/browser`. The prior
reachability review did not demonstrate a production route to the reported
malformed-workbook or uncontrolled-coordinate sinks. This is not a claim
that Excelize is universally safe. Reassess before adding an Excelize import
path.

**Released v2.11.1 (2026-11-09).** The pseudo-version above is replaced by
the released v2.11.1 (published 2026-11-02), which contains that revision:
it is 13 commits ahead and none behind. The added commits fix formula
functions, add read APIs (`GetShapes`, `GetEmbeddedObjects`), normalize
negative zero, and correct EDATE and early-1900 dates; GoPMgr calls none of
the changed functions. It requires Go 1.26 and moves `mscfb` to 1.0.9. Its
`efp` dependency is now the pre-release
`v0.0.3-0.20260924042702-217b81952dec`, which v2.11.1 itself requires. The
exporter's raw worksheet XML tests, including the negative-zero and
15-digit cases, pass unchanged with v2.11.1.

### Advisory review, 2026-11-09

Two open Dependabot alerts concern development-only packages in
`frontend/package-lock.json`; neither ships in the application bundle.

- **minimatch 10.2.6, GHSA-g3hv-75wg-m249 (medium).** Pattern amplification
  needs `optimizationLevel` 2 or higher. minimatch defaults to 1, and neither
  ESLint 10.14.0 nor typescript-eslint 8.72.1 sets the option; the patterns
  they match come from this repository's own lint and TypeScript
  configuration. The only fix is minimatch 11.0.1, outside the `^10` range
  that ESLint, `@eslint/config-array` and typescript-eslint declare. An
  override would run those packages against an untested major version, so
  none is applied. Refresh the lockfile when ESLint or typescript-eslint
  accept minimatch 11.
- **deepmerge 4.3.1, GHSA-gcqx-w48m-w2h4 (low).** Pulled in by
  `@sveltejs/vite-plugin-svelte` 7.3.1 to merge build configuration. No
  patched version exists. Recorded earlier in
  [read-only project access](testing/read-only-project-access.md).

No suppression or alert dismissal was made; closing the alerts requires the
upstream releases above.

### Advisory review, 2026-12-04

The lint and TypeScript tooling now accept minimatch 11. Its resolved
development package moved from 11.0.9 to 11.0.10 for
[GHSA-3924-r96c-gp9w](https://github.com/advisories/GHSA-3924-r96c-gp9w).
The declared dependency ranges already allow the patch, so the update
changes only the lockfile entry. A clean install and both the full and
production-only npm audits passed.

The earlier deepmerge advisory
[GHSA-gcqx-w48m-w2h4](https://github.com/advisories/GHSA-gcqx-w48m-w2h4)
was withdrawn by GitHub on 2026-11-16.

### Advisory review, 2026-12-05

In `frontend/`, `npm audit` and `npm audit --omit=dev --audit-level=high`
both reported zero vulnerabilities. The second command is `make frontend-audit`,
and the verify job runs it. A development-only advisory stays outside that
gate. Recorded on Ubuntu 24.04.5 with npm 10.9.9, against the lockfile at
`d966c760`. The lockfile did not change in the change that added the gate.

### Updates and advisory review, 2026-12-07

Every frontend package is at its newest release except TypeScript, held at
6.0.3: TypeScript 7.0.2 is outside the supported peer range of svelte-check
4.7.9 (`^5 || ^6`) and typescript-eslint 8.75.0 (`<6.1.0`). Move to it when
both accept it. `@typescript-eslint/parser`'s floor now matches the plugin's.
After the update, `npm audit` and `make frontend-audit` reported zero
vulnerabilities (macOS 27.2.1, npm 12.0.2).

### Advisory review, 2026-12-16

The development-only semver package, which the ESLint and Svelte lint
parsers use, moved from 7.8.5 to 7.8.6 for
[GHSA-rfgr-cjwv-66j6](https://github.com/advisories/GHSA-rfgr-cjwv-66j6), a
regular-expression denial of service in range parsing. Its dependents declare
`^7.6.3` or later, so only the lockfile entry changed. Afterwards `npm audit`
and `make frontend-audit` reported zero vulnerabilities (macOS 27.3, npm
12.0.2).

### Advisory review, 2026-12-23

- **postcss-selector-parser 7.1.7, GHSA-67xj-gfww-g738 (medium).** Parsing a
  long selector takes quadratic time. Only `svelte-eslint-parser` uses the
  package, for linting this repository's own files, and it does not ship in the
  application. The lockfile now resolves 7.2.1 (fixed since 7.1.8), within the
  range that the parser declares. This version no longer needs `cssesc`. The
  copy inside Vite's own bundle, described above, is not changed by this.

### Advisory review, 2026-12-29

minimatch moved from 11.0.10 to 11.0.31 for
[GHSA-p9q2-3w37-w9wr](https://github.com/advisories/GHSA-p9q2-3w37-w9wr)
(medium, fixed in 11.0.25): comparing patterns could take very long. Only the
lint and TypeScript tooling uses it, with patterns from this repository, and it
is not in the application. With it came brace-expansion 5.1.6 and
`@isaacs/nonrecursive-glob-match` 1.1.14. The licenses are unchanged, none of
the three has an install script, `npm audit` reports nothing, and the registry
signatures of all packages verify. ESLint checks the same files as before and
reports nothing.

### TypeScript 7 beside TypeScript 6, 2026-12-21

TypeScript 7.1.2 is installed as `@typescript/native`, an npm alias of
`typescript`, next to `typescript` 6.0.3. typescript-eslint 8.76.0 still needs
the TypeScript 6 API and declares `<6.1.0`, so replacing `typescript` breaks
`npm ci` and lint. svelte-check 4.8.1 documents this layout for its `--tsgo`
mode, which reads `.svelte` files through `@sveltejs/ts-content-mapper`,
registered in `frontend/tsconfig.json`.

svelte-check calls its TypeScript 7 support experimental, so
`npm --prefix frontend run check` and `make frontend-stability` run both
compilers and require both to be clean. All three packages are development
tools and are not in the application bundle.

`.github/dependabot.yml` ignores new `typescript` majors while this holds.
When typescript-eslint accepts TypeScript 7, make `typescript` 7 the only
compiler and remove the alias, the `check:ts6` script and that ignore rule.

## External Tools

Some gates use optional or required tools outside Go/npm:

- `reuse`: REUSE/SPDX license checks.
- `veraPDF`, Docker with the veraPDF image, or Java to run the SHA-256-pinned
  veraPDF 1.30.4 installer the gate downloads: strict PDF/A-2u validation.
  The selected CLI or Docker command must report that exact version and return
  success for each sample. See [version checks and recovery](engineering/verapdf-provenance.md).
- `jq`: required by `make verify` for the tests of
  `scripts/restart-mac-check.sh`. macOS and GitHub's Ubuntu images include it.
- `qpdf`: PDF syntax validation in external PAdES checks.
- `pdfsig`: Poppler signature validation in external PAdES checks.
- `openssl`: CMS ASN.1 and detached signature verification.
- `dss-validation-tool`: DSS PAdES baseline classification when
  installed.
- `wails3` v3.2.0: development server, generated bindings, and reviewed native
  build tasks through `scripts/wails-build.sh`.
- `nfpm` v2.47.0: builds the Linux `.deb` and `.rpm` packages from
  `build/linux/nfpm.yaml`.
- `hdiutil`: the built-in macOS release path for the `.dmg`. `create-dmg`
  remains an optional local-only presentation path when
  `GOPMGR_FANCY_DMG=1`; the tag workflow does not install or enable it.
- NSIS (`makensis`) 3.12.0: the pinned Windows installer compiler consumed
  by `scripts/package-windows.sh`. Local NSIS 3.13 source/macro compilation
  and fixture checks are separate from release-pinned-tool and native
  installer lifecycle qualification, which remain release gates.
- `ripgrep` (`rg`): required by release-scope and packaging source contracts;
  the tag preflight installs and discovers it explicitly instead of depending
  on the current hosted-runner image.

On 2026-12-07 two installer tools were held below their newest releases.
nfpm v2.49.0 (2026-11-12) fixes two nfpm advisories (GHSA-cfgx-mprf-xh64,
GHSA-839m-5qhj-w4rm) that need an attacker-controlled package configuration or
an SRPM build; GoPMgr uses its own `build/linux/nfpm.yaml` and builds no SRPM.
v2.48.0 replaced nfpm's RPM writer, so moving the pin needs `.deb`/`.rpm`
install, upgrade and remove qualification on Ubuntu 26.04 first. NSIS 3.13 is
available against the 3.12.0 pin; it waits for the pending Windows installer
qualification.

`scripts/release-tool-versions.env` is the version record for installer tools
that are fetched by the tag workflow. `make installer-tool-pins` verifies the
workflow, the record, and local Linux packaging guidance as one contract.
GoPMgr tracks `build/windows/installer/project.nsi`, `info.json`, and the
application manifest. The v3 wrapper generates the application icon/resource
from those owned inputs. `scripts/package-windows.sh` uses the pinned CLI to
generate `wails_tools.nsh` in private staging and a fresh WebView2 bootstrapper
beside the owned `project.nsi`; no upstream template overwrites product policy.
It passes the binary architecture explicitly to NSIS. The earlier v2 flow
placed the bootstrapper under `tmp/`; that layout is historical. Qualify the
release-pinned NSIS compiler and native install/upgrade/remove before release.

`make check-release` is strict where release correctness requires proof.
If a required validator is missing, install the tool rather than
weakening the release claim.

## Dependency Change Rules

1. Read the current code path before adding a dependency.
2. Prefer standard library or existing dependencies when they are
   adequate.
3. Avoid dependencies that duplicate existing project abstractions.
4. For security-sensitive dependencies, inspect maintenance status,
   licenses, native build requirements, and release packaging impact.
5. Run `go mod tidy` or npm install only when dependency metadata should
   actually change.
6. Verify with focused tests plus the relevant release gates.
7. After any `go.mod` change, including Dependabot updates, run
   `make module-notices` and commit the regenerated
   `third_party/GO-MODULE-NOTICES.txt`. Its diff shows every license text
   that changes. `make verify` fails until the file is current; see
   [LICENSES.md](../LICENSES.md#go-module-notices-in-release-packages).
8. DuckDB was retired on 2026-11-02. Do not add it, or any of its binding
   modules, back: `scripts/verify-module-notices.sh` fails a release binary
   that links one (see [LICENSES.md](../LICENSES.md#duckdb-retired)).
9. After a frontend dependency change, or a new import of an npm package,
   run `make frontend-notices` and commit the regenerated
   `third_party/FRONTEND-NOTICES.txt`; `make verify` fails until it is
   current. See [LICENSES.md](../LICENSES.md#frontend-package-notices).
10. After any change to `go.mod`, the bundled npm packages or the embedded
    fonts and colour profile, run `make sbom-check`. Add or remove the
    matching reviewed entries in `tools/sbom/components.json` (license as
    declared, producer as the license file names it); `make verify` fails
    until they match. See [SBOM.md](SBOM.md).
11. After any `go.mod` change, run `make linked-modules-check`. Two spikes
    (`spikes/adr010-s0-baseline` and `spikes/wails-v3-shell`) replace
    `gopmgr` with this checkout, so a raised version here can leave their own
    `go.mod` and `go.sum` behind. If the check fails, run
    `GOWORK=off go mod tidy` in the module it names. `make verify` runs the
    check. It resolves packages and tests; it does not compile them.

The notices generator reads Go's LICENSE and PATENTS from `GOROOT`. For a
Homebrew-style `libexec` GOROOT, a missing file may be read from that same
installation's parent directory. Existing root files take precedence;
unreadable, empty or invalid text remains an error rather than triggering
fallback. License selection does not change the linked-module inventory.

For SQLCipher specifically, remember that the selected driver owns the
SQLite implementation in the binary. Driver changes need encryption
tests, migration tests, build checks, packaging review, old-file fixture tests,
a repair page sweep and the WAL-reset regression when the embedded SQLite core
changes. Do not remove the local
replacement until an upstream driver release containing both corrections passes
the COMMIT/ROLLBACK regressions and the same encrypted-file interchange checks.

## SQLite 3.55.0 and x/crypto v0.60.0 analysis, 2026-12-07

**Since then:** SQLite 3.55.0 was adopted on 2026-12-23 with SQLCipher 4.22.0
([evidence](testing/sqlcipher-4-22-upgrade.md), which includes the repair and
restore checks asked for below). The analysis below is as written on 2026-12-07.

**SQLite 3.55.0** (released 2026-12-07) is not adopted. GoPMgr's engine is
SQLCipher's amalgamation, so a SQLite release arrives only in a SQLCipher
release; the newest, 4.21.0 (2026-12-01), carries 3.54.1 and was adopted
instead ([evidence](testing/sqlcipher-4-21-upgrade.md)). Taking 3.55.0 sooner
would mean merging SQLite into SQLCipher locally, which the owner declined.
3.55.0's notes list no CVE; its fixes are described only as many obscure bugs
found by AI tools. Against GoPMgr's code:

| 3.55.0 change | GoPMgr |
|---|---|
| `integrity_check` reports surplus partial-index entries; `quick_check` checks WITHOUT ROWID key order | Applies: repair runs `integrity_check`, and `idx_scenarios_one_active` is a partial index. A file accepted today may be reported damaged after the upgrade; test repair and the restore checks against it then |
| DDL refused while another statement is writing the same table, or during re-entrant prepare | Check when adopting: run the schema-migration and restore tests, which issue DDL, under the new engine |
| Defensive mode refuses `CREATE INDEX` on shadow tables | No effect: defensive mode is on, but GoPMgr creates no virtual tables |
| `sqlite3_serialize` returns NULL on I/O error; MMAP ceiling default 64 GiB | Not used: no serialize, no `mmap_size` |
| JSON big integers, FTS5 secure-delete error, R-Tree precision, `printf` `#` width, RENAME COLUMN fixes, `SQLITE_LIMIT_CTES`, expression depth counting subqueries | Not used by GoPMgr's SQL (no JSON functions, FTS5, R-Tree, SQL `printf`, RENAME COLUMN or recursive CTEs) |
| CLI `.if` / `.safe`, `dbdump.c` and `vtshim.c` removed | Not shipped: GoPMgr links the library only |

Adopt it with the first SQLCipher release that carries it, following
`third_party/go-sqlcipher/GOPMGR.md`.

**golang.org/x/crypto v0.60.0** (2026-12-04, now required) changes `ssh`
(host-key check on re-key, `ssh-mldsa44-ed25519`), `nacl/box` (rejects
low-order keys) and the `x509roots` bundle. GoPMgr imports only `argon2` and
`pkcs12`, which are unchanged, so its behaviour does not change. It raised
`golang.org/x/net` to v0.63.0.

## Decompression advisory repair, 2026-11-06

The selected Brotli v1.2.7 and compress v1.20.2 tags meet the fixed boundaries
for GO-2026-6888 and GO-2026-6865. The baseline scan reported called symbols;
these are not module-only findings. The two-version repair preserves the
existing Parquet codecs and application formats. See the
[repair plan, regression evidence and limits](engineering/decompression-advisory-repair.md).
These minimum-fixed tags deliberately exclude newer patch releases pending
separate maintenance; do not treat this dated repair as permanent clearance.

## Arrow's linked modules (2026-11-02)

Replacing DuckDB with a Go-native engine made `github.com/apache/arrow-go/v18`
a direct dependency, for Parquet import only. Its `parquet/pqarrow` package
links these modules into every release binary; the versions are those in
`go.mod`. Several (brotli, Thrift, xxhash and others) were not listed in
`go.mod` before the change. Since arrow-go 18.8.0 (2026-11-09) the Snappy
page codec comes from `klauspost/compress`, and `github.com/golang/snappy` and
`golang.org/x/xerrors` are no longer linked.

| Module | License (as declared) | Linked because |
|---|---|---|
| `github.com/apache/arrow-go/v18` | Apache-2.0 | Arrow arrays and the Parquet reader |
| `github.com/apache/thrift` | Apache-2.0 | Parquet file metadata encoding |
| `github.com/google/flatbuffers` | Apache-2.0 | Arrow schema encoding |
| `github.com/klauspost/compress` | BSD-3-Clause AND Apache-2.0 AND MIT | zstd, gzip and Snappy page codecs |
| `github.com/klauspost/cpuid/v2` | MIT | CPU feature detection for those codecs |
| `github.com/pierrec/lz4/v4` | BSD-3-Clause | LZ4 page codec |
| `github.com/andybalholm/brotli` | MIT | Brotli page codec |
| `github.com/cespare/xxhash/v2`, `github.com/zeebo/xxh3` | MIT; BSD-2-Clause | Parquet hashing |
| `github.com/goccy/go-json` | MIT | Arrow's JSON helpers |
| `golang.org/x/exp`, `golang.org/x/sync` | BSD-3-Clause | Arrow internals |
| `google.golang.org/grpc`, `google.golang.org/protobuf`, `google.golang.org/genproto/googleapis/rpc` | Apache-2.0; BSD-3-Clause; Apache-2.0 | `arrow/flight`, imported by `pqarrow`; already approved under ADR-010 G1 |

`github.com/go-viper/mapstructure/v2` and the five DuckDB modules left the
release binaries. Historical review evidence (2026-11-02, before Wails v3):

- `govulncheck` v1.1.4 (symbol scan, `-tags webkit2_41`): no vulnerability
  reachable from GoPMgr's code; the one module-level advisory is the existing
  GO-2026-5932 in `x/crypto`.
- Licenses and producers come from each module's own license files and are
  recorded in `tools/sbom/components.json`; their texts are in
  `third_party/GO-MODULE-NOTICES.txt` (`make module-notices`).
- A Parquet file is read only through the handle the import already checked.
  A 512 MiB cap bounds allocations routed through Arrow, including its page
  buffers; it does not cover every allocation inside a compression codec.
