// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// seedRows writes enough rows that the database spans several pages,
// a precondition for both corruption helpers below (byte offsets
// target specific pages past the 100-byte header).
func seedRows(t *testing.T, d *Database) {
	t.Helper()
	for i := range 50 {
		if _, err := d.UpsertProject(Project{Name: fmt.Sprintf("P%d", i), Status: "active", Phase: "execution"}); err != nil {
			t.Fatalf("seed rows: %v", err)
		}
	}
}

// corruptLightly closes d and flips a single byte in the database's
// second page. Confirmed by direct experimentation (not assumed):
// PRAGMA integrity_check reports this as corruption (ok=false,
// err=nil) on the ORIGINAL file, but VACUUM INTO -- which rebuilds
// every page via B-tree traversal -- produces a genuinely clean copy;
// checkSnapshotIntegrity on the resulting .bak passes. This is the
// fixture for InformativeSelfHeal's "Corruption found -> rebuilt copy
// written" success path.
func corruptLightly(t *testing.T, d *Database, path string) {
	t.Helper()
	seedRows(t, d)
	if err := d.Close(); err != nil {
		t.Fatalf("close before corrupting: %v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read live file: %v", err)
	}
	const offset = 4097 // one byte into the second page
	if offset >= len(b) {
		t.Fatalf("fixture file too small (%d bytes) for the corruption offset", len(b))
	}
	b[offset] ^= 0xFF
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatalf("write corrupted file: %v", err)
	}
}

// corruptSeverely closes d and flips bytes across several widely
// separated pages. Confirmed by direct experimentation: this is
// corrupt enough that PRAGMA integrity_check still reports ok=false
// without erroring (same as corruptLightly), but VACUUM INTO itself
// now fails ("database disk image is malformed") rather than healing
// it -- a genuinely distinct, previously 0%-covered branch
// (InformativeSelfHeal's SNAPSHOT_CREATION_FAILED report) from the
// lighter fixture's success path. The two fixtures together show
// VACUUM INTO's healing behavior is corruption-severity-dependent,
// not a guarantee.
func corruptSeverely(t *testing.T, d *Database, path string) {
	t.Helper()
	seedRows(t, d)
	if err := d.Close(); err != nil {
		t.Fatalf("close before corrupting: %v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read live file: %v", err)
	}
	for _, off := range []int{4096, 8192, 12000, len(b) - 100} {
		if off >= 0 && off+3 <= len(b) {
			b[off] ^= 0xFF
			b[off+1] ^= 0xFF
			b[off+2] ^= 0xFF
		}
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatalf("write corrupted file: %v", err)
	}
}

// TestSwapInSnapshot_RejectsCorruptButParseableSnapshotBeforeClosingLive
// covers a branch distinct from the existing
// TestSwapInSnapshotRejectsInvalidSnapshotBeforeClosingLive: that test's
// "not a sqlite database" fixture fails checkSnapshotIntegrity's
// initial PRAGMA *query* (a structurally unparseable file), never
// reaching the `result != "ok"` string comparison at all. A snapshot
// that SQLite can still open and query -- corrupted the same way as
// corruptLightly's fixture -- reaches that comparison specifically;
// confirmed by direct experimentation that fault-seeding this
// comparison away leaves the other test still passing (it never
// exercises this branch), which is why this test exists as a
// separate case.
func TestSwapInSnapshot_RejectsCorruptButParseableSnapshotBeforeClosingLive(t *testing.T) {
	livePath := filepath.Join(t.TempDir(), "project.pmforge")
	d, err := InitDB(livePath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Fatalf("close db: %v", err)
		}
	})

	snapshotPath := livePath + ".snapshot-source"
	sd, err := InitDB(snapshotPath)
	if err != nil {
		t.Fatalf("InitDB(snapshot source): %v", err)
	}
	corruptLightly(t, sd, snapshotPath)
	if err := os.Rename(snapshotPath, livePath+".bak"); err != nil {
		t.Fatalf("rename corrupted snapshot into place: %v", err)
	}

	if _, err := d.SwapInSnapshot(livePath); err == nil || !strings.Contains(err.Error(), "snapshot integrity") {
		t.Fatalf("SwapInSnapshot error = %v, want snapshot integrity error", err)
	}

	ok, err := d.CheckIntegrity()
	if err != nil {
		t.Fatalf("live handle should remain usable after snapshot preflight failure: %v", err)
	}
	if !ok {
		t.Fatal("live database failed integrity check after snapshot preflight failure")
	}
}

// TestSwapInSnapshot_HappyPathReplacesLiveAndPreservesOriginalForForensics
// is the plain (unencrypted) counterpart to
// TestSwapInEncryptedSnapshotPreservesEncryptionAndReopensWithDEK,
// previously entirely missing: repair_test.go only covered
// SwapInSnapshot's three preflight-rejection paths (all before the
// live connection is even closed), never its actual success path.
// Asserts the doc comment's "kept for forensics" claim by content --
// a distinguishing row written to the live DB *after* the snapshot was
// taken must survive only in the .corrupt file, not silently vanish
// or leak into the restored live database.
func TestSwapInSnapshot_HappyPathReplacesLiveAndPreservesOriginalForForensics(t *testing.T) {
	livePath := filepath.Join(t.TempDir(), "project.pmforge")
	d, err := InitDB(livePath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	if _, err := d.UpsertProject(Project{Name: "BeforeSnapshot", Status: "active", Phase: "execution"}); err != nil {
		t.Fatalf("UpsertProject initial: %v", err)
	}
	if err := d.CreateSnapshot(livePath + ".bak"); err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}
	// Mutate the live DB after the snapshot was taken so the snapshot
	// and the live state diverge -- this divergence is what proves
	// which one the swap actually promotes and which it preserves.
	p, err := d.GetProject()
	if err != nil {
		t.Fatalf("GetProject before mutation: %v", err)
	}
	p.Name = "AfterSnapshotMutation"
	if _, err := d.UpsertProject(p); err != nil {
		t.Fatalf("UpsertProject mutated: %v", err)
	}

	fresh, err := d.SwapInSnapshot(livePath)
	if err != nil {
		t.Fatalf("SwapInSnapshot: %v", err)
	}
	defer fresh.Close()

	got, err := fresh.GetProject()
	if err != nil {
		t.Fatalf("GetProject after swap: %v", err)
	}
	if got.Name != "BeforeSnapshot" {
		t.Errorf("live project after swap = %q, want %q (snapshot state)", got.Name, "BeforeSnapshot")
	}

	corruptPath := livePath + ".corrupt"
	corruptDB, err := InitDB(corruptPath)
	if err != nil {
		t.Fatalf("open .corrupt for forensics check: %v", err)
	}
	defer corruptDB.Close()
	corruptProject, err := corruptDB.GetProject()
	if err != nil {
		t.Fatalf("GetProject on .corrupt: %v", err)
	}
	if corruptProject.Name != "AfterSnapshotMutation" {
		t.Errorf(".corrupt project = %q, want %q -- forensics copy does not contain the pre-swap live state",
			corruptProject.Name, "AfterSnapshotMutation")
	}
}

// TestSwapInSnapshot_NoExistingLiveFileSucceeds exercises the
// `else if !os.IsNotExist(err)` branch's implicit companion: when
// os.Stat(livePath) reports the file doesn't exist at all, no
// live-to-corrupt rename is attempted (movedLive stays false) and the
// snapshot is promoted directly. This is a general-purpose-helper
// contract, not a scenario the app's own call site
// (app_documents.go's RepairAndSwap) is known to exercise --
// InformativeSelfHeal always operates on a path it just used to open
// a live database, so livePath exists on that path today. Simulated
// here via external deletion of the live file, the only way to reach
// this branch deterministically.
func TestSwapInSnapshot_NoExistingLiveFileSucceeds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows refuses to delete a project file that is open, so it cannot go missing here")
	}
	livePath := filepath.Join(t.TempDir(), "project.pmforge")
	d, err := InitDB(livePath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	if _, err := d.UpsertProject(Project{Name: "OnlyProject", Status: "active", Phase: "execution"}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if err := d.CreateSnapshot(livePath + ".bak"); err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}
	if err := os.Remove(livePath); err != nil {
		t.Fatalf("simulate external deletion of live file: %v", err)
	}

	// SwapInSnapshot's own step 1 closes d; do not close it here first
	// (a double-close on an already-closed *sql.DB happens to return
	// nil, which would silently mask this test running a different
	// code path than the real flow ever does).
	fresh, err := d.SwapInSnapshot(livePath)
	if err != nil {
		t.Fatalf("SwapInSnapshot with no existing live file: %v", err)
	}
	defer fresh.Close()

	if _, err := os.Stat(livePath + ".corrupt"); !os.IsNotExist(err) {
		t.Errorf(".corrupt file exists (%v) even though there was no live file to preserve", err)
	}
	if _, err := fresh.GetProject(); err != nil {
		t.Errorf("fresh handle unusable after swap: %v", err)
	}
}

// TestInformativeSelfHeal_CleanDatabaseSucceedsWithoutSnapshotting
// covers the fast path: a healthy database must report success
// immediately and must NOT create a .bak snapshot -- creating one
// unconditionally would misrepresent "no corruption" as "corruption
// was found and repaired" in the log the GUI renders verbatim.
func TestInformativeSelfHeal_CleanDatabaseSucceedsWithoutSnapshotting(t *testing.T) {
	livePath := filepath.Join(t.TempDir(), "project.pmforge")
	d, err := InitDB(livePath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	defer d.Close()

	result, err := d.InformativeSelfHeal(livePath)
	if err != nil {
		t.Fatalf("InformativeSelfHeal: %v", err)
	}
	if !result.Success {
		t.Error("Success = false for a clean database")
	}
	if !strings.Contains(strings.Join(result.Log, "\n"), "No corruption found.") {
		t.Errorf("log = %v, want a \"No corruption found.\" entry", result.Log)
	}
	if _, err := os.Stat(livePath + ".bak"); !os.IsNotExist(err) {
		t.Errorf(".bak snapshot was created for a clean database: stat err = %v", err)
	}
}

// TestInformativeSelfHeal_LightCorruptionProducesHealthySnapshot covers
// the actual repair-succeeds path, using corruptLightly's fixture
// (confirmed by direct experimentation to make PRAGMA integrity_check
// fail while VACUUM INTO still produces a clean copy -- see that
// helper's comment). Also seeds a stale .bak file first, since VACUUM
// INTO refuses to overwrite an existing target -- proving the
// stale-removal step actually ran is necessary evidence, not just
// that the function didn't error.
func TestInformativeSelfHeal_LightCorruptionProducesHealthySnapshot(t *testing.T) {
	livePath := filepath.Join(t.TempDir(), "project.pmforge")
	d, err := InitDB(livePath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	corruptLightly(t, d, livePath)

	if err := os.WriteFile(livePath+".bak", []byte("stale leftover from a previous repair attempt"), 0o600); err != nil {
		t.Fatalf("seed stale .bak: %v", err)
	}

	d2, err := InitDB(livePath)
	if err != nil {
		t.Fatalf("reopen corrupted file: %v", err)
	}
	defer d2.Close()

	result, err := d2.InformativeSelfHeal(livePath)
	if err != nil {
		t.Fatalf("InformativeSelfHeal on lightly-corrupt database: %v", err)
	}
	if !result.Success {
		t.Fatalf("Success = false, log = %v", result.Log)
	}
	logJoined := strings.Join(result.Log, "\n")
	if !strings.Contains(logJoined, "Corruption found.") {
		t.Errorf("log = %v, want a \"Corruption found.\" entry", result.Log)
	}
	// The log is shown to users in the app and by --repair: it says where
	// the copy is, and gives no developer instruction or unchecked
	// "healthy" claim. It does not say the project is unchanged, because
	// in the app the copy is swapped in next.
	if want := "Wrote the rebuilt copy to " + livePath + ".bak."; !strings.Contains(logJoined, want) || strings.Contains(logJoined, "not changed") {
		t.Errorf("log = %v, want %q", result.Log, want)
	}
	for _, banned := range []string{"SwapInSnapshot", "healthy"} {
		if strings.Contains(logJoined, banned) {
			t.Errorf("log = %v, must not mention %q", result.Log, banned)
		}
	}
	if err := checkSnapshotIntegrity(livePath + ".bak"); err != nil {
		t.Errorf("resulting .bak snapshot is not healthy: %v (stale .bak was not properly replaced)", err)
	}
	// --repair leaves the copy beside the project, which only its owner can read.
	info, err := os.Stat(livePath + ".bak")
	if err != nil {
		t.Fatalf("stat the copy: %v", err)
	}
	if mode := info.Mode().Perm(); runtime.GOOS != "windows" && mode != 0o600 {
		t.Errorf("the copy's permissions = %o, want 600", mode)
	}
}

// TestInformativeSelfHeal_SevereCorruptionReportsSnapshotCreationFailed
// covers the previously 0%-covered SNAPSHOT_CREATION_FAILED branch,
// using corruptSeverely's fixture -- corruption bad enough that VACUUM
// INTO itself fails, not just PRAGMA integrity_check. Distinct from
// the light-corruption success path above: the GUI's repair panel
// must be able to tell "we found and fixed it" from "we found it but
// couldn't create a snapshot to recover from," since only the first
// tells the user it's now safe to call SwapInSnapshot.
func TestInformativeSelfHeal_SevereCorruptionReportsSnapshotCreationFailed(t *testing.T) {
	livePath := filepath.Join(t.TempDir(), "project.pmforge")
	d, err := InitDB(livePath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	corruptSeverely(t, d, livePath)

	d2, err := InitDB(livePath)
	if err != nil {
		t.Fatalf("reopen corrupted file: %v", err)
	}
	defer d2.Close()

	result, err := d2.InformativeSelfHeal(livePath)
	if err == nil {
		t.Fatal("InformativeSelfHeal succeeded despite VACUUM INTO being unable to snapshot severe corruption")
	}
	if result.Success {
		t.Error("Success = true despite the snapshot-creation failure")
	}
	if result.Report.Context != "SNAPSHOT_CREATION_FAILED" {
		t.Errorf("report context = %q, want SNAPSHOT_CREATION_FAILED", result.Report.Context)
	}
}

// TestInformativeSelfHeal_StaleBackupRemovalFailureIsReported forces
// os.Remove(snapshotPath) to fail (a non-empty directory sitting where
// a stale .bak file is expected) and confirms the specific
// STALE_BACKUP_REMOVE_FAILED report code, not a generic error --
// the GUI's repair panel needs to distinguish "couldn't even start
// repairing" from every other failure shape in this flow.
func TestInformativeSelfHeal_StaleBackupRemovalFailureIsReported(t *testing.T) {
	livePath := filepath.Join(t.TempDir(), "project.pmforge")
	d, err := InitDB(livePath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	corruptSeverely(t, d, livePath)

	staleBak := livePath + ".bak"
	if err := os.Mkdir(staleBak, 0o700); err != nil {
		t.Fatalf("seed non-empty stale .bak directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(staleBak, "marker"), []byte("x"), 0o600); err != nil {
		t.Fatalf("write marker inside stale .bak dir: %v", err)
	}

	d2, err := InitDB(livePath)
	if err != nil {
		t.Fatalf("reopen corrupted file: %v", err)
	}
	defer d2.Close()

	result, err := d2.InformativeSelfHeal(livePath)
	if err == nil {
		t.Fatal("InformativeSelfHeal succeeded despite an unremovable stale .bak")
	}
	if result.Report.Context != "STALE_BACKUP_REMOVE_FAILED" {
		t.Errorf("report context = %q, want STALE_BACKUP_REMOVE_FAILED", result.Report.Context)
	}
}

// projectKind is one of the two kinds of project file.
type projectKind struct {
	name string
	open func(path string) (*Database, error)
	swap func(d *Database, path string) (*Database, error)
}

func projectKinds(t *testing.T) []projectKind {
	dek := testDEK(t, 0x66)
	return []projectKind{
		{"plain", InitDB, (*Database).SwapInSnapshot},
		{"encrypted",
			func(path string) (*Database, error) { return InitEncryptedDB(path, dek) },
			func(d *Database, path string) (*Database, error) { return d.SwapInEncryptedSnapshot(path, dek) }},
	}
}

// loseWrite makes a project file whose disk lost the last write of one page:
// it runs setup, then change, and puts back the page of the named table or
// index as it was in between. SQLCipher accepts an older page of the same
// file, so the fault is the same on an encrypted project.
func loseWrite(t *testing.T, kind projectKind, object string, setup, change func(d *Database)) (path string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "project.gopmgr")
	var root, pageSize int
	afterClosing := func(run func(d *Database)) []byte {
		d, err := kind.open(path)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		run(d)
		if err := d.Conn.QueryRow(`SELECT rootpage FROM sqlite_master WHERE name = ?`, object).Scan(&root); err != nil {
			t.Fatalf("page of %s: %v", object, err)
		}
		if err := d.Conn.QueryRow(`PRAGMA page_size`).Scan(&pageSize); err != nil {
			t.Fatalf("page size: %v", err)
		}
		if err := d.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		return data
	}
	before := afterClosing(setup)
	after := afterClosing(change)
	start, end := (root-1)*pageSize, root*pageSize
	copy(after[start:end], before[start:end])
	if err := os.WriteFile(path, after, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	return path
}

// VACUUM INTO copies an index as it is, so an index that disagrees with its
// table survived the repair: the copy then failed the check before the swap,
// and the project could be neither repaired nor backed up. The table is what
// the repair keeps. When an index still names a record the table lacks, that
// record may be lost, and the result has to say so.
func TestRepairRebuildsAnIndexThatDisagreesWithItsTable(t *testing.T) {
	for _, fault := range []struct {
		lost, kept string
		missing    []string
	}{
		{lost: "idx_stakeholders_project", kept: "Ann Bo Cy"},
		{lost: "stakeholders", kept: "Ann", missing: []string{"stakeholders"}},
	} {
		for _, kind := range projectKinds(t) {
			t.Run(fault.lost+"/"+kind.name, func(t *testing.T) {
				var project Project
				save := func(d *Database, names ...string) {
					for _, name := range names {
						if _, err := d.SaveStakeholder(Stakeholder{ProjectID: project.ID, Name: name, Category: StakeholderTeam}); err != nil {
							t.Fatalf("stakeholder: %v", err)
						}
					}
				}
				path := loseWrite(t, kind, fault.lost, func(d *Database) {
					var err error
					if project, err = d.UpsertProject(Project{Name: "P", Status: "active", Phase: "execution"}); err != nil {
						t.Fatalf("project: %v", err)
					}
					save(d, "Ann")
				}, func(d *Database) { save(d, "Bo", "Cy") })

				d, err := kind.open(path)
				if err != nil {
					t.Fatalf("reopen: %v", err)
				}
				t.Cleanup(func() { _ = d.Close() })
				if ok, err := d.CheckIntegrity(); err != nil || ok {
					t.Fatalf("CheckIntegrity before the repair = %v, %v; want the damage reported", ok, err)
				}
				result, err := d.InformativeSelfHeal(path)
				if err != nil || !result.Success || result.Snapshot == "" {
					t.Fatalf("InformativeSelfHeal = %+v, %v; want a rebuilt copy", result, err)
				}
				if !slices.Equal(result.RecordsMissing, fault.missing) {
					t.Errorf("RecordsMissing = %q, want %q", result.RecordsMissing, fault.missing)
				}
				// --repair prints only the log.
				if warned := strings.Contains(strings.Join(result.Log, "\n"), "Some records may be missing from: stakeholders."); warned != (fault.missing != nil) {
					t.Errorf("log = %q, warning = %v", result.Log, warned)
				}
				fresh, err := kind.swap(d, path)
				if err != nil {
					t.Fatalf("swap in the rebuilt copy: %v", err)
				}
				d = fresh
				if ok, err := d.CheckIntegrity(); err != nil || !ok {
					t.Fatalf("CheckIntegrity after the repair = %v, %v; want a sound file", ok, err)
				}
				list, err := d.ListStakeholders(project.ID, "")
				if err != nil {
					t.Fatalf("ListStakeholders: %v", err)
				}
				var names []string
				for _, s := range list {
					names = append(names, s.Name)
				}
				if got := strings.Join(names, " "); got != fault.kept {
					t.Fatalf("stakeholders after the repair = %q, want %q", got, fault.kept)
				}
			})
		}
	}
}

// extraPartialIndexEntry makes a project whose partial index still holds the
// entry of a scenario that is no longer active, and returns its path.
func extraPartialIndexEntry(t *testing.T, kind projectKind) (path string) {
	t.Helper()
	var scenario Scenario
	return loseWrite(t, kind, "idx_scenarios_one_active", func(d *Database) {
		project, err := d.UpsertProject(Project{Name: "P", Status: "active", Phase: "execution"})
		if err != nil {
			t.Fatalf("project: %v", err)
		}
		if scenario, err = d.SaveScenario(Scenario{ProjectID: project.ID, Name: "Plan B", IsActive: true}); err != nil {
			t.Fatalf("scenario: %v", err)
		}
	}, func(d *Database) {
		scenario.IsActive = false
		if _, err := d.SaveScenario(scenario); err != nil {
			t.Fatalf("deactivate: %v", err)
		}
	})
}

// SQLite reports a partial index with an entry its condition excludes since
// 3.55.0; before that, such a project passed the check. The entry is of a
// record that exists, so no record is missing. The table decides whether the
// scenario is active, though the index may have been the newer of the two.
func TestRepairRemovesAnEntryAPartialIndexShouldNotHave(t *testing.T) {
	kind := projectKinds(t)[0]
	path := extraPartialIndexEntry(t, kind)

	d, err := kind.open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if ok, err := d.CheckIntegrity(); err != nil || ok {
		t.Fatalf("CheckIntegrity = %v, %v; want the extra entry reported", ok, err)
	}
	result, err := d.InformativeSelfHeal(path)
	if err != nil || result.Snapshot == "" || len(result.RecordsMissing) != 0 {
		t.Fatalf("InformativeSelfHeal = %+v, %v; want a rebuilt copy and no warning", result, err)
	}
	if err := checkSnapshotIntegrity(result.Snapshot); err != nil {
		t.Fatalf("the rebuilt copy: %v", err)
	}
}

// Nobody can run Check and repair on these files: a plaintext project does
// not open until it is encrypted, and an administrator only reads a copy.
func TestAnExtraPartialIndexEntryDoesNotLockAProject(t *testing.T) {
	kinds := projectKinds(t)
	dek := testDEK(t, 0x66)
	t.Run("encrypting a plaintext project", func(t *testing.T) {
		path := extraPartialIndexEntry(t, kinds[0])
		if _, err := MigratePlaintextToEncrypted(path, dek); err != nil {
			t.Fatalf("MigratePlaintextToEncrypted: %v", err)
		}
	})
	t.Run("an administrator's copy", func(t *testing.T) {
		d, err := OpenEncryptedCopyReadOnly(extraPartialIndexEntry(t, kinds[1]), dek)
		if err != nil {
			t.Fatalf("OpenEncryptedCopyReadOnly: %v", err)
		}
		t.Cleanup(func() { _ = d.Close() })
		if ok, err := d.CheckIntegrity(); err != nil || !ok {
			t.Fatalf("CheckIntegrity of the copy = %v, %v", ok, err)
		}
	})
}

// The page of the scenarios table is lost, so the partial index lists a
// record the table lacks. Another index lists it too, and must keep the file
// refused: rebuilding here would remove the last sign of the lost record.
// The repair must notice the loss as well, although it was the table's only
// record and VACUUM INTO does not copy the indexes of an empty table.
func TestALostRecordIsNotHiddenByRebuildingThePartialIndex(t *testing.T) {
	for _, kind := range projectKinds(t) {
		t.Run(kind.name, func(t *testing.T) {
			var project Project
			path := loseWrite(t, kind, "scenarios", func(d *Database) {
				var err error
				if project, err = d.UpsertProject(Project{Name: "P", Status: "active", Phase: "execution"}); err != nil {
					t.Fatalf("project: %v", err)
				}
			}, func(d *Database) {
				if _, err := d.SaveScenario(Scenario{ProjectID: project.ID, Name: "Plan B", IsActive: true}); err != nil {
					t.Fatalf("scenario: %v", err)
				}
			})

			d, err := kind.open(path)
			if err != nil {
				t.Fatalf("reopen: %v", err)
			}
			t.Cleanup(func() { _ = d.Close() })
			if ok, rebuilt, err := d.EnsureIntegrity(); err != nil || ok || rebuilt {
				t.Fatalf("EnsureIntegrity = %v, %v, %v; want the damage reported and nothing rebuilt", ok, rebuilt, err)
			}
			result, err := d.InformativeSelfHeal(path)
			if err != nil || !slices.Equal(result.RecordsMissing, []string{"scenarios"}) {
				t.Fatalf("InformativeSelfHeal = %+v, %v; want the lost record still noticed", result, err)
			}
		})
	}
}

// A clone, and the copy an administrator views, are checked after the
// snapshot. The project's own file is not, so a snapshot that leaves out the
// sign of a lost record would show the project as whole without it.
func TestASnapshotKeepsTheSignOfALostRecord(t *testing.T) {
	kind := projectKinds(t)[1] // the encrypted one
	dek := testDEK(t, 0x66)
	var project Project
	path := loseWrite(t, kind, "scenarios", func(d *Database) {
		var err error
		if project, err = d.UpsertProject(Project{Name: "P", Status: "active", Phase: "execution"}); err != nil {
			t.Fatalf("project: %v", err)
		}
	}, func(d *Database) {
		if _, err := d.SaveScenario(Scenario{ProjectID: project.ID, Name: "Plan B", IsActive: true}); err != nil {
			t.Fatalf("scenario: %v", err)
		}
	})
	source, err := OpenEncryptedReadOnly(path, dek)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = source.Close() })
	target := filepath.Join(t.TempDir(), "copy.gopmgr")
	if err := source.SnapshotReadOnly(target, dek); err != nil {
		t.Fatalf("SnapshotReadOnly: %v", err)
	}
	d, err := OpenEncryptedCopyReadOnly(target, dek)
	if err == nil {
		_ = d.Close()
	}
	if !errors.Is(err, ErrCopyDamaged) {
		t.Fatalf("OpenEncryptedCopyReadOnly = %v, want ErrCopyDamaged", err)
	}
}
