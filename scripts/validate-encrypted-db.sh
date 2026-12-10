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
# entry whose header is not the plaintext SQLite signature, restore that
# encrypted snapshot after the live project changes and require the
# reopened project to have the archived name and generated ID, and prove
# headless maintenance can unlock an
# encrypted project through system.db using --username/--password-env.
# The header check does not prove valid encryption. The restore check
# proves this snapshot reopens with the archived project value and ID;
# it does not prove byte equality with the live file, power-loss
# durability, or hostile-input handling.

set -eu
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

echo "=== Encrypted Database Validation Gate ==="

python3 "$ROOT/scripts/native-go-env.py" go -- go test -count=1 ./internal/sqlitedriver

python3 "$ROOT/scripts/native-go-env.py" go -- go test -count=1 -run 'Test(InitEncryptedDBCreatesEncryptedDatabase|InitEncryptedDBRejectsWrongKey|MigratePlaintextToEncryptedPreservesData|OpenEncryptedDBRejectsBadDEKLength|SwapInEncryptedSnapshotPreservesEncryptionAndReopensWithDEK|EncryptedArchivalBundleRestoresPreArchiveProjectAfterLiveChange)$' ./internal/db

python3 "$ROOT/scripts/native-go-env.py" go -- go test -count=1 -run 'Test(CreateProjectEncryptsAndReopensWithSessionDEK|CreateProjectFromLaunchpadEncryptsProject|OpenProjectRejectsDifferentUsersDEK|OpenProjectPlaintextRequiresMigration|EncryptProjectAtRest|OpenHeadlessDB)' ./internal/desktop

echo "Encrypted database validation gate PASSED."
