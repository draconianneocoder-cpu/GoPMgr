// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package users

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"gopmgr/internal/auth"
	"gopmgr/internal/crypto"
)

// First sign-in of an account someone else created. Such an account is
// marked must_set_password and cannot open a session until its user
// chooses their own password. That step replaces the data encryption key
// (DEK), the personal escrow key pair, and the pin of the escrow key, and
// removes recovery codes and the sealed copy of the first key, so the keys
// the account keeps have only ever been held by its user. The account has
// no encrypted data yet: no session ever held its first DEK.

// ErrMustSetPassword is returned by SignIn, after the password matched, for
// an account whose user has not yet chosen their own password. The text
// reaches the sign-in screen, which matches "set your own password"
// (docs/ERROR_HANDLING.md).
var ErrMustSetPassword = errors.New("Set your own password to finish signing in for the first time.")

// ErrFirstSignInNotPending is returned by CompleteFirstSignIn, after the
// password matched, for an account that already has its own password.
var ErrFirstSignInNotPending = errors.New("users: this account already has its own password")

// ErrFirstPasswordSetSignInFailed wraps the error of the sign-in that
// follows a successful CompleteFirstSignIn: the new password is set, so the
// user signs in with it, not the temporary one.
var ErrFirstPasswordSetSignInFailed = errors.New("users: the new password is set, but signing in with it failed")

// ErrTargetMustSetPassword is returned when the super administrator role
// or the standby is given to an administrator who has not yet chosen their
// own password. Their first sign-in replaces their personal key, which
// would leave a grant sealed to the old one unopenable.
var ErrTargetMustSetPassword = errors.New("users: the account has not yet chosen its own password")

// ErrPasswordUnchanged is returned when a new password equals the one it
// replaces.
var ErrPasswordUnchanged = errors.New("users: the new password is the same as the current one")

// ErrAccountFolderNotEmpty is returned by CompleteFirstSignIn when the
// account's projects or certs folder holds a file, the folders whose files
// the account's key can protect. Account creation makes them empty and no
// session has held the first key, so such a file was put there by someone
// else, and replacing the key could make it unreadable. Nothing is
// changed; an administrator moves the file and the user tries again.
// Hidden files (a name starting with "."), such as the .DS_Store a file
// browser leaves, are not counted.
var ErrAccountFolderNotEmpty = errors.New("users: the account's folder already holds files")

// migrateFirstSignIn adds must_set_password. Existing accounts are not
// marked: they may already hold data encrypted with their key. Accounts an
// administrator created that hold recovery codes are told once to make new
// ones (AccountAdminCodesNotice), since their administrator may have made
// those codes; an account that has been through first sign-in made its own
// and is not told.
func (s *Store) migrateFirstSignIn() error {
	var n int
	if err := s.conn.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('users') WHERE name = 'must_set_password'`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		if _, err := s.conn.Exec(`ALTER TABLE users ADD COLUMN must_set_password INTEGER NOT NULL DEFAULT 0`); err != nil {
			return err
		}
	}
	return s.inWriteTx("recovery code notice", func(ctx context.Context, q accountWriter) error {
		type pending struct{ username, actor string }
		// Earlier events belong to a deleted account that had the name.
		const lastPurge = `COALESCE((SELECT MAX(p.id) FROM account_events p WHERE p.username = u.username AND p.action = ?), 0)`
		var todo []pending
		if err := func() (err error) {
			rows, err := q.QueryContext(ctx,
				`SELECT u.username, e.actor FROM users u
				 JOIN account_events e ON e.username = u.username AND e.action = ? AND e.actor <> u.username AND e.id > `+lastPurge+`
				 WHERE u.must_set_password = 0
				   AND EXISTS (SELECT 1 FROM recovery_codes c WHERE c.username = u.username)
				   AND NOT EXISTS (SELECT 1 FROM account_events n WHERE n.username = u.username AND n.action IN (?, ?) AND n.id > `+lastPurge+`)
				 GROUP BY u.username`,
				AccountCreated, AccountPurged, AccountAdminCodesNotice, AccountFirstPasswordSet, AccountPurged)
			if err != nil {
				return fmt.Errorf("users: find accounts made by an administrator: %w", err)
			}
			defer func() {
				if closeErr := rows.Close(); closeErr != nil {
					err = errors.Join(err, closeErr)
				}
			}()
			for rows.Next() {
				var p pending
				if err := rows.Scan(&p.username, &p.actor); err != nil {
					return err
				}
				todo = append(todo, p)
			}
			return rows.Err()
		}(); err != nil {
			return err
		}
		for _, p := range todo {
			if err := recordAccountEvent(ctx, q, p.actor, p.username, AccountAdminCodesNotice,
				"an administrator created this account and could have made its recovery codes"); err != nil {
				return err
			}
		}
		return nil
	})
}

// CompleteFirstSignIn sets the password of an account that must set its
// own (ErrMustSetPassword), replacing its key as described above, and
// signs it in with the new password. initialPassword is the one the
// administrator gave; newPassword must differ from it and meet
// ValidatePassword.
//
// Refusals come in SignIn's order: an unknown name or wrong password
// (ErrNoSuchUser, auth.ErrMismatch) after the same password work, and
// only then ErrAccountDisabled, ErrFirstSignInNotPending, or
// ErrAccountFolderNotEmpty. A refusal changes nothing. If the password is
// set but the sign-in that follows fails, the error says so; the user then
// signs in with the new password.
func (s *Store) CompleteFirstSignIn(username, initialPassword, newPassword string) (Account, Principal, []byte, error) {
	if err := ValidatePassword(newPassword); err != nil {
		return Account{}, Principal{}, nil, err
	}
	if newPassword == initialPassword {
		return Account{}, Principal{}, nil, ErrPasswordUnchanged
	}
	if err := ValidateUsername(username); err != nil {
		verifyUnknownAccount(initialPassword)
		return Account{}, Principal{}, nil, ErrNoSuchUser
	}
	if err := s.replaceFirstKey(username, initialPassword, newPassword); err != nil {
		return Account{}, Principal{}, nil, err
	}
	acc, principal, dek, err := s.SignIn(username, newPassword)
	if err != nil {
		return Account{}, Principal{}, nil, fmt.Errorf("%w: %w", ErrFirstPasswordSetSignInFailed, err)
	}
	return acc, principal, dek, nil
}

// firstKeyWork is the slow part of a first sign-in, done before its
// transaction.
type firstKeyWork struct {
	oldDEK, newDEK []byte
	hash, wrap     string
}

func (w firstKeyWork) clear() {
	clear(w.oldDEK)
	clear(w.newDEK)
}

func prepareFirstKey(snapshot credentialRow, initialPassword, newPassword string) (firstKeyWork, error) {
	if err := checkPassword(snapshot, initialPassword); err != nil {
		return firstKeyWork{}, err
	}
	if snapshot.account.Disabled {
		return firstKeyWork{}, ErrAccountDisabled
	}
	if !snapshot.mustSetPassword {
		return firstKeyWork{}, ErrFirstSignInNotPending
	}
	if snapshot.wrapped == "" {
		// Accounts are marked only at creation, which stores a key.
		return firstKeyWork{}, fmt.Errorf("%w: account has no key", ErrPasswordWrapCorrupt)
	}
	oldDEK, err := crypto.UnwrapKey(snapshot.wrapped, initialPassword)
	if err != nil {
		return firstKeyWork{}, fmt.Errorf("%w: %w", ErrPasswordWrapCorrupt, err)
	}
	w := firstKeyWork{oldDEK: oldDEK}
	if w.newDEK, err = crypto.GenerateDEK(); err != nil {
		w.clear()
		return firstKeyWork{}, err
	}
	if w.wrap, err = crypto.WrapKey(w.newDEK, newPassword); err != nil {
		w.clear()
		return firstKeyWork{}, err
	}
	if w.hash, err = auth.HashPassword(newPassword); err != nil {
		w.clear()
		return firstKeyWork{}, err
	}
	return w, nil
}

// replaceFirstKey is CompleteFirstSignIn's change, in one transaction that
// re-checks everything its password work read.
func (s *Store) replaceFirstKey(username, initialPassword, newPassword string) error {
	ctx := context.Background()
	for attempt := 0; attempt < signInAttempts; attempt++ {
		snapshot, err := s.readCredentialRow(ctx, s.conn, username)
		if errors.Is(err, ErrNoSuchUser) {
			verifyUnknownAccount(initialPassword)
		}
		if err != nil {
			return err
		}
		work, err := prepareFirstKey(snapshot, initialPassword, newPassword)
		if err != nil {
			return err
		}
		beforeCredentialCommit()
		err = s.inWriteTx("first sign-in", func(ctx context.Context, q accountWriter) error {
			now, err := s.requireSameCredentialsTx(ctx, q, snapshot)
			if err != nil {
				return err
			}
			if !now.mustSetPassword {
				return ErrFirstSignInNotPending
			}
			if err := requireNoKeyedFiles(now.account.DataDir); err != nil {
				return err
			}
			return replaceFirstKeyTx(ctx, q, username, snapshot, work)
		})
		work.clear()
		if errors.Is(err, errStaleCredentials) {
			continue
		}
		return err
	}
	return ErrSignInContended
}

// keyedFolders are the account subfolders whose files the account's key
// can protect: project databases and signing material.
var keyedFolders = []string{"projects", "certs"}

// requireNoKeyedFiles returns ErrAccountFolderNotEmpty if any of dataDir's
// keyedFolders holds anything but folders and hidden files. A missing
// folder holds nothing.
func requireNoKeyedFiles(dataDir string) error {
	for _, sub := range keyedFolders {
		err := filepath.WalkDir(filepath.Join(dataDir, sub), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && !strings.HasPrefix(d.Name(), ".") {
				return ErrAccountFolderNotEmpty
			}
			return nil
		})
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if errors.Is(err, ErrAccountFolderNotEmpty) {
			return err
		}
		if err != nil {
			return fmt.Errorf("users: check account folder: %w", err)
		}
	}
	return nil
}

// requireOwnPasswordTx returns ErrTargetMustSetPassword if username has
// not yet chosen their own password.
func requireOwnPasswordTx(ctx context.Context, q accountWriter, username string) error {
	var flag int
	if err := q.QueryRowContext(ctx, `SELECT must_set_password FROM users WHERE username = ?`, username).Scan(&flag); err != nil {
		return fmt.Errorf("users: read must_set_password: %w", err)
	}
	if flag == 1 {
		return ErrTargetMustSetPassword
	}
	return nil
}

func replaceFirstKeyTx(ctx context.Context, q accountWriter, username string, snapshot credentialRow, w firstKeyWork) error {
	res, err := q.ExecContext(ctx,
		`UPDATE users SET password_hash = ?, wrapped_dek_pw = ?, must_set_password = 0
		 WHERE username = ? AND password_hash = ? AND wrapped_dek_pw = ? AND must_set_password = 1`,
		w.hash, w.wrap, username, snapshot.hash, snapshot.wrapped)
	if err := oneRowChanged(res, err, "set first password"); err != nil {
		return err
	}
	for _, stmt := range []string{
		`DELETE FROM recovery_codes WHERE username = ?`,
		`DELETE FROM sealed_deks WHERE username = ?`,
	} {
		if _, err := q.ExecContext(ctx, stmt, username); err != nil {
			return fmt.Errorf("users: first sign-in: %w", err)
		}
	}
	if err := repinFirstKeyTx(ctx, q, username, w.oldDEK, w.newDEK); err != nil {
		return err
	}
	if err := replacePersonalKeyTx(ctx, q, username, w.newDEK); err != nil {
		return err
	}
	// The sign-in that follows seals the new key (enrollment, as at every
	// sign-in).
	return recordAccountEvent(ctx, q, username, username, AccountFirstPasswordSet, "")
}

// repinFirstKeyTx moves username's pin of an escrow key from the old DEK to
// the new one, for the same escrow key. A pin the old DEK does not verify
// was not the account's own and is left, so enrollment keeps refusing to
// seal to that key, as it would have.
func repinFirstKeyTx(ctx context.Context, q accountWriter, username string, oldDEK, newDEK []byte) error {
	var keyID string
	var pin, public []byte
	err := q.QueryRowContext(ctx,
		`SELECT p.escrow_key_id, p.pin, k.public_key FROM escrow_pins p JOIN escrow_keys k ON k.id = p.escrow_key_id
		 WHERE p.username = ?`, username).Scan(&keyID, &pin, &public)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("users: read escrow pin: %w", err)
	}
	ok, err := crypto.VerifyEscrowPin(oldDEK, username, keyID, public, pin)
	if err != nil || !ok {
		return err
	}
	newPin, err := crypto.EscrowPin(newDEK, username, keyID, public)
	if err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx, `UPDATE escrow_pins SET pin = ? WHERE username = ?`, newPin, username); err != nil {
		return fmt.Errorf("users: store escrow pin: %w", err)
	}
	return nil
}

// replacePersonalKeyTx gives username a new personal key pair wrapped
// under the new DEK, so the account keeps none of its first key material.
// The row is updated, not deleted, so the pin and
// the key still go together and no re-enrollment is recorded; the old
// key's attestation goes with it. A grant sealed to the old public key is
// removed and the administrator key marked for replacement.
func replacePersonalKeyTx(ctx context.Context, q accountWriter, username string, newDEK []byte) error {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM personal_keys WHERE username = ?`, username).Scan(&n); err != nil {
		return fmt.Errorf("users: read personal key: %w", err)
	}
	if n == 0 {
		return nil
	}
	private, public, err := crypto.GenerateEscrowKeyPair()
	if err != nil {
		return err
	}
	defer clear(private)
	wrapped, err := crypto.WrapPersonalKey(newDEK, username, private)
	if err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx,
		`UPDATE personal_keys SET public_key = ?, wrapped_private_key = ?, attestation = x'', attested_escrow_key_id = '' WHERE username = ?`,
		public, wrapped, username); err != nil {
		return fmt.Errorf("users: replace personal key: %w", err)
	}
	res, err := q.ExecContext(ctx, `DELETE FROM escrow_grants WHERE admin_username = ?`, username)
	if err != nil {
		return fmt.Errorf("users: remove grant: %w", err)
	}
	removed, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("users: remove grant: %w", err)
	}
	if removed == 0 {
		return nil
	}
	return markRotationPendingTx(ctx, q, username+"'s personal key was replaced at their first sign-in")
}
