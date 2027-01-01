// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"
)

// Two open copies of GoPMgr can hold the same record. A save made from an
// older state of it writes nothing (PROJ-10, owner decision 2026-12-31; charts
// have followed the same rule since REL-04). These are the two outcomes.
var (
	// ErrRecordChanged: another save replaced the state this one started from.
	ErrRecordChanged = errors.New("changed in another window since you opened it, so your changes were not saved")
	// ErrRecordDeleted: the record is gone. Saving it would bring it back.
	ErrRecordDeleted = errors.New("deleted in another window since you opened it, so your changes were not saved")
)

// RecordChanged is ErrRecordChanged naming the kind of record, such as
// "sprint".
func RecordChanged(what string) error { return fmt.Errorf("this %s was %w", what, ErrRecordChanged) }

// RecordDeleted is ErrRecordDeleted naming the kind of record. It is also
// notFound, the error of a read that does not find the record.
func RecordDeleted(what string, notFound error) error {
	return &recordDeletedError{what: what, notFound: notFound}
}

type recordDeletedError struct {
	what     string
	notFound error
}

func (e *recordDeletedError) Error() string {
	return fmt.Sprintf("this %s was %v", e.what, ErrRecordDeleted)
}

func (e *recordDeletedError) Unwrap() []error { return []error{ErrRecordDeleted, e.notFound} }

// SameContent reports whether two records hold the same values as they are
// sent to the screens. A missing list and an empty one are the same, because
// a screen may return either.
func SameContent(a, b any) (bool, error) {
	plainA, err := plainContent(a)
	if err != nil {
		return false, err
	}
	plainB, err := plainContent(b)
	if err != nil {
		return false, err
	}
	return reflect.DeepEqual(plainA, plainB), nil
}

func plainContent(v any) (any, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("compare records: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber() // a float64 would make two large amounts equal
	var plain any
	if err := decoder.Decode(&plain); err != nil {
		return nil, fmt.Errorf("compare records: %w", err)
	}
	return withoutEmpty(plain), nil
}

// withoutEmpty makes empty lists and objects nil and drops them from the
// objects that hold them.
func withoutEmpty(v any) any {
	switch v := v.(type) {
	case []any:
		if len(v) == 0 {
			return nil
		}
		for i := range v {
			v[i] = withoutEmpty(v[i])
		}
		return v
	case map[string]any:
		for key, value := range v {
			if kept := withoutEmpty(value); kept == nil {
				delete(v, key)
			} else {
				v[key] = kept
			}
		}
		if len(v) == 0 {
			return nil
		}
		return v
	}
	return v
}

// timestampAfter is the current time, or just after stored when the clock has
// not moved past it. A record's updated_at says which save wrote it, so two
// saves must not share one; the Windows clock can give them the same time.
func timestampAfter(stored string) timestampCapture {
	now := captureTimestamp()
	before, err := time.Parse(time.RFC3339Nano, stored)
	if err != nil || now.unixNano > before.UnixNano() {
		return now
	}
	next := before.UTC().Add(time.Nanosecond)
	return timestampCapture{text: next.Format(timestampLayout), unixNano: next.UnixNano()}
}

// TimestampAfter is timestampAfter's text, for records kept in other packages.
func TimestampAfter(stored string) string { return timestampAfter(stored).text }

// sameTime compares stored and sent timestamps by the moment they name: some
// records carry a time.Time, which loses trailing zeros on the way.
func sameTime(a, b string) bool {
	timeA, errA := time.Parse(time.RFC3339Nano, a)
	timeB, errB := time.Parse(time.RFC3339Nano, b)
	return errA == nil && errB == nil && timeA.Equal(timeB)
}

// rowStore is a database or one transaction on it.
type rowStore interface {
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

// CheckRevision decides a save of an existing record that says, by its
// updated_at, which stored state it was made from. unchanged means that the
// save holds what is already stored, which is no conflict and needs no write.
func CheckRevision(what, sentAt, storedAt string, sent, stored any) (unchanged bool, err error) {
	if sameTime(sentAt, storedAt) {
		return false, nil
	}
	same, err := SameContent(sent, stored)
	if err != nil || same {
		return same, err
	}
	return false, RecordChanged(what)
}
