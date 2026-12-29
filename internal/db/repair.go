// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"

	"gopmgr/internal/sqlitedriver"

	"gopmgr/internal/debug"
)

// RepairResult is what the UI receives from a self-heal attempt. The
// `Log` field is meant to be rendered verbatim in a scrollable panel so
// the user can see what was attempted, in order.
type RepairResult struct {
	Success bool              `json:"success"`
	Report  debug.ErrorReport `json:"report,omitempty"`
	Log     []string          `json:"log"`
	// Snapshot is the healed copy this run wrote (<path>.bak), or empty
	// when the database was healthy and nothing was written. Only this
	// run's snapshot may be swapped in: a leftover .bak from an earlier
	// run is an older copy of the project.
	Snapshot string `json:"snapshot,omitempty"`
	// RecordsMissing names the tables that lack a record one of their indexes
	// still listed, so a record may be lost. It is not a full list of losses:
	// damage can take a record and its index entries together.
	RecordsMissing []string `json:"records_missing,omitempty"`
	// Swapped and DamagedCopy are set by the caller that swaps the
	// snapshot into place: DamagedCopy is where the damaged file was kept.
	Swapped     bool   `json:"swapped"`
	DamagedCopy string `json:"damaged_copy,omitempty"`
}

// InformativeSelfHeal runs GoPMgr's diagnostic + repair flow:
//
//  1. PRAGMA integrity_check; on the live database.
//  2. If clean, return success immediately.
//  3. If dirty, rebuild a side-by-side .bak copy via VACUUM INTO from the
//     pages SQLite can still read, then rebuild the copy's indexes.
//
// It never replaces the live file and does not check the copy: the app's
// Check and repair verifies it and swaps it in (SwapInSnapshot); the
// --repair CLI only writes it. Every step writes a line into result.Log,
// which the app shows under Details and the CLI prints, so the lines are
// written for users.
//
// Something saved while the copy is made may not be in it. An app that lets
// others use db meanwhile calls the two steps itself and sees to that.
func (db *Database) InformativeSelfHeal(path string) (RepairResult, error) {
	result, err := db.DiagnoseForRepair()
	if err != nil || result.Success {
		return result, err
	}
	return db.RebuildCopy(path, result)
}

// DiagnoseForRepair is the check of InformativeSelfHeal. Success means that
// the project is not damaged and there is nothing to repair.
func (db *Database) DiagnoseForRepair() (RepairResult, error) {
	result := RepairResult{Log: []string{"Starting diagnostic check..."}}
	ok, err := db.CheckIntegrity()
	if err != nil {
		result.Report = debug.Wrap(err, "CRITICAL_INTEGRITY_CHECK_FAILED")
		result.Log = append(result.Log, "Integrity check could not run: "+err.Error())
		return result, err
	}
	if ok {
		result.Success = true
		result.Log = append(result.Log, "No corruption found.")
		return result, nil
	}
	result.Log = append(result.Log, "Corruption found. Rebuilding a copy from the readable data...")
	return result, nil
}

// RebuildCopy writes the copy of InformativeSelfHeal and adds to the result of
// DiagnoseForRepair.
func (db *Database) RebuildCopy(path string, result RepairResult) (RepairResult, error) {
	snapshotPath := path + ".bak"

	// VACUUM INTO refuses to overwrite, so clear any stale .bak first.
	if _, err := os.Stat(snapshotPath); err == nil {
		if rmErr := os.Remove(snapshotPath); rmErr != nil {
			result.Report = debug.Wrap(rmErr, "STALE_BACKUP_REMOVE_FAILED")
			return result, rmErr
		}
	}
	// The integrity check has just read the damaged pages. On an encrypted
	// project, SQLCipher puts a connection that fails to decrypt a page
	// into a permanent error state, so the copy must be made on a
	// connection that has not read them.
	db.dropIdleConnections()
	if err := db.CreateSnapshot(snapshotPath); err != nil {
		result.Report = debug.Wrap(err, "SNAPSHOT_CREATION_FAILED")
		return result, err
	}
	// SQLite creates the copy readable by other accounts.
	if err := ensurePrivateSQLiteFiles(snapshotPath); err != nil {
		result.Report = debug.Wrap(err, "SNAPSHOT_CREATION_FAILED")
		return result, err
	}
	missing, err := db.rebuildSnapshotIndexes(snapshotPath)
	if err != nil {
		result.Report = debug.Wrap(err, "SNAPSHOT_REINDEX_FAILED")
		result.Log = append(result.Log, "Could not rebuild the copy's indexes: "+err.Error())
		return result, err
	}
	result.Snapshot = snapshotPath
	if len(missing) > 0 {
		result.RecordsMissing = missing
		result.Log = append(result.Log, fmt.Sprintf(
			"Some records may be missing from: %s. An index still listed them. Compare with a backup.", strings.Join(missing, ", ")))
	}

	// The caller swaps the copy in (SwapInSnapshot), after checking
	// it. It cannot happen here because db.Conn is held by the rest of
	// the application, which has to close its handles before the rename.
	result.Success = true
	result.Log = append(result.Log, fmt.Sprintf("Wrote the rebuilt copy to %s.", snapshotPath))
	return result, nil
}

// rebuildSnapshotIndexes makes every index of the copy from its table.
// VACUUM INTO does not: it copies an index as it is, so one that disagrees
// with its table would still disagree in the copy. Only the copy is
// changed. It is attached to the live connection because that holds the
// key: SQLCipher opens an attached file with the main file's key.
//
// Rebuilding removes the index entries of records the table no longer has,
// which can be the only sign of a lost record, so missing names those
// tables first.
func (db *Database) rebuildSnapshotIndexes(snapshotPath string) (missing []string, err error) {
	ctx := context.Background()
	conn, err := db.Conn.Conn(ctx) // ATTACH holds for one connection
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	if _, err := conn.ExecContext(ctx, "ATTACH DATABASE ? AS snapshot", snapshotPath); err != nil {
		return nil, fmt.Errorf("open the rebuilt copy: %w", err)
	}
	defer func() {
		_, detachErr := conn.ExecContext(ctx, "DETACH DATABASE snapshot")
		err = errors.Join(err, detachErr)
	}()

	indexes, err := snapshotIndexes(ctx, conn)
	if err != nil {
		return nil, fmt.Errorf("list the rebuilt copy's indexes: %w", err)
	}
	for _, x := range indexes {
		if x.listsEveryRow && !slices.Contains(missing, x.table) {
			var orphaned bool
			query := fmt.Sprintf("SELECT EXISTS (SELECT rowid FROM snapshot.%[1]s INDEXED BY %[2]s EXCEPT SELECT rowid FROM snapshot.%[1]s NOT INDEXED)", // #nosec G201 -- both names are quoted.
				quoteName(x.table), quoteName(x.name))
			if err := conn.QueryRowContext(ctx, query).Scan(&orphaned); err != nil {
				return nil, fmt.Errorf("compare index %s with its table: %w", x.name, err)
			}
			if orphaned || db.lostEveryRecord(ctx, conn, x) {
				missing = append(missing, x.table)
			}
		}
	}
	for _, x := range indexes {
		// A bare REINDEX would also rebuild the live file's indexes.
		if _, err := conn.ExecContext(ctx, "REINDEX snapshot."+quoteName(x.name)); err != nil {
			return nil, fmt.Errorf("rebuild index %s: %w", x.name, err)
		}
	}
	return missing, nil
}

// EnsureIntegrity is CheckIntegrity for a file on which nobody can run Check
// and repair. If the check fails, it rebuilds the partial indexes, and keeps
// that only when the whole file then passes; rebuilt reports it.
//
// Before SQLite 3.55.0 the check passed a partial index with entries its
// condition excludes, so GoPMgr may have made backups of such projects. A
// fault outside the partial indexes is refused: it can be the sign of a lost
// record.
func (db *Database) EnsureIntegrity() (ok, rebuilt bool, err error) {
	return ensureIntegrity(db.Conn)
}

func ensureIntegrity(conn *sql.DB) (ok, rebuilt bool, err error) {
	if ok, err := checkIntegrity(conn); ok || err != nil {
		return ok, false, err
	}
	tx, err := conn.Begin()
	if err != nil {
		return false, false, err
	}
	defer func() { _ = tx.Rollback() }() // no effect after the commit
	names, err := partialIndexes(tx)
	if err != nil {
		return false, false, fmt.Errorf("list the partial indexes: %w", err)
	}
	for _, name := range names {
		if _, err := tx.Exec("REINDEX main." + quoteName(name)); err != nil {
			// The file is damaged beyond this index, so it stays refused.
			log.Printf("integrity check failed, and index %s could not be rebuilt: %v", name, err)
			return false, false, nil
		}
	}
	var result string
	if err := tx.QueryRow("PRAGMA integrity_check;").Scan(&result); err != nil {
		return false, false, err
	}
	if result != "ok" {
		return false, false, nil
	}
	if err := tx.Commit(); err != nil {
		return false, false, err
	}
	return true, true, nil
}

func partialIndexes(tx *sql.Tx) (names []string, err error) {
	rows, err := tx.Query(`
		SELECT i.name FROM pragma_table_list AS t, pragma_index_list(t.name, 'main') AS i
		WHERE t.schema = 'main' AND i.partial`)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// lostEveryRecord reports whether the table is empty in the copy while its
// index in the live file still lists records. VACUUM INTO does not copy the
// indexes of an empty table, so the copy cannot show it. An index that cannot
// be read counts too: nothing then shows that the table was empty.
func (db *Database) lostEveryRecord(ctx context.Context, copied *sql.Conn, x snapshotIndex) bool {
	var hasRows, listed bool
	err := copied.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM snapshot."+quoteName(x.table)+" NOT INDEXED)").Scan(&hasRows) // #nosec G202 -- the name is quoted.
	if err == nil && hasRows {
		return false
	}
	// On its own connection, because SQLCipher disables one that fails to
	// decrypt a page.
	err = errors.Join(err, db.Conn.QueryRowContext(ctx, fmt.Sprintf("SELECT EXISTS (SELECT rowid FROM main.%s INDEXED BY %s)", // #nosec G201 -- both names are quoted.
		quoteName(x.table), quoteName(x.name))).Scan(&listed))
	if err != nil {
		db.dropIdleConnections()
	}
	return listed || err != nil
}

type snapshotIndex struct {
	name, table string
	// listsEveryRow is false for a partial index, whose surplus entries are
	// of records that exist, and for a table without rowids to compare.
	listsEveryRow bool
}

func snapshotIndexes(ctx context.Context, conn *sql.Conn) (indexes []snapshotIndex, err error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT i.name, t.name, NOT i.partial AND NOT t.wr
		FROM pragma_table_list AS t, pragma_index_list(t.name, 'snapshot') AS i
		WHERE t.schema = 'snapshot' AND NOT (t.wr AND i.origin = 'pk')
		ORDER BY t.name, i.name`)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var x snapshotIndex
		if err := rows.Scan(&x.name, &x.table, &x.listsEveryRow); err != nil {
			return nil, err
		}
		indexes = append(indexes, x)
	}
	return indexes, rows.Err()
}

func quoteName(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// dropIdleConnections closes the pool's idle connections, so the next
// statement runs on a newly opened one. database/sql keeps two idle
// connections by default; that default is restored afterwards.
func (db *Database) dropIdleConnections() {
	db.Conn.SetMaxIdleConns(0)
	db.Conn.SetMaxIdleConns(defaultMaxIdleConnections)
}

// defaultMaxIdleConnections is database/sql's own default.
const defaultMaxIdleConnections = 2

// SwapInSnapshot atomically replaces the live database file with the
// .bak snapshot produced by InformativeSelfHeal. Steps:
//
//  1. Close the live connection.
//  2. Move the live file aside to <path>.corrupt (kept for forensics).
//  3. Rename <path>.bak → <path>.
//  4. Re-open the live file.
//
// On POSIX systems os.Rename is atomic when source and destination
// are on the same filesystem, which is always the case here because
// the snapshot was written next to the live file.
//
// Returns a fresh *Database handle. The caller MUST replace any old
// pointer with this one because the original was Closed during step 1.
func (db *Database) SwapInSnapshot(livePath string) (*Database, error) {
	snapshotPath := livePath + ".bak"
	corruptPath := livePath + ".corrupt"

	info, err := os.Stat(snapshotPath)
	if err != nil {
		return nil, fmt.Errorf("swap: snapshot %s missing: %w", snapshotPath, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("swap: snapshot is not a regular file: %s", snapshotPath)
	}
	if err := checkSnapshotIntegrity(snapshotPath); err != nil {
		return nil, fmt.Errorf("swap: snapshot integrity %s: %w", snapshotPath, err)
	}
	if err := removeIfExists(corruptPath); err != nil {
		return nil, fmt.Errorf("swap: clear stale corrupt %s: %w", corruptPath, err)
	}

	// Step 1: Close the live connection so the file can be moved.
	if err := db.Close(); err != nil {
		return nil, fmt.Errorf("swap: close live: %w", err)
	}

	// Step 2: Move the live file aside.
	movedLive := false
	if _, err := os.Stat(livePath); err == nil {
		if err := os.Rename(livePath, corruptPath); err != nil {
			return nil, fmt.Errorf("swap: rename live → corrupt: %w", err)
		}
		movedLive = true
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("swap: stat live %s: %w", livePath, err)
	}

	// Step 3: Move the snapshot into place. If this fails, try to
	// roll the live file back so the user is never left without any
	// database at all.
	if err := os.Rename(snapshotPath, livePath); err != nil {
		if movedLive {
			if restoreErr := os.Rename(corruptPath, livePath); restoreErr != nil {
				return nil, fmt.Errorf("swap: rename snapshot → live: %w; rollback live: %v", err, restoreErr) //nolint:errorlint // the rollback failure is reported, not wrapped: callers match the swap error
			}
		}
		return nil, fmt.Errorf("swap: rename snapshot → live: %w", err)
	}

	// Step 4: Re-open. The fresh handle is what the caller should
	// hold from this point on.
	return InitDB(livePath)
}

// SwapInEncryptedSnapshot is the SQLCipher-aware variant of
// SwapInSnapshot. It verifies the snapshot with the active user's DEK
// before closing the live handle, then reopens the published live file
// as encrypted data.
func (db *Database) SwapInEncryptedSnapshot(livePath string, dek []byte) (*Database, error) {
	snapshotPath := livePath + ".bak"
	corruptPath := livePath + ".corrupt"

	info, err := os.Stat(snapshotPath)
	if err != nil {
		return nil, fmt.Errorf("swap: snapshot %s missing: %w", snapshotPath, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("swap: snapshot is not a regular file: %s", snapshotPath)
	}
	if err := CheckEncryptedSnapshotIntegrity(snapshotPath, dek); err != nil {
		return nil, fmt.Errorf("swap: encrypted snapshot integrity %s: %w", snapshotPath, err)
	}
	if err := removeIfExists(corruptPath); err != nil {
		return nil, fmt.Errorf("swap: clear stale corrupt %s: %w", corruptPath, err)
	}

	if err := db.Close(); err != nil {
		return nil, fmt.Errorf("swap: close live: %w", err)
	}

	movedLive := false
	if _, err := os.Stat(livePath); err == nil {
		if err := os.Rename(livePath, corruptPath); err != nil {
			return nil, fmt.Errorf("swap: rename live → corrupt: %w", err)
		}
		movedLive = true
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("swap: stat live %s: %w", livePath, err)
	}

	if err := os.Rename(snapshotPath, livePath); err != nil {
		if movedLive {
			if restoreErr := os.Rename(corruptPath, livePath); restoreErr != nil {
				return nil, fmt.Errorf("swap: rename snapshot → live: %w; rollback live: %v", err, restoreErr) //nolint:errorlint // the rollback failure is reported, not wrapped: callers match the swap error
			}
		}
		return nil, fmt.Errorf("swap: rename snapshot → live: %w", err)
	}

	return InitEncryptedDB(livePath, dek)
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// CheckEncryptedSnapshotIntegrity verifies that an encrypted snapshot is
// readable with the given DEK and passes both SQLite and SQLCipher
// integrity checks.
func CheckEncryptedSnapshotIntegrity(path string, dek []byte) error {
	encrypted, err := IsEncryptedFile(path)
	if err != nil {
		return err
	}
	if !encrypted {
		return fmt.Errorf("snapshot is not encrypted: %s", path)
	}

	dsn, err := encryptedDSN(path, dek)
	if err != nil {
		return err
	}
	conn, err := sql.Open(sqlitedriver.Name, dsn)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	return requireEncryptedIntegrity(conn)
}

func checkSnapshotIntegrity(path string) error {
	conn, err := sql.Open(sqlitedriver.Name, path)
	if err != nil {
		return err
	}

	var result string
	queryErr := conn.QueryRow("PRAGMA integrity_check;").Scan(&result)
	closeErr := conn.Close()
	if queryErr != nil {
		return queryErr
	}
	if closeErr != nil {
		return closeErr
	}
	if result != "ok" {
		return fmt.Errorf("integrity_check returned %q", result)
	}
	return nil
}
