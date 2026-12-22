#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
"""Generate or check the G1 contract using the reviewed Linux amd64 tools."""

import argparse
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import tempfile


ROOT = Path(__file__).resolve().parents[1]
PROTO = ROOT / "proto"
GO = Path("internal/interop/contract/interopv1")
JAVA = Path("workers/contract/src/main/java/org/gopmgr/interop/v1")
FIXTURE = Path("proto/gopmgr/interop/testdata/compatibility.pb")
FILES = (
    "gopmgr/interop/v1/records.proto",
    "gopmgr/interop/v1/session.proto",
    "gopmgr/interop/v1/bootstrap.proto",
)
# Maven Central, then Google's mirror of it for when Central refuses a busy address. The
# digests below decide what is accepted, so it does not matter which one answers.
MAVEN_HOSTS = (
    "https://repo.maven.apache.org/maven2/",
    "https://maven-central.storage-download.googleapis.com/maven2/",
)
STALL_SECONDS = 30
NATIVE_TOOLS = {
    "protoc": (
        "com/google/protobuf/protoc/3.25.9/protoc-3.25.9-linux-x86_64.exe",
        "277c8548ead748ac3e600d3b860f114d36a1311dff29568cd95115ad65f59e2f",
    ),
    "protoc-gen-grpc-java": (
        "io/grpc/protoc-gen-grpc-java/1.85.1/protoc-gen-grpc-java-1.85.1-linux-x86_64.exe",
        "e0701e7a47cc8e486c62a4abedecdecc2ae9a8cadd66a690f5a35f56b1d4a540",
    ),
}
GO_TOOLS = {
    "protoc-gen-go": ("google.golang.org/protobuf", "/cmd/protoc-gen-go", "v1.36.12"),
    "protoc-gen-go-grpc": ("google.golang.org/grpc/cmd/protoc-gen-go-grpc", "", "v1.6.2"),
}


def require_digest(path, expected):
    if hashlib.sha256(path.read_bytes()).hexdigest() != expected:
        raise ValueError(f"checksum mismatch for {path.name}")


def download(path, name, digest):
    for host in MAVEN_HOSTS:
        # Some curl versions return 0 for a failed download when --retry is set, so the file
        # itself shows whether there was an answer. A wrong file is an error, not a refusal.
        # A host that sends nothing for STALL_SECONDS counts as no answer, so the next one is tried.
        result = subprocess.run(["curl", "-fsSL", "--retry", "3", "--connect-timeout", str(STALL_SECONDS),
                                 "--speed-limit", "1", "--speed-time", str(STALL_SECONDS),
                                 "--output", path, host + name])
        if result.returncode == 0 and path.exists():
            require_digest(path, digest)
            return
        path.unlink(missing_ok=True)
    raise ValueError(f"no host served {path.name}")


def provision(tools):
    # Provision in disposable scratch. Never replace an existing tools directory.
    tools.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=tools.parent) as scratch:
        staging = Path(scratch) / "bin"
        staging.mkdir()
        for name, (artifact, digest) in NATIVE_TOOLS.items():
            path = staging / name
            download(path, artifact, digest)
            path.chmod(0o755)
        for module, subpackage, version in GO_TOOLS.values():
            subprocess.run(["go", "install", f"{module}{subpackage}@{version}"], check=True,
                           env={**os.environ, "GOBIN": str(staging)})
        if tools.exists() or tools.is_symlink():
            raise ValueError(f"tools directory already exists: {tools}")
        staging.rename(tools)


def generate(tools, scratch):
    for name, (_, digest) in NATIVE_TOOLS.items():
        require_digest(tools / name, digest)
    for name, (module, subpackage, version) in GO_TOOLS.items():
        lines = subprocess.check_output(["go", "version", "-m", tools / name], text=True).splitlines()
        entries = [line.split() for line in lines]
        if (["path", module + subpackage] not in entries
                or not any(entry[:3] == ["mod", module, version] for entry in entries)):
            raise ValueError(f"wrong module version for {name}")
    go_out, java_out = scratch / "go", scratch / "java"
    go_out.mkdir()
    java_out.mkdir()
    subprocess.run([
        tools / "protoc", f"--proto_path={PROTO}",
        f"--go_out={go_out}", "--go_opt=module=gopmgr",
        f"--go-grpc_out={go_out}", "--go-grpc_opt=module=gopmgr",
        f"--java_out={java_out}", f"--grpc-java_out={java_out}",
        f"--descriptor_set_out={go_out / 'schema.pb'}", "--include_imports",
        *(f"--plugin={name}={tools / name}" for name in (*GO_TOOLS, "protoc-gen-grpc-java")),
        *FILES,
    ], check=True, cwd=PROTO)
    shutil.move(go_out / "schema.pb", go_out / GO / "schema.pb")
    fixture = scratch / "compatibility.pb"
    subprocess.run([
        tools / "protoc", f"--proto_path={ROOT / FIXTURE.parent}",
        f"--descriptor_set_out={fixture}", "compatibility.proto",
    ], check=True)
    return (go_out / GO, java_out / "org/gopmgr/interop/v1", fixture)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("provision", "write", "check"))
    parser.add_argument("tools", type=Path, help="directory containing the four pinned executables")
    args = parser.parse_args()
    tools = args.tools.absolute()
    try:
        if args.mode == "provision":
            provision(tools)
            return
        with tempfile.TemporaryDirectory() as scratch:
            generated = generate(tools, Path(scratch))
            for fresh, target in zip(generated, (ROOT / GO, ROOT / JAVA, ROOT / FIXTURE), strict=True):
                if args.mode == "write":
                    if fresh.is_dir():
                        shutil.copytree(fresh, target, dirs_exist_ok=True)
                    else:
                        shutil.copyfile(fresh, target)
                else:
                    subprocess.run(["diff", "-qr", target, fresh], check=True)
    except (OSError, ValueError, subprocess.CalledProcessError) as exc:
        parser.exit(1, f"interop contract: {exc}\n")


if __name__ == "__main__":
    main()
