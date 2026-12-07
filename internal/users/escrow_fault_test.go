// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package users

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

// errEscrowFault is the database failure the escrow sweeps inject.
var errEscrowFault = errors.New("injected escrow database failure")

// escrowFault is the failure one run injects.
type escrowFault struct {
	at       int    // the statement to fail, 1-based; 0 fails none
	read     bool   // fail reading the at-th statement's rows, not the statement
	alsoFail string // a statement that fails every time it runs, such as a ROLLBACK TO
}

// escrowCall is one statement the store sent, normalized.
type escrowCall struct {
	query string
	rows  bool // sent as a query, so it has rows to read
}

// escrowFaults fails statements the store sends to SQLite, or the reading
// of their rows. While armed it records every statement. It sits below
// database/sql, so the operation under test runs its real code, transaction
// and savepoints included.
type escrowFaults struct {
	mu    sync.Mutex
	armed bool
	fault escrowFault
	calls []escrowCall
}

func (f *escrowFaults) arm(fault escrowFault) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.armed, f.fault, f.calls = true, fault, nil
}

func (f *escrowFaults) disarm() []escrowCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.armed = false
	return f.calls
}

// next records a statement and reports whether it fails, or its rows do.
func (f *escrowFaults) next(query string, rows bool) (failStatement, failRead bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.armed {
		return false, false
	}
	query = strings.Join(strings.Fields(query), " ")
	f.calls = append(f.calls, escrowCall{query: query, rows: rows})
	if query == f.fault.alsoFail {
		return true, false
	}
	if len(f.calls) == f.fault.at {
		return !f.fault.read, f.fault.read
	}
	return false, false
}

// escrowFaultRows fails the first read of a statement's rows.
type escrowFaultRows struct{ driver.Rows }

func (escrowFaultRows) Next([]driver.Value) error { return errEscrowFault }

type escrowFaultConnector struct {
	drv    driver.Driver
	dsn    string
	faults *escrowFaults
}

func (c *escrowFaultConnector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.drv.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	return &escrowFaultConn{Conn: conn, faults: c.faults}, nil
}

func (c *escrowFaultConnector) Driver() driver.Driver { return c.drv }

// escrowFaultConn passes every interface the SQLite connection implements
// through, so database/sql takes the same path as without it.
type escrowFaultConn struct {
	driver.Conn
	faults *escrowFaults
}

func (c *escrowFaultConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if fail, _ := c.faults.next(query, false); fail {
		return nil, errEscrowFault
	}
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func (c *escrowFaultConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	failStatement, failRead := c.faults.next(query, true)
	if failStatement {
		return nil, errEscrowFault
	}
	rows, err := c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
	if err != nil || !failRead {
		return rows, err
	}
	return escrowFaultRows{rows}, nil
}

func (c *escrowFaultConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	return c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, query)
}

func (c *escrowFaultConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
}

func (c *escrowFaultConn) Ping(ctx context.Context) error {
	return c.Conn.(driver.Pinger).Ping(ctx)
}

func (c *escrowFaultConn) IsValid() bool {
	return c.Conn.(driver.Validator).IsValid()
}

// installEscrowFaults reopens store's database through escrowFaults.
func installEscrowFaults(t *testing.T, store *Store) *escrowFaults {
	t.Helper()
	drv := store.conn.Driver()
	probe, err := drv.Open(filepath.Join(store.rootDir, "system.db"))
	if err != nil {
		t.Fatalf("open probe connection: %v", err)
	}
	for name, ok := range map[string]bool{
		"ExecerContext":      is[driver.ExecerContext](probe),
		"QueryerContext":     is[driver.QueryerContext](probe),
		"ConnPrepareContext": is[driver.ConnPrepareContext](probe),
		"ConnBeginTx":        is[driver.ConnBeginTx](probe),
		"Pinger":             is[driver.Pinger](probe),
		"Validator":          is[driver.Validator](probe),
	} {
		if !ok {
			t.Fatalf("the SQLite connection no longer implements driver.%s; update escrowFaultConn", name)
		}
	}
	for name, ok := range map[string]bool{
		"NamedValueChecker": is[driver.NamedValueChecker](probe),
		"SessionResetter":   is[driver.SessionResetter](probe),
	} {
		if ok {
			t.Fatalf("the SQLite connection now implements driver.%s; pass it through escrowFaultConn", name)
		}
	}
	if err := probe.Close(); err != nil {
		t.Fatalf("close probe connection: %v", err)
	}
	if err := store.conn.Close(); err != nil {
		t.Fatalf("close store pool: %v", err)
	}
	faults := &escrowFaults{}
	// The DSN Open uses; the pragmas are checked below.
	dsn := filepath.Join(store.rootDir, "system.db") + "?_foreign_keys=on&_journal_mode=WAL&_busy_timeout=5000"
	store.conn = sql.OpenDB(&escrowFaultConnector{drv: drv, dsn: dsn, faults: faults})
	var foreignKeys, busyTimeout int
	var journalMode string
	if err := store.conn.QueryRow(`PRAGMA foreign_keys`).Scan(&foreignKeys); err != nil || foreignKeys != 1 {
		t.Fatalf("foreign_keys = %d, %v; want 1", foreignKeys, err)
	}
	if err := store.conn.QueryRow(`PRAGMA journal_mode`).Scan(&journalMode); err != nil || journalMode != "wal" {
		t.Fatalf("journal_mode = %q, %v; want wal", journalMode, err)
	}
	if err := store.conn.QueryRow(`PRAGMA busy_timeout`).Scan(&busyTimeout); err != nil || busyTimeout != 5000 {
		t.Fatalf("busy_timeout = %d, %v; want 5000", busyTimeout, err)
	}
	return faults
}

func is[T any](v any) bool {
	_, ok := v.(T)
	return ok
}

// escrowFaultState is escrowIterationState plus the account and succession
// rows an escrow operation may change.
func escrowFaultState(t *testing.T, store *Store) map[string][][]driver.Value {
	t.Helper()
	state := escrowIterationState(t, store)
	for name, query := range map[string]string{
		"users":      `SELECT * FROM users ORDER BY username`,
		"super":      `SELECT * FROM super_admin ORDER BY id`,
		"succession": `SELECT * FROM super_succession ORDER BY id`,
	} {
		rows, err := store.conn.Query(query)
		if err != nil {
			t.Fatalf("snapshot %s: %v", name, err)
		}
		if _, state[name], err = readEscrowIterationRows(rows); err != nil {
			t.Fatalf("snapshot %s: %v", name, err)
		}
	}
	return state
}

// escrowFaultCase is one operation to sweep: every statement it sends is
// failed in turn, on a fresh store.
type escrowFaultCase struct {
	name string
	// arrange builds the store and returns the operation under test. The
	// store is built once and each run gets a copy of it.
	arrange func(t *testing.T) (*Store, func(*Store) error)
	// want is the operation's result without a fault (nil for success).
	want error
	// absorbs names the savepoint, if any, whose failures the operation
	// rolls back and does not return; absorbed then checks the outcome. A
	// failure of the SAVEPOINT or RELEASE statement itself is not absorbed.
	absorbs  string
	absorbed func(t *testing.T, store *Store, err error, before, after map[string][][]driver.Value)
}

// runEscrowFaultSweep fails each statement of tc's operation in turn, then
// the reading of each query's rows, and, inside an absorbing savepoint, each
// statement again with the ROLLBACK TO failing too. A failure must come back
// as errEscrowFault with every row as it was, unless the savepoint absorbed
// it.
func runEscrowFaultSweep(t *testing.T, tc escrowFaultCase) {
	t.Helper()
	built, op := tc.arrange(t)
	if err := built.Close(); err != nil {
		t.Fatalf("close the arranged store: %v", err)
	}
	arranged := &storeTemplate{leaf: filepath.Base(built.rootDir), root: built.rootDir}
	store, _, _ := storeFromTemplate(t, arranged)
	faults := installEscrowFaults(t, store)
	faults.arm(escrowFault{})
	err := op(store)
	trace := faults.disarm()
	if !errors.Is(err, tc.want) {
		t.Fatalf("without a fault: %v, want %v", err, tc.want)
	}
	if len(trace) == 0 {
		t.Fatal("the operation sent no statements")
	}
	absorbed := make([]bool, len(trace))
	if tc.absorbs != "" {
		open := false
		for i, call := range trace {
			switch call.query {
			case "SAVEPOINT " + tc.absorbs:
				open = true
				continue
			case "RELEASE " + tc.absorbs:
				open = false
			}
			absorbed[i] = open
		}
		if !slices.Contains(absorbed, true) {
			t.Fatalf("the operation never entered savepoint %s", tc.absorbs)
		}
	}

	run := func(name string, fault escrowFault, absorb bool) {
		call := trace[fault.at-1]
		t.Run(name, func(t *testing.T) {
			store, _, _ := storeFromTemplate(t, arranged)
			faults := installEscrowFaults(t, store)
			before := escrowFaultState(t, store)
			faults.arm(fault)
			err := op(store)
			calls := faults.disarm()
			if len(calls) < fault.at || calls[fault.at-1] != call {
				t.Fatalf("statement %d is not %q this run", fault.at, call.query)
			}
			after := escrowFaultState(t, store)
			if absorb {
				tc.absorbed(t, store, err, before, after)
				return
			}
			if !errors.Is(err, errEscrowFault) {
				t.Errorf("failing %q returned %v, want the injected failure", call.query, err)
			}
			for name, want := range before {
				if !reflect.DeepEqual(after[name], want) {
					t.Errorf("failing %q changed persisted %s", call.query, name)
				}
			}
		})
	}
	for k, call := range trace {
		at := k + 1
		run(fmt.Sprintf("call_%02d", at), escrowFault{at: at}, absorbed[k])
		if call.rows {
			run(fmt.Sprintf("call_%02d_read", at), escrowFault{at: at, read: true}, absorbed[k])
		}
		if absorbed[k] {
			// The savepoint cannot be rolled back, so nothing can be
			// absorbed: the failure must come back whole.
			run(fmt.Sprintf("call_%02d_rollback_fails", at), escrowFault{at: at, alsoFail: "ROLLBACK TO " + tc.absorbs}, false)
		}
	}
}
