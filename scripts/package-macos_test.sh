#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

fail() {
	echo "FAIL: $*" >&2
	exit 1
}

backup_root="$(mktemp -d "${TMPDIR:-/tmp}/gopmgr-package-macos-test.XXXXXX")"
stub_bin="$backup_root/bin"
mkdir -p "$stub_bin"

restore_path() {
	local path="$1"
	local backup="$2"
	rm -rf "$path"
	if [ -e "$backup" ]; then
		mv "$backup" "$path"
	fi
}

cleanup() {
	restore_path "$ROOT/build/bin" "$backup_root/build-bin.backup"
	restore_path "$ROOT/build/packages" "$backup_root/build-packages.backup"
	rm -rf "$backup_root"
}
trap cleanup EXIT

if [ -e build/bin ]; then
	mv build/bin "$backup_root/build-bin.backup"
fi
if [ -e build/packages ]; then
	mv build/packages "$backup_root/build-packages.backup"
fi

mkdir -p build/bin/gopmgr.app/Contents/MacOS build/packages
printf 'fake app binary\n' >build/bin/gopmgr.app/Contents/MacOS/gopmgr
chmod +x build/bin/gopmgr.app/Contents/MacOS/gopmgr
mkdir -p build/bin/AAA-unrelated.app/Contents/MacOS
printf 'unrelated binary\n' >build/bin/AAA-unrelated.app/Contents/MacOS/unrelated
chmod +x build/bin/AAA-unrelated.app/Contents/MacOS/unrelated
cat >build/bin/gopmgr.app/Contents/Info.plist <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"
	"http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key>
	<string>GoPMgr</string>
</dict>
</plist>
PLIST

# Exercise the actual release workflow selection with an unrelated app first.
darwin_case="$(awk '/darwin\/arm64\) exe=/ {print; exit}' .github/workflows/release.yml)"
[ -n "$darwin_case" ] || fail 'missing macOS SBOM inventory selection'
selected="$(bash -c "case darwin/arm64 in $darwin_case esac; printf '%s' \"\$exe\"")"
[ "$selected" = build/bin/gopmgr.app/Contents/MacOS/gopmgr ] || fail "SBOM inventory selected $selected"
mounted_selection="$(awk '/exe=.*mounted.*Contents\/MacOS\/gopmgr/ {print; exit}' .github/workflows/release.yml)"
[ -n "$mounted_selection" ] || fail 'missing mounted macOS SBOM selection'
mkdir -p "$backup_root/mounted/AAA-unrelated.app" "$backup_root/mounted/GoPMgr.app"
selected="$(mounted="$backup_root/mounted" bash -c "$mounted_selection; printf '%s' \"\$exe\"")"
[ "$selected" = "$backup_root/mounted/GoPMgr.app/Contents/MacOS/gopmgr" ] || fail "mounted SBOM selected $selected"

cat >"$stub_bin/codesign" <<'STUB'
#!/bin/bash
set -euo pipefail
app="${!#}"
case " $* " in
 *" --verify "*)
  [ "${FAIL_CODESIGN_VERIFY:-0}" != 1 ] || exit 41
  [ -f "$app/.fixture-signed" ] || exit 42
  ;;
 *)
  [ "${FAIL_CODESIGN_SIGN:-0}" != 1 ] || exit 43
  [ -s "$app/Contents/Resources/Licenses/frontend.txt" ] || exit 44
  touch "$app/.fixture-signed"
  ;;
esac
STUB
chmod +x "$stub_bin/codesign"

cat >"$stub_bin/create-dmg" <<'STUB'
#!/bin/bash
set -euo pipefail
# Record that create-dmg was invoked so tests can assert it is opt-in.
: > "${CREATE_DMG_SENTINEL:-/dev/null}"
previous=""
current=""
for arg in "$@"; do
	previous="$current"
	current="$arg"
done
outfile="$previous"
srcfolder="$current"

if [ -z "$outfile" ] || [ -z "$srcfolder" ]; then
	echo "create-dmg stub: missing output/source arguments" >&2
	exit 1
fi
if ! grep -q 'fake app binary' "$srcfolder/GoPMgr.app/Contents/MacOS/gopmgr"; then
 echo 'packaged an unrelated bundle' >&2; exit 1
fi
if [ ! -f "$srcfolder/GoPMgr.app/.fixture-signed" ]; then
 echo "packaged bundle was not signed after adding notices" >&2; exit 1
fi
if [ ! -d "$srcfolder/GoPMgr.app" ]; then
	echo "create-dmg stub: source folder lacks GoPMgr.app: $srcfolder" >&2
	exit 1
fi
if [ ! -s "$srcfolder/GoPMgr.app/Contents/Resources/Licenses/go-sqlcipher.txt" ]; then
	echo "create-dmg stub: app lacks SQLCipher notices: $srcfolder" >&2
	exit 1
fi
for marker in "2011 The Go Authors" "2014 Yasuhiro Matsumoto" "2019 G.J.R. Timmer" "2025, ZETETIC LLC" "2018 segment.com"; do
	if ! grep -Fq "$marker" "$srcfolder/GoPMgr.app/Contents/Resources/Licenses/go-sqlcipher.txt"; then
		echo "create-dmg stub: SQLCipher notices lack $marker" >&2
		exit 1
	fi
done
for marker in "IBM Corp." "Adobe" "SIL OPEN FONT LICENSE"; do
	if ! grep -Fq "$marker" "$srcfolder/GoPMgr.app/Contents/Resources/Licenses/fonts.txt" 2>/dev/null; then
		echo "create-dmg stub: app lacks font notices with $marker" >&2
		exit 1
	fi
done
if ! cmp -s "$srcfolder/GoPMgr.app/Contents/Resources/Licenses/go-modules.txt" "${GO_MODULE_NOTICES:?}"; then
	echo "create-dmg stub: app lacks an exact copy of the Go module notices" >&2
	exit 1
fi
if [ -e "$srcfolder/GoPMgr.app/Contents/Resources/Licenses/duckdb-native.txt" ]; then
	echo "create-dmg stub: app still ships DuckDB native notices, though DuckDB is retired" >&2
	exit 1
fi
if ! cmp -s "$srcfolder/GoPMgr.app/Contents/Resources/Licenses/frontend.txt" "${FRONTEND_NOTICES:?}"; then
	echo "create-dmg stub: app lacks an exact copy of the frontend package notices" >&2
	exit 1
fi
if ! cmp -s "$srcfolder/GoPMgr.app/Contents/Resources/Licenses/GoPMgr.txt" "${GOPMGR_LICENSE:?}"; then
	echo "create-dmg stub: app lacks an exact copy of GoPMgr's own license (LICENSES/GPL-3.0-or-later.txt)" >&2
	exit 1
fi
if [ -d "$srcfolder/Contents" ]; then
	echo "create-dmg stub: source folder points at app bundle contents: $srcfolder" >&2
	exit 1
fi

mkdir -p "$(dirname "$outfile")"
printf 'stub create-dmg\n' > "$outfile"
STUB
chmod +x "$stub_bin/create-dmg"

cat >"$stub_bin/hdiutil" <<'STUB'
#!/bin/bash
set -euo pipefail
srcfolder=""
outfile=""
while [ "$#" -gt 0 ]; do
	case "$1" in
		-srcfolder)
			shift
			srcfolder="$1"
			;;
		*.dmg)
			outfile="$1"
			;;
	esac
	shift
done

if [ -z "$srcfolder" ]; then
	echo "hdiutil stub: missing -srcfolder" >&2
	exit 1
fi
if [ -z "$outfile" ]; then
	echo "hdiutil stub: missing output dmg path" >&2
	exit 1
fi
if ! grep -q 'fake app binary' "$srcfolder/GoPMgr.app/Contents/MacOS/gopmgr"; then
 echo 'packaged an unrelated bundle' >&2; exit 1
fi
if [ ! -f "$srcfolder/GoPMgr.app/.fixture-signed" ]; then
 echo "packaged bundle was not signed after adding notices" >&2; exit 1
fi
if [ ! -d "$srcfolder/GoPMgr.app" ]; then
	echo "hdiutil stub: DMG root lacks GoPMgr.app: $srcfolder" >&2
	exit 1
fi
if [ ! -s "$srcfolder/GoPMgr.app/Contents/Resources/Licenses/go-sqlcipher.txt" ]; then
	echo "hdiutil stub: app lacks SQLCipher notices: $srcfolder" >&2
	exit 1
fi
for marker in "2011 The Go Authors" "2014 Yasuhiro Matsumoto" "2019 G.J.R. Timmer" "2025, ZETETIC LLC" "2018 segment.com"; do
	if ! grep -Fq "$marker" "$srcfolder/GoPMgr.app/Contents/Resources/Licenses/go-sqlcipher.txt"; then
		echo "hdiutil stub: SQLCipher notices lack $marker" >&2
		exit 1
	fi
done
for marker in "IBM Corp." "Adobe" "SIL OPEN FONT LICENSE"; do
	if ! grep -Fq "$marker" "$srcfolder/GoPMgr.app/Contents/Resources/Licenses/fonts.txt" 2>/dev/null; then
		echo "hdiutil stub: app lacks font notices with $marker" >&2
		exit 1
	fi
done
if ! cmp -s "$srcfolder/GoPMgr.app/Contents/Resources/Licenses/go-modules.txt" "${GO_MODULE_NOTICES:?}"; then
	echo "hdiutil stub: app lacks an exact copy of the Go module notices" >&2
	exit 1
fi
if [ -e "$srcfolder/GoPMgr.app/Contents/Resources/Licenses/duckdb-native.txt" ]; then
	echo "hdiutil stub: app still ships DuckDB native notices, though DuckDB is retired" >&2
	exit 1
fi
if ! cmp -s "$srcfolder/GoPMgr.app/Contents/Resources/Licenses/frontend.txt" "${FRONTEND_NOTICES:?}"; then
	echo "hdiutil stub: app lacks an exact copy of the frontend package notices" >&2
	exit 1
fi
if ! cmp -s "$srcfolder/GoPMgr.app/Contents/Resources/Licenses/GoPMgr.txt" "${GOPMGR_LICENSE:?}"; then
	echo "hdiutil stub: app lacks an exact copy of GoPMgr's own license (LICENSES/GPL-3.0-or-later.txt)" >&2
	exit 1
fi
if [ ! -L "$srcfolder/Applications" ]; then
	echo "hdiutil stub: DMG root lacks Applications symlink: $srcfolder" >&2
	exit 1
fi
if [ "$(readlink "$srcfolder/Applications")" != "/Applications" ]; then
	echo "hdiutil stub: Applications symlink has wrong target" >&2
	exit 1
fi

mkdir -p "$(dirname "$outfile")"
printf 'stub dmg\n' > "$outfile"
STUB
chmod +x "$stub_bin/hdiutil"

sentinel="$backup_root/create-dmg-called"

# Case 1: default (no GOPMGR_FANCY_DMG). hdiutil is used even though a working
# create-dmg is on PATH; create-dmg must NOT be invoked.
rm -f "$sentinel"
output="$(PATH="$stub_bin:$PATH" CREATE_DMG_SENTINEL="$sentinel" GO_MODULE_NOTICES="$ROOT/third_party/GO-MODULE-NOTICES.txt" FRONTEND_NOTICES="$ROOT/third_party/FRONTEND-NOTICES.txt" GOPMGR_LICENSE="$ROOT/LICENSES/GPL-3.0-or-later.txt" GOPMGR_PACKAGE_LAYOUT_TEST=1 VERSION=test-default bash scripts/package-macos.sh 2>&1)" || {
	printf '%s\n' "$output" >&2
	fail "package-macos default (hdiutil) layout failed"
}
case "$output" in
*"build/packages/GoPMgr-test-default-arm64.dmg"*) ;;
*)
	printf '%s\n' "$output" >&2
	fail "package-macos did not report the expected default DMG path"
	;;
esac
if [ ! -f build/packages/GoPMgr-test-default-arm64.dmg ]; then
	fail "package-macos did not create the expected default DMG artifact"
fi
if [ -f "$sentinel" ]; then
	fail "package-macos invoked create-dmg by default; it must be opt-in (GOPMGR_FANCY_DMG=1)"
fi

# Case 2: opt-in fancy layout uses create-dmg when it succeeds.
rm -f "$sentinel"
output="$(PATH="$stub_bin:$PATH" CREATE_DMG_SENTINEL="$sentinel" GOPMGR_FANCY_DMG=1 GO_MODULE_NOTICES="$ROOT/third_party/GO-MODULE-NOTICES.txt" FRONTEND_NOTICES="$ROOT/third_party/FRONTEND-NOTICES.txt" GOPMGR_LICENSE="$ROOT/LICENSES/GPL-3.0-or-later.txt" GOPMGR_PACKAGE_LAYOUT_TEST=1 VERSION=test-create-dmg bash scripts/package-macos.sh 2>&1)" || {
	printf '%s\n' "$output" >&2
	fail "package-macos create-dmg layout failed"
}
case "$output" in
*"build/packages/GoPMgr-test-create-dmg-arm64.dmg"*) ;;
*)
	printf '%s\n' "$output" >&2
	fail "package-macos did not report the expected create-dmg artifact path"
	;;
esac
if [ ! -f build/packages/GoPMgr-test-create-dmg-arm64.dmg ]; then
	fail "package-macos did not create the expected create-dmg artifact"
fi
if [ ! -f "$sentinel" ]; then
	fail "package-macos did not invoke create-dmg under GOPMGR_FANCY_DMG=1"
fi

# Case 3: opt-in fancy layout falls back to hdiutil when create-dmg fails.
cat >"$stub_bin/create-dmg" <<'STUB'
#!/bin/bash
exit 127
STUB
chmod +x "$stub_bin/create-dmg"

output="$(PATH="$stub_bin:$PATH" GOPMGR_FANCY_DMG=1 GO_MODULE_NOTICES="$ROOT/third_party/GO-MODULE-NOTICES.txt" FRONTEND_NOTICES="$ROOT/third_party/FRONTEND-NOTICES.txt" GOPMGR_LICENSE="$ROOT/LICENSES/GPL-3.0-or-later.txt" GOPMGR_PACKAGE_LAYOUT_TEST=1 VERSION=test-fallback bash scripts/package-macos.sh 2>&1)" || {
	printf '%s\n' "$output" >&2
	fail "package-macos fallback layout failed"
}

case "$output" in
*"build/packages/GoPMgr-test-fallback-arm64.dmg"*) ;;
*)
	printf '%s\n' "$output" >&2
	fail "package-macos did not report the expected DMG path"
	;;
esac

if [ ! -f build/packages/GoPMgr-test-fallback-arm64.dmg ]; then
	fail "package-macos did not create the expected DMG artifact"
fi

for failure in FAIL_CODESIGN_SIGN FAIL_CODESIGN_VERIFY; do
	if env "$failure=1" PATH="$stub_bin:$PATH" GOPMGR_PACKAGE_LAYOUT_TEST=1 VERSION="test-$failure" bash scripts/package-macos.sh >"$backup_root/sign-failure.log" 2>&1; then
		fail "package-macos concealed $failure"
	fi
	if [ -f "build/packages/GoPMgr-test-$failure-arm64.dmg" ]; then
		fail "package-macos published despite $failure"
	fi
done

# Case 4: real codesign. A program inside the app that is already signed must
# come out byte for byte the same: a worker's files are signed and listed by
# digest before the app is built, and signing one again changes its digest and
# drops its entitlements. Contents/Helpers is a place that --deep signs again.
nested=Contents/Helpers/worker
app=build/bin/gopmgr.app
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Helpers"
cp /usr/bin/true "$app/Contents/MacOS/gopmgr"
cp /usr/bin/true "$app/$nested"
cat >"$app/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>gopmgr</string>
<key>CFBundleIdentifier</key><string>dev.gopmgr.GoPMgr</string>
<key>CFBundlePackageType</key><string>APPL</string>
</dict></plist>
PLIST
cat >"$backup_root/worker.entitlements" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>com.apple.security.cs.allow-jit</key><true/></dict></plist>
PLIST
/usr/bin/codesign --force --sign - --options runtime \
	--entitlements "$backup_root/worker.entitlements" "$app/$nested" 2>/dev/null
cp "$app/$nested" "$backup_root/worker.signed"

signing_bin="$backup_root/signing-bin"
mkdir -p "$signing_bin"
# No certificate is available to a test, so a named identity becomes an ad-hoc
# signature here. This shows which files the script signs and with which options;
# it says nothing about Developer ID or notarization.
cat >"$signing_bin/codesign" <<'STUB'
#!/bin/bash
set -euo pipefail
args=()
while [ "$#" -gt 0 ]; do
	case "$1" in
	--timestamp) ;;
	--sign)
		[ "$2" = "${MACOS_SIGN_IDENTITY:--}" ] || exit 45
		args+=(--sign -)
		shift
		;;
	*) args+=("$1") ;;
	esac
	shift
done
exec /usr/bin/codesign "${args[@]}"
STUB
cat >"$signing_bin/hdiutil" <<'STUB'
#!/bin/bash
set -euo pipefail
while [ "$#" -gt 0 ]; do
	case "$1" in
	-srcfolder)
		shift
		app="$1/GoPMgr.app"
		;;
	*.dmg) outfile="$1" ;;
	esac
	shift
done
if ! cmp -s "$app/Contents/Helpers/worker" "$SIGNED_WORKER"; then
	echo "signing the app changed the signed program inside it" >&2
	exit 1
fi
/usr/bin/codesign --verify --deep --strict "$app"
details="$(/usr/bin/codesign -dv "$app" 2>&1)"
case "${MACOS_SIGN_IDENTITY:+identity} $details" in
"identity "*"flags="*runtime*) ;;
"identity "*)
	echo "the app lacks the hardened runtime" >&2
	exit 1
	;;
esac
printf 'stub dmg\n' >"$outfile"
STUB
chmod +x "$signing_bin/codesign" "$signing_bin/hdiutil"
for identity in "" "Developer ID Application: Test (TEST)"; do
	if ! PATH="$signing_bin:$PATH" MACOS_SIGN_IDENTITY="$identity" SIGNED_WORKER="$backup_root/worker.signed" \
		GOPMGR_PACKAGE_LAYOUT_TEST=1 VERSION=test-nested bash scripts/package-macos.sh >"$backup_root/nested.log" 2>&1; then
		cat "$backup_root/nested.log" >&2
		fail "package-macos did not keep a signed program as it was (identity: ${identity:-none})"
	fi
done

echo "package-macos layout and signing tests passed."
