// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Recovery-code changes that overlap another account change wait for it and
// then act on what it stored. They used to read first and then fail with
// "database is locked" (REL-14). The 200 ms only gives a change that does not
// wait time to go wrong, so a slow machine cannot fail this test.
func TestRecoveryChangesWaitForAnotherAccountChange(t *testing.T) {
	const newPassword = "a new long passphrase"
	reset := func(s *Store, code string) error { return s.ResetWithRecoveryCode("alice", code, newPassword) }
	for name, tc := range map[string]struct {
		meanwhile string
		change    func(s *Store, code string) error
		want      error
		wantReset bool
	}{
		"reset during an unrelated change": {
			`UPDATE users SET display_name = 'Alice B' WHERE username = 'alice'`, reset, nil, true},
		"reset with a code used meanwhile": {
			`UPDATE recovery_codes SET used = 1 WHERE username = 'alice'`, reset, ErrInvalidRecoveryCode, false},
		"first codes when another request issued them meanwhile": {
			`INSERT INTO recovery_codes (username, code_hash, created_at) VALUES ('alice', 'theirs', '')`,
			func(s *Store, _ string) error { _, err := s.IssueInitialRecoveryCodes("alice", nil); return err },
			ErrRecoveryCodesExist, false},
	} {
		t.Run(name, func(t *testing.T) {
			store := newRecoveryTestStore(t)
			if _, err := store.CreateAccount("alice", "Alice", "the old passphrase", false); err != nil {
				t.Fatal(err)
			}
			_, _, dek, err := store.SignIn("alice", "the old passphrase")
			if err != nil {
				t.Fatal(err)
			}
			code := ""
			if tc.want != ErrRecoveryCodesExist {
				codes, err := store.IssueRecoveryCodes("alice", dek)
				if err != nil {
					t.Fatal(err)
				}
				code = codes[0]
			}
			ctx := context.Background()
			other, err := store.conn.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = other.Close() }()
			for _, statement := range []string{`BEGIN IMMEDIATE`, tc.meanwhile} {
				if _, err := other.ExecContext(ctx, statement); err != nil {
					t.Fatalf("%s: %v", statement, err)
				}
			}
			done := make(chan error, 1)
			go func() { done <- tc.change(store, code) }()
			time.Sleep(200 * time.Millisecond)
			if _, err := other.ExecContext(ctx, `COMMIT`); err != nil {
				t.Fatal(err)
			}
			if err := <-done; !errors.Is(err, tc.want) {
				t.Errorf("change = %v, want %v", err, tc.want)
			}
			_, _, _, err = store.SignIn("alice", newPassword)
			if reset := err == nil; reset != tc.wantReset {
				t.Errorf("sign-in with the new password: %v; want it to work: %t", err, tc.wantReset)
			}
		})
	}
}
