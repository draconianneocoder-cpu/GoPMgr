#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later

set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
if (($# > 1)) || [[ ${1:-} != "" && $1 != "--unix-session" ]]; then
	echo "usage: $0 [--unix-session]" >&2
	exit 2
fi
mkdir -p "$root/.tmp"
scratch="$(mktemp -d "$root/.tmp/interop-java.XXXXXX")"
trap 'rm -r "$scratch"' EXIT

# Maven Central sometimes refuses requests for a while (HTTP 429). Maven waits 5
# seconds longer before each retry, so 8 retries last three minutes.
mvn -B -Daether.connector.http.retryHandler.count=8 -f "$root/workers/contract/pom.xml" -Dinterop.build.directory="$scratch/classes" \
	test-compile org.apache.maven.plugins:maven-dependency-plugin:3.8.1:build-classpath \
	-Dmdep.outputFile="$scratch/classpath"
classpath="$(cat "$scratch/classpath")"
java -cp "$scratch/classes/test-classes:$scratch/classes/classes:$classpath" \
	org.gopmgr.interop.v1.WireFixture "$root/proto/gopmgr/interop/testdata"

if [[ ${1:-} == "--unix-session" ]]; then
	# A worker as a release would install it: a trimmed Java runtime and the
	# jars. The name is not ASCII, because a user's directory may not be either.
	bundle="$scratch/wörker"
	mkdir -p "$bundle/lib"
	jlink --add-modules java.base,java.logging,java.naming,jdk.unsupported \
		--strip-java-debug-attributes --no-header-files --no-man-pages --output "$scratch/runtime"
	# jlink links duplicate license texts. A worker's files may not be links.
	cp -RL "$scratch/runtime" "$bundle/runtime"
	# The JDK's tools cannot write to a path that is not ASCII in every locale.
	jar -cf "$scratch/worker.jar" -C "$scratch/classes/classes" . -C "$scratch/classes/test-classes" .
	cp "$scratch/worker.jar" "$bundle/lib/worker.jar"
	IFS=: read -r -a jars <<<"$classpath"
	cp "${jars[@]}" "$bundle/lib/"
	(
		cd "$root"
		GOPMGR_INTEROP_JAVA_BUNDLE="$bundle" \
			python3 scripts/native-go-env.py go -- go test -race -count=1 -v ./internal/interop/supervisor -run '^TestUnixJavaWorker'
	)
fi
