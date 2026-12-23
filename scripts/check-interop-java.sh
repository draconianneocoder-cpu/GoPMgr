#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later

set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
if (($# > 1)) || [[ ${1:-} != "" && $1 != "--session" ]]; then
	echo "usage: $0 [--session]" >&2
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
# On Windows a scanner can still hold one of the programs. That is no failed check.
trap 'rm -r "$scratch" || $windows' EXIT

# Maven Central sometimes refuses requests for a while (HTTP 429). Maven waits 5
# seconds longer before each retry, so 8 retries last three minutes.
mvn -B -Daether.connector.http.retryHandler.count=8 -f "$root/workers/contract/pom.xml" -Dinterop.build.directory="$scratch/classes" \
	test-compile org.apache.maven.plugins:maven-dependency-plugin:3.8.1:copy-dependencies \
	-DoutputDirectory="$scratch/lib"
netty="$(find "$scratch/lib" -name 'netty-*.jar' | sed 's/.*-\([0-9][0-9.]*\.Final\).*/\1/' | sort -u)"
if [[ $netty != *.Final || $netty == *$'\n'* ]]; then
	echo "$0: the worker's Netty modules do not have one version: ${netty:-none}" >&2
	exit 1
fi
run_java() (
	cd "$scratch"
	java -cp "classes/test-classes${separator}classes/classes${separator}lib/*" "$@"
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

if [[ ${1:-} == "--session" ]]; then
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
	jar -cf "$scratch/worker.jar" -C "$scratch/classes/classes" . -C "$scratch/classes/test-classes" .
	cp "$scratch/worker.jar" "$bundle/lib/worker.jar"
	run_go_test -race -count=1 -v ./internal/interop/supervisor -run '^TestJavaWorker' | tee "$scratch/go-test.log"
	# The tests skip themselves without the worker's directory.
	if grep -q '^ *--- SKIP' "$scratch/go-test.log" || ! grep -q '^--- PASS: TestJavaWorker' "$scratch/go-test.log"; then
		echo "$0: the Java worker tests did not run" >&2
		exit 1
	fi
	if $windows; then
		# Transport design section 8, connect-repeat: 50 fresh connections. A
		# fault of the bridge (B9) once showed in one to three of ten.
		run_go_test -count=50 -v ./internal/interop/supervisor -run '^TestJavaWorkerOutcomes$/^cancel_command$' | tee "$scratch/repeat.log"
		repeated="$(grep -c '^ *--- PASS: TestJavaWorkerOutcomes/cancel_command' "$scratch/repeat.log" || true)"
		if [[ $repeated != 50 ]]; then
			echo "$0: $repeated of 50 fresh connections passed" >&2
			exit 1
		fi
		echo "50 fresh connections passed."
	fi
fi
