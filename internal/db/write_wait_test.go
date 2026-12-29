// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// saveBehindWrite runs save while another connection to the same file has an
// uncommitted write, commits that write after hold, and returns save's error.
// A save that ends before the commit did not wait for its turn. hold gives
// such a save time to fail.
func saveBehindWrite(t *testing.T, other *Database, hold time.Duration, write func(tx *sql.Tx) error, save func() error) error {
	t.Helper()
	tx, err := other.Conn.Begin()
	if err != nil {
		t.Fatalf("begin the other write: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := write(tx); err != nil {
		t.Fatalf("the other write: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- save() }()
	select {
	case err := <-done:
		t.Fatalf("the save did not wait for the write in progress; it returned %v", err)
	case <-time.After(hold):
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit the other write: %v", err)
	}
	return <-done
}

// Two saves that overlap must both be stored. Every save reads before it
// writes, and SQLite refuses at once, without its busy timeout, to turn a
// transaction that has read into a writing one while another connection
// writes; the user then saw "database is locked" (REL-13).
func TestSaveWaitsForAnotherConnectionsWrite(t *testing.T) {
	dek := make([]byte, 32)
	for name, open := range map[string]func(string) (*Database, error){
		"plain":     InitDB,
		"encrypted": func(path string) (*Database, error) { return InitEncryptedDB(path, dek) },
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "wait.gopmgr")
			var handles [2]*Database
			for i := range handles {
				d, err := open(path)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = d.Close() })
				handles[i] = d
			}
			d, other := handles[0], handles[1]
			project, err := d.UpsertProject(Project{Name: "Before"})
			if err != nil {
				t.Fatal(err)
			}
			err = saveBehindWrite(t, other, 200*time.Millisecond, func(tx *sql.Tx) error {
				_, err := tx.Exec(`UPDATE project SET name = 'Renamed meanwhile' WHERE id = ?`, project.ID)
				return err
			}, func() error {
				_, err := d.SaveDocument(Document{ProjectID: project.ID, Kind: "charter_word", Title: "Charter"})
				return err
			})
			if err != nil {
				t.Fatalf("save after the other write finished: %v", err)
			}
			stored, err := d.GetProject()
			if err != nil || stored.Name != "Renamed meanwhile" {
				t.Errorf("project name = %q, %v; want the other connection's write kept", stored.Name, err)
			}
			documents, err := d.ListDocuments(project.ID, "")
			if err != nil || len(documents) != 1 {
				t.Errorf("stored documents = %d, %v; want the waiting save stored once", len(documents), err)
			}
		})
	}
}

// Updating one of the largest charts keeps the project locked for about 10 s
// on the minimum computer. Another save used to give up after 5 s, and the user's
// change was not stored (MI-8).
func TestSaveWaitsForALongWrite(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "long.gopmgr")
	var handles [2]*Database
	for i := range handles {
		d, err := InitDB(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = d.Close() })
		handles[i] = d
	}
	d, other := handles[0], handles[1]
	project, err := d.UpsertProject(Project{Name: "Long write"})
	if err != nil {
		t.Fatal(err)
	}
	err = saveBehindWrite(t, other, 6*time.Second, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE project SET name = 'Renamed meanwhile' WHERE id = ?`, project.ID)
		return err
	}, func() error {
		_, err := d.SaveDocument(Document{ProjectID: project.ID, Kind: "charter_word", Title: "Charter"})
		return err
	})
	if err != nil {
		t.Fatalf("save after a long write: %v", err)
	}
	documents, err := d.ListDocuments(project.ID, "")
	if err != nil || len(documents) != 1 {
		t.Errorf("stored documents = %d, %v; want the waiting save stored once", len(documents), err)
	}
}

// A repair waits for the saves under way before it copies the project, while
// every other call waits for the repair. A save that never ends must not hold
// them all up for good.
func TestCloseAndWaitGivesUpWhenAWriteDoesNotEnd(t *testing.T) {
	d, err := InitDB(filepath.Join(t.TempDir(), "close.gopmgr"))
	if err != nil {
		t.Fatal(err)
	}
	tx, err := d.Conn.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := d.CloseAndWait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("CloseAndWait with a write under way = %v, want the deadline", err)
	}
}
