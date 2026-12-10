#!/bin/bash
# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Deterministic SQLCipher encrypted database validation gate.
#
# The targeted Go tests create real encrypted .gopmgr databases,
# verify encrypted headers and wrong-key rejection, migrate plaintext
# fixtures with SQLCipher integrity checks, exercise encrypted repair
# snapshot swapping, check that a .pmba archive contains a project.gopmgr
# entry whose header is not the plaintext SQLite signature, and prove
# headless maintenance can unlock an
# encrypted project through system.db using --username/--password-env.
# The archive header check does not prove valid encryption or preserved bytes.

set -eu
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

echo "=== Encrypted Database Validation Gate ==="

python3 "$ROOT/scripts/native-go-env.py" go -- go test -count=1 ./internal/sqlitedriver

python3 "$ROOT/scripts/native-go-env.py" go -- go test -count=1 -run 'Test(InitEncryptedDBCreatesEncryptedDatabase|InitEncryptedDBRejectsWrongKey|MigratePlaintextToEncryptedPreservesData|OpenEncryptedDBRejectsBadDEKLength|SwapInEncryptedSnapshotPreservesEncryptionAndReopensWithDEK|CreateArchivalBundleProjectEntryHeaderIsNotPlaintextSQLite)$' ./internal/db

python3 "$ROOT/scripts/native-go-env.py" go -- go test -count=1 -run 'Test(CreateProjectEncryptsAndReopensWithSessionDEK|CreateProjectFromLaunchpadEncryptsProject|OpenProjectRejectsDifferentUsersDEK|OpenProjectPlaintextRequiresMigration|EncryptProjectAtRest|OpenHeadlessDB)' ./internal/desktop

echo "Encrypted database validation gate PASSED."
