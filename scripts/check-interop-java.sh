#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later

set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
if (( $# > 1 )) || [[ ${1:-} != "" && $1 != "--unix-session" ]]; then
  echo "usage: $0 [--unix-session]" >&2
  exit 2
fi
mkdir -p "$root/.tmp"
scratch="$(mktemp -d "$root/.tmp/interop-java.XXXXXX")"
trap 'rm -r "$scratch"' EXIT

mvn -B -f "$root/workers/contract/pom.xml" -Dinterop.build.directory="$scratch/classes" \
	test-compile org.apache.maven.plugins:maven-dependency-plugin:3.8.1:build-classpath \
	-Dmdep.outputFile="$scratch/classpath"
classpath="$(cat "$scratch/classpath")"
java -cp "$scratch/classes/test-classes:$scratch/classes/classes:$classpath" \
	org.gopmgr.interop.v1.WireFixture "$root/proto/gopmgr/interop/testdata"

if [[ ${1:-} == "--unix-session" ]]; then
  java_path="$(command -v java)"
  (
    cd "$root"
    GOPMGR_INTEROP_JAVA="$java_path" \
      GOPMGR_INTEROP_JAVA_CLASSPATH="$scratch/classes/test-classes:$scratch/classes/classes:$classpath" \
      go test -race -count=1 -v ./internal/interop/supervisor -run '^TestUnixJavaWorkerSession$'
  )
fi
