#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later

set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
mode="${1:-}"
if (($# > 1)) || [[ $mode != "" && $mode != "--session" && $mode != "--offline" ]]; then
	echo "usage: $0 [--session | --offline]" >&2
	exit 2
fi
separator=:
windows=false
if [[ ${OSTYPE:-} == msys* || ${OSTYPE:-} == cygwin* ]]; then
	# Java, Maven and Go read this form of a path, and so does bash.
	root="$(cygpath -m "$root")"
	separator=';'
	windows=true
fi
mkdir -p "$root/.tmp"
scratch="$(mktemp -d "$root/.tmp/interop-java.XXXXXX")"
firewall_rule=
remove_firewall_rule() {
	if [[ $firewall_rule != "" ]]; then
		# shellcheck disable=SC2016 # PowerShell expands it.
		GOPMGR_RULE="$firewall_rule" powershell -NoProfile -NonInteractive -Command \
			'Remove-NetFirewallRule -DisplayName $env:GOPMGR_RULE -ErrorAction Stop' || return
		firewall_rule=
	fi
}
cleanup() {
	remove_firewall_rule || echo "$0: remove the firewall rule \"$firewall_rule\" yourself" >&2
	# On Windows a scanner can still hold one of the programs. That is no failed check.
	rm -r "$scratch" || $windows
}
trap cleanup EXIT

# Maven Central sometimes refuses requests for a while (HTTP 429). Maven waits 5
# seconds longer before each retry, so 8 retries last three minutes.
mvn -B -Daether.connector.http.retryHandler.count=8 -f "$root/workers/pom.xml" -Dinterop.build.directory="$scratch/classes" \
	test-compile org.apache.maven.plugins:maven-dependency-plugin:3.8.1:copy-dependencies \
	-DoutputDirectory="$scratch/lib" -DexcludeGroupIds=org.gopmgr
netty="$(find "$scratch/lib" -name 'netty-*.jar' | sed 's/.*-\([0-9][0-9.]*\.Final\).*/\1/' | sort -u)"
if [[ $netty != *.Final || $netty == *$'\n'* ]]; then
	echo "$0: the worker's Netty modules do not have one version: ${netty:-none}" >&2
	exit 1
fi
run_java() (
	cd "$scratch"
	java -cp "classes/interop-contract/test-classes${separator}classes/interop-contract/classes${separator}lib/*" "$@"
)
run_java org.gopmgr.interop.v1.WireFixture "$root/proto/gopmgr/interop/testdata"
run_java org.gopmgr.interop.transport.PipeBridgeFixture

run_go_test() (
	cd "$root"
	export GOPMGR_INTEROP_JAVA_BUNDLE="$bundle"
	if $windows; then
		# Python cannot replace its process on Windows. The shell would not
		# wait for the tests or see their result.
		# Without the setting it could take a test pattern for a path.
		MSYS2_ARG_CONV_EXCL='*' go test "$@"
	else
		python3 scripts/native-go-env.py go -- go test "$@"
	fi
)

session_tests() {
	run_go_test -race -count=1 -v ./internal/interop/supervisor -run '^TestJavaWorker' | tee "$scratch/go-test.log"
	# The tests skip themselves without the worker's directory.
	if grep -q '^ *--- SKIP' "$scratch/go-test.log" || ! grep -q '^--- PASS: TestJavaWorker' "$scratch/go-test.log"; then
		echo "$0: the Java worker tests did not run" >&2
		exit 1
	fi
}

# The worker's own java tries to reach a public address. It is no name, because a
# failed lookup would look like a block. The result is in what java prints: one that
# does not start must not count as a blocked network.
expect_network() {
	local found
	found="$("$bundle/runtime/bin/java" -cp "$scratch/netcheck" NetCheck 1.1.1.1 || true)"
	echo "worker's java, network should be $1: $found"
	case "$1:$found" in
	open:"CONNECTED "* | blocked:"NO-CONNECTION "*) ;;
	*)
		echo "$0: the network is not $1, so an offline run would prove nothing" >&2
		exit 1
		;;
	esac
}

# Runs a command without a network. On macOS and Linux this holds for the host
# and the worker, but a test may still listen on the loopback address. On
# Windows it holds for the worker's java.exe, through the firewall.
without_network() {
	case "${OSTYPE:-}" in
	darwin*)
		sandbox-exec -p '(version 1)(allow default)
			(deny network-outbound (remote ip "*:*"))
			(deny network-inbound (local ip "*:*"))
			(allow network-bind network-inbound (local ip "localhost:*"))' "$@"
		;;
	linux*) bwrap --dev-bind / / --unshare-net --die-with-parent "$@" ;;
	*)
		firewall_rule="GoPMgr offline check $(basename "$scratch")"
		# shellcheck disable=SC2016 # PowerShell expands these.
		GOPMGR_RULE="$firewall_rule" GOPMGR_JAVA="$(cygpath -w "$bundle/runtime/bin/java.exe")" \
			powershell -NoProfile -NonInteractive -Command '
				$ErrorActionPreference = "Stop"
				foreach ($direction in "Outbound", "Inbound") {
					$null = New-NetFirewallRule -DisplayName $env:GOPMGR_RULE -Direction $direction -Program $env:GOPMGR_JAVA -Action Block
				}'
		"$@"
		;;
	esac
}

if [[ $mode != "" ]]; then
	# A worker as a release would install it: a trimmed Java runtime and the
	# jars. The name is not ASCII, because a user's directory may not be either.
	bundle="$scratch/wörker"
	mkdir -p "$bundle"
	jlink --add-modules java.base,java.logging,java.naming,jdk.unsupported \
		--strip-java-debug-attributes --no-header-files --no-man-pages --output "$scratch/runtime"
	# jlink links duplicate license texts. A worker's files may not be links.
	cp -RL "$scratch/runtime" "$bundle/runtime"
	cp -R "$scratch/lib" "$bundle/lib"
	# The JDK's tools cannot write to a path that is not ASCII in every locale.
	jar -cf "$scratch/worker.jar" -C "$scratch/classes/interop-contract/classes" . \
		-C "$scratch/classes/interop-contract/test-classes" . -C "$scratch/classes/fake-worker/classes" .
	cp "$scratch/worker.jar" "$bundle/lib/worker.jar"
	session_tests
fi

if [[ $mode == "--offline" ]]; then
	javac -d "$scratch/netcheck" "$root/spikes/adr010-g0-transport/scripts/NetCheck.java"
	expect_network open
	# One shell checks the block and runs the tests, so both are behind it.
	export root scratch bundle windows
	export -f run_go_test session_tests expect_network
	without_network bash -c 'set -euo pipefail; expect_network blocked; session_tests' "$0"
	remove_firewall_rule
	# A network that failed by itself would look like a block.
	expect_network open
	echo "The Java worker tests passed without a network."
fi
