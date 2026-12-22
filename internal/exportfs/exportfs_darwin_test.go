// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package exportfs

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Once the export has its name it is complete, so a temporary copy that cannot
// be deleted is no reason to report a failure. An access list makes the case
// real: it lets files be added to the folder but not deleted.
func TestWriteNewPrivateSucceedsWhenItsTemporaryCopyStays(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("/bin/chmod", "+a", "everyone deny delete,delete_child,file_inherit", dir).CombinedOutput(); err != nil {
		t.Fatalf("chmod +a: %v, %s", err, out)
	}
	t.Cleanup(func() {
		if out, err := exec.Command("/bin/chmod", "-R", "-N", dir).CombinedOutput(); err != nil {
			t.Errorf("chmod -N: %v, %s", err, out)
		}
	})
	path := filepath.Join(dir, "report.pdf")
	if err := WriteNewPrivate(path, []byte("complete report")); err != nil {
		t.Errorf("a published export reported: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "complete report" {
		t.Fatalf("export = %q, %v", got, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Fatalf("folder holds %d entries, %v; the temporary copy was deleted, so this proves nothing", len(entries), err)
	}
}
