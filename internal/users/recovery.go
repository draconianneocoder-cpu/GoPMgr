// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package users

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"gopmgr/internal/auth"
	"gopmgr/internal/crypto"
)

// RecoveryCodeCount is the number of one-time codes generated at
// account creation. Eight is the conventional count (matches GitHub /
// 1Password). Each code carries 80 bits of entropy.
const RecoveryCodeCount = 8

// rawCodeBytes is the entropy per code. 10 bytes → 16 base32 chars
// after stripping padding, displayed as two groups of 8 with a dash.
const rawCodeBytes = 10

// ErrInvalidRecoveryCode is returned when the supplied code does not
// match any unused hash for the user. Indistinguishable from "no
// such user" at the GUI level to avoid enumeration.
var ErrInvalidRecoveryCode = errors.New("users: invalid or used recovery code")

// ErrLegacyRecoveryCode is returned when a recovery code verifies but was
// issued before ADR-001 and carries no wrapped DEK, while the account
// already has a DEK. Using it would mean replacing the key, which makes
// every encrypted project unreadable, so the reset is refused and nothing
// changes. It is only returned after the code verifies, so it reveals
// nothing to someone who does not hold one of the account's codes.
// The text is shown to the user; RecoveryReset.svelte matches "older
// version of GoPMgr" (docs/ERROR_HANDLING.md).
var ErrLegacyRecoveryCode = errors.New("This recovery code is from an older version of GoPMgr and can't unlock your encryption key, so nothing was changed.")

// ErrRecoveryCodesExist is returned by IssueInitialRecoveryCodes when the
// account already has recovery codes, used or not. Making new ones then
// goes through PrepareRecoveryCodes, which needs the current password.
var ErrRecoveryCodesExist = errors.New("users: the account already has recovery codes")

// migrateRecoveryTable is called by Store.migrate() (system.db
// migration step). Idempotent; safe to re-run.
func (s *Store) migrateRecoveryTable() error {
	_, err := s.conn.Exec(`
		CREATE TABLE IF NOT EXISTS recovery_codes (
			id          INTEGER PRIMARY KEY AUTOINCREMENT,
			username    TEXT NOT NULL,
			code_hash   TEXT NOT NULL,         -- Argon2id PHC hash
			used        INTEGER NOT NULL DEFAULT 0,
			used_at     TEXT NOT NULL DEFAULT '',
			created_at  TEXT NOT NULL,
			FOREIGN KEY (username) REFERENCES users(username) ON DELETE CASCADE
		);
		CREATE INDEX IF NOT EXISTS idx_recovery_user ON recovery_codes(username, used);
	`)
	return err
}

// IssueRecoveryCodes generates RecoveryCodeCount fresh codes for the
// given username, hashes them with Argon2id, and stores the hashes.
// The plaintext codes are returned to the caller exactly ONCE — they
// MUST be shown to the user and never persisted in plaintext.
//
// When dek is non-nil (ADR-001), each code additionally stores the
// user's DEK wrapped by that code's plaintext, so a later
// ResetWithRecoveryCode can re-wrap the same DEK and the user's
// encrypted projects survive the password reset. A nil dek issues
// plain codes (legacy behaviour, valid only while the user has no
// encrypted data).
//
// Calling IssueRecoveryCodes a second time invalidates any unused
// previous codes (delete-then-insert in one transaction), matching
// the "rotate codes" UX users expect.
func (s *Store) IssueRecoveryCodes(username string, dek []byte) ([]string, error) {
	return s.issueRecoveryCodes(username, dek, false)
}

// IssueInitialRecoveryCodes is IssueRecoveryCodes for an account that has
// no recovery codes yet, as after creating the account or its first
// sign-in. It needs no password, so it never replaces codes: an account
// with any, used or not, returns ErrRecoveryCodesExist and nothing
// changes. The check and the write are one transaction.
func (s *Store) IssueInitialRecoveryCodes(username string, dek []byte) ([]string, error) {
	return s.issueRecoveryCodes(username, dek, true)
}

func (s *Store) issueRecoveryCodes(username string, dek []byte, initial bool) ([]string, error) {
	if err := ValidateUsername(username); err != nil {
		return nil, err
	}
	// Verify the user exists.
	var count int
	if err := s.conn.QueryRow(`SELECT COUNT(*) FROM users WHERE username = ?`, username).Scan(&count); err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, ErrNoSuchUser
	}

	set, err := newRecoveryCodeSet(dek)
	if err != nil {
		return nil, err
	}

	// Not tested: this Begin's own error is not independently forceable.
	// The closed-store technique used elsewhere in this package trips the
	// user-existence QueryRow above first, since it's this function's
	// genuine first DB call — unlike ResetWithRecoveryCode's tx.Begin(),
	// which IS its first DB call and is forceable (see recovery_test.go).
	tx, err := s.conn.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := checkSystemSchema(context.Background(), tx); err != nil {
		return nil, err
	}
	if initial {
		var existing int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM recovery_codes WHERE username = ?`, username).Scan(&existing); err != nil {
			return nil, err
		}
		if existing > 0 {
			return nil, ErrRecoveryCodesExist
		}
	}
	if err := replaceRecoveryCodes(context.Background(), tx, username, set); err != nil {
		return nil, err
	}
	// Not tested: no portable way to force a COMMIT failure against
	// SQLite short of a deferred-constraint or disk-level fault this
	// package has no injection point for. Same class as
	// ResetWithRecoveryCode's own tx.Commit() check below.
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return set.plain, nil
}

// recoveryCodeSet is a freshly generated set of codes: the plaintext shown
// to the user once, and the hashes and DEK wraps that are stored.
type recoveryCodeSet struct {
	plain, hashes, wraps []string
}

// newRecoveryCodeSet generates RecoveryCodeCount codes. With a nil dek the
// codes carry no DEK wrap (legacy codes; see HasLegacyRecoveryCodeWraps).
func newRecoveryCodeSet(dek []byte) (recoveryCodeSet, error) {
	set := recoveryCodeSet{
		plain:  make([]string, RecoveryCodeCount),
		hashes: make([]string, RecoveryCodeCount),
		wraps:  make([]string, RecoveryCodeCount),
	}
	for i := 0; i < RecoveryCodeCount; i++ {
		code, err := generateCode()
		if err != nil {
			return recoveryCodeSet{}, err
		}
		hash, err := auth.HashPassword(canonicalise(code))
		if err != nil {
			return recoveryCodeSet{}, err
		}
		set.plain[i] = code
		set.hashes[i] = hash
		if dek != nil {
			wrap, err := crypto.WrapKey(dek, canonicalise(code))
			if err != nil {
				return recoveryCodeSet{}, err
			}
			set.wraps[i] = wrap
		}
	}
	return set, nil
}

// replaceRecoveryCodes deletes username's codes and stores set through q,
// which the caller runs inside a transaction.
func replaceRecoveryCodes(ctx context.Context, q accountWriter, username string, set recoveryCodeSet) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM recovery_codes WHERE username = ?`, username); err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for i, h := range set.hashes {
		if _, err := q.ExecContext(ctx,
			`INSERT INTO recovery_codes (username, code_hash, wrapped_dek, created_at) VALUES (?, ?, ?, ?)`,
			username, h, set.wraps[i], now,
		); err != nil {
			return err
		}
	}
	return nil
}

// ResetWithRecoveryCode verifies the recovery code, marks it used,
// and updates the user's password hash to a fresh Argon2id hash of
// newPassword. Returns ErrInvalidRecoveryCode on no match.
//
// A reset never replaces the user's DEK: it re-wraps the same DEK under
// the new password. A legacy code (no wrap) cannot unlock the DEK, so it
// is refused with ErrLegacyRecoveryCode and nothing is written — the code
// stays unused and the old password keeps working. The one exception is
// an account that has no DEK yet (created before ADR-001 and not signed in
// since): there is no key to keep, so the password is reset and the DEK
// is created at the next sign-in, as SignIn does for such accounts.
//
// Verification scans every unused hash for the user and tries
// auth.VerifyPassword on each. The fixed-time Argon2 cost makes this
// O(n) but n ≤ 8, which is fine. A code that matches none costs
// RecoveryCodeCount checks whatever the account (SEC-04 item 4): checks
// the account's unused codes do not use, or all of them for an unknown
// name, are spent by verifyUnknownAccount. The new password is validated
// first, so a weak one is refused alike for every name.
func (s *Store) ResetWithRecoveryCode(username, code, newPassword string) error {
	if err := ValidatePassword(newPassword); err != nil {
		return err
	}
	canon := canonicalise(code)
	if err := ValidateUsername(username); err != nil {
		spendRecoveryChecks(canon, 0)
		return ErrInvalidRecoveryCode
	}

	// Begin the transaction now so scan and write are in the same
	// transaction. rows is closed explicitly before the first write
	// to avoid a cursor-open-across-write conflict in SQLite.
	// Note: a plain deferred BEGIN does not fully eliminate a TOCTOU
	// race under concurrent callers (BEGIN IMMEDIATE would), but
	// simultaneous recovery resets are not an expected workload for a
	// single-user desktop app.
	tx, err := s.conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := checkSystemSchema(context.Background(), tx); err != nil {
		return err
	}
	var matchID int64 = -1
	checked := 0
	var matchWrap string
	// Close the cursor inside this scope before write ops to avoid cursor-across-write conflict.
	if err := func() (err error) {
		rows, err := tx.Query(
			`SELECT id, code_hash, wrapped_dek FROM recovery_codes WHERE username = ? AND used = 0`,
			username,
		)
		if err != nil {
			return err
		}
		defer func() {
			if closeErr := rows.Close(); closeErr != nil {
				err = errors.Join(err, closeErr)
			}
		}()
		for rows.Next() {
			var id int64
			var hash, wrap string
			// Not tested: id/code_hash/wrapped_dek are all columns this
			// same package writes with matching Go types (int64, string,
			// string), so Scan has no realistic way to encounter a
			// type mismatch under normal operation -- unlike
			// migrateDEKColumns' PRAGMA table_info scan (see dek.go),
			// this isn't even a fixed system-table shape, it's simply
			// that every writer of this table is this file.
			if err := rows.Scan(&id, &hash, &wrap); err != nil {
				return err
			}
			checked++
			if auth.VerifyPassword(canon, hash) == nil {
				matchID = id
				matchWrap = wrap
				break
			}
		}
		// Not tested: fires only on a mid-iteration cursor I/O error, the
		// same class of failure as migrateDEKColumns' rows.Err() check
		// (see dek.go) -- no portable way to inject one against SQLite.
		return rows.Err()
	}(); err != nil {
		return err
	}

	if matchID < 0 {
		spendRecoveryChecks(canon, checked)
		return ErrInvalidRecoveryCode
	}

	// ADR-001: keep the DEK so encrypted projects survive the reset. A
	// code issued with a DEK wrap re-wraps the SAME DEK under the new
	// password. A legacy code (no wrap) cannot unlock the DEK; minting a
	// fresh one would make every encrypted project unreadable, so it is
	// refused before any write unless the account has no DEK yet.
	var newWrapPW string
	if matchWrap != "" {
		dek, err := crypto.UnwrapKey(matchWrap, canon)
		if err != nil {
			// The hash matched but the wrap did not — corrupt row.
			return fmt.Errorf("users: recovery wrap corrupt: %w", err)
		}
		newWrapPW, err = crypto.WrapKey(dek, newPassword)
		if err != nil {
			return err
		}
	} else {
		var currentWrap string
		if err := tx.QueryRow(
			`SELECT wrapped_dek_pw FROM users WHERE username = ?`, username,
		).Scan(&currentWrap); err != nil {
			// Not tested: the matched code's row cascades with its user
			// row, so the user exists inside this transaction; this fires
			// only on an I/O error, with no portable injection point.
			return fmt.Errorf("users: read key wrap for recovery reset: %w", err)
		}
		if currentWrap != "" {
			return ErrLegacyRecoveryCode
		}
		// No DEK yet: newWrapPW stays empty and SignIn creates the
		// DEK, wrapped by the new password, at the next sign-in.
	}

	// Atomically: mark code used + rotate password hash + re-wrap DEK.
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.Exec(
		`UPDATE recovery_codes SET used = 1, used_at = ? WHERE id = ?`,
		now, matchID,
	); err != nil {
		return err
	}
	newHash, err := auth.HashPassword(newPassword)
	if err != nil {
		return err
	}
	if matchWrap != "" {
		if _, err := tx.Exec(
			`UPDATE users SET password_hash = ?, wrapped_dek_pw = ? WHERE username = ?`,
			newHash, newWrapPW, username,
		); err != nil {
			return err
		}
	} else {
		// No DEK yet: set only the password, and only while there is
		// still no DEK, so this branch can never erase a key wrap.
		res, err := tx.Exec(
			`UPDATE users SET password_hash = ? WHERE username = ? AND wrapped_dek_pw = ''`,
			newHash, username,
		)
		if err != nil {
			return err
		}
		// Not tested: RowsAffected cannot fail on the SQLite driver.
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrLegacyRecoveryCode
		}
	}
	// Not tested: same class as IssueRecoveryCodes' tx.Commit() check
	// above -- no portable way to force a COMMIT failure against
	// SQLite short of a deferred-constraint or disk-level fault this
	// package has no injection point for.
	return tx.Commit()
}

// RemainingRecoveryCodes returns how many unused codes the user has.
// Used by the Settings GUI to nag at 0 or 1.
func (s *Store) RemainingRecoveryCodes(username string) (int, error) {
	if err := ValidateUsername(username); err != nil {
		return 0, err
	}
	var n int
	err := s.conn.QueryRow(
		`SELECT COUNT(*) FROM recovery_codes WHERE username = ? AND used = 0`,
		username,
	).Scan(&n)
	// Not tested: a bare COUNT(*) with no GROUP BY always returns
	// exactly one row, even when zero rows match, so err == sql.ErrNoRows
	// can never happen for this specific query -- unreachable given this
	// query shape, not given the int return type (contrast the
	// internal/templates/jdm.go deletions, which are dead by type).
	// Changing the query to select a specific row instead of an
	// aggregate would make this branch live again, so it stays,
	// documented, rather than deleted.
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return n, err
}

// generateCode returns a 16-char base32 token, dashed in the middle
// for legibility. Example: "JBSWY3DP-EHPK3PXP".
func generateCode() (string, error) {
	var buf [rawCodeBytes]byte
	if _, err := io.ReadFull(rand.Reader, buf[:]); err != nil {
		return "", fmt.Errorf("recovery: read entropy: %w", err)
	}
	enc := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf[:])
	// Not tested: rawCodeBytes (10) is currently a multiple of 5, so
	// base32-encoding it always yields exactly 16 chars with no padding
	// (10 bytes = 80 bits = 80/5 base32 chars) -- unreachable given
	// rawCodeBytes's current value, not given any type-level guarantee.
	// Editing rawCodeBytes to a non-multiple-of-5 value would make this
	// branch live again, so it stays, documented, rather than deleted
	// (same category as internal/crypto/encrypt.go's argonKeyLen-
	// dependent aes.NewCipher check).
	if len(enc) < 16 {
		return enc, nil
	}
	return enc[:8] + "-" + enc[8:16], nil
}

// canonicalise strips whitespace and dashes from a user-typed code
// and uppercases it. The user might paste "abcd-1234" or "ABCD 1234"
// or "abcd1234" — all three should match the same stored hash.
func canonicalise(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToUpper(s) {
		if r == '-' || unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// spendRecoveryChecks brings a failed recovery-code reset that has made
// done checks up to RecoveryCodeCount, so its time does not tell an
// unknown name, or an account with few unused codes, from one with a full
// set.
func spendRecoveryChecks(code string, done int) {
	for i := done; i < RecoveryCodeCount; i++ {
		verifyUnknownAccount(code)
	}
}
