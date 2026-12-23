// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"path/filepath"
	"testing"

	"gopmgr/internal/db"
)

// GoPMgr with SQLCipher 4.21.0 made this backup of a project with one wrong
// entry in a partial index, which that engine did not notice. Later engines
// report it, and the backup may be the only copy of the project.
func TestRestoreAcceptsABackupWithAnExtraPartialIndexEntry(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("ada", "Ada", "ada-strong-password", false); err != nil {
		t.Fatal(err)
	}
	acceptNoRecoveryCodes(t, app)
	restored, err := app.restoreProjectArchiveFrom(
		filepath.Join("testdata", "backup-sqlcipher-4.21.0-extra-index-entry.fixture"), app.currentSession())
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.Name != "Kept (restored)" {
		t.Errorf("restored project = %q", restored.Name)
	}
	d, err := db.InitDB(restored.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	if ok, err := d.CheckIntegrity(); err != nil || !ok {
		t.Errorf("CheckIntegrity of the restored project = %v, %v", ok, err)
	}
	var plans, recorded int
	if err := d.Conn.QueryRow(`SELECT (SELECT COUNT(*) FROM scenarios WHERE name = 'Plan B' AND NOT is_active),
		(SELECT COUNT(*) FROM audit_log WHERE action = 'RESTORE_INDEX_REBUILT')`).Scan(&plans, &recorded); err != nil {
		t.Fatal(err)
	}
	if plans != 1 || recorded != 1 {
		t.Errorf("inactive Plan B scenarios = %d, audit entries = %d; want 1 and 1", plans, recorded)
	}
}
