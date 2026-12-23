// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopmgr/internal/crypto"
	"gopmgr/internal/sqlitedriver"
)

const sqliteHeader = "SQLite format 3\x00"

// These narrow seams let the database tests exercise failed backup preparation
// and failed publication without weakening the production file-operation
// contract. They are never changed outside package db tests.
var (
	createPlaintextBackupForMigration = createPrivatePlaintextBackup
	replaceCanonicalFileForMigration  = replaceExistingFile
)

// InitEncryptedDB opens (or creates) a SQLCipher-encrypted GoPMgr
// project database with the user's 32-byte DEK as a raw keyspec.
func InitEncryptedDB(path string, dek []byte) (*Database, error) {
	dsn, err := encryptedDSN(path, dek)
	if err != nil {
		return nil, err
	}
	return initDBWithDSN(path, dsn)
}

// ErrCopyDamaged is returned by OpenEncryptedCopyReadOnly when the copy
// fails SQLite's integrity check, for example because it was taken while
// its owner was writing to the original.
var ErrCopyDamaged = errors.New("db: project copy fails its integrity check")

// OpenEncryptedCopyReadOnly opens a copy of an encrypted project for
// reading only (ADR-004 administrator access). path must be the copy, never
// the owner's file. The copy is not migrated; only a partial index in it can
// be rebuilt (EnsureIntegrity). Its integrity is then checked on the same
// read-only pool, which refuses writes on every connection.
func OpenEncryptedCopyReadOnly(path string, dek []byte) (*Database, error) {
	d, err := openCheckedReadOnly(path, dek)
	if !errors.Is(err, ErrCopyDamaged) {
		return d, err
	}
	dsn, dsnErr := encryptedDSN(path, dek)
	if dsnErr != nil {
		return nil, dsnErr
	}
	conn, openErr := sql.Open(sqlitedriver.Name, withConnPragmas(dsn))
	if openErr != nil {
		return nil, openErr
	}
	ok, _, rebuildErr := ensureIntegrity(conn)
	if closeErr := conn.Close(); !ok || rebuildErr != nil || closeErr != nil {
		return nil, errors.Join(err, rebuildErr, closeErr)
	}
	return openCheckedReadOnly(path, dek)
}

func openCheckedReadOnly(path string, dek []byte) (*Database, error) {
	d, err := OpenEncryptedReadOnly(path, dek)
	if err != nil {
		return nil, err
	}
	ok, err := checkIntegrity(d.Conn)
	if err != nil {
		_ = d.Close()
		return nil, fmt.Errorf("db: check project copy: %w", err)
	}
	if !ok {
		_ = d.Close()
		return nil, ErrCopyDamaged
	}
	return d, nil
}

// IsEncryptedFile reports whether path does not expose SQLite's
// plaintext file header. Missing files and stat/read failures are
// returned to the caller.
func IsEncryptedFile(path string) (bool, error) {
	f, err := os.Open(path) // #nosec G304 -- caller supplies a GoPMgr database path.
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()

	header := make([]byte, len(sqliteHeader))
	n, err := io.ReadFull(f, header)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return false, err
	}
	if n < len(sqliteHeader) {
		return false, nil
	}
	return string(header) != sqliteHeader, nil
}

// MigratePlaintextToEncrypted converts a plaintext .pmforge file to
// SQLCipher in place and retains an independent, schema-migrated plaintext
// backup as <path>.pre-encryption.bak. It verifies and prepares both sibling
// files before one replace-existing operation publishes the encrypted file at
// path, so a synchronous preparation or publication failure leaves path as
// the readable plaintext source.
func MigratePlaintextToEncrypted(path string, dek []byte) (string, error) {
	// Validate the DEK length up front (cheap, no key material derived) so a
	// bad DEK is rejected before any filesystem work, matching InitEncryptedDB.
	if len(dek) != crypto.DEKSize {
		return "", crypto.ErrBadDEK
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("db: migration source is not a regular file: %s", path)
	}
	encrypted, err := IsEncryptedFile(path)
	if err != nil {
		return "", err
	}
	if encrypted {
		return "", fmt.Errorf("db: migration source is already encrypted: %s", path)
	}

	backupPath := path + ".pre-encryption.bak"
	if _, err := os.Stat(backupPath); err == nil {
		return "", fmt.Errorf("db: encryption backup already exists: %s", backupPath)
	} else if !os.IsNotExist(err) {
		return "", err
	}

	encryptedPath := path + ".encrypted.tmp"
	backupTempPath := ""
	backupPublished := false
	encryptedPublished := false
	if err := removeSQLiteFileSet(encryptedPath); err != nil {
		return "", fmt.Errorf("db: clear encrypted temp: %w", err)
	}
	defer func() {
		if encryptedPublished {
			return
		}
		_ = removeSQLiteFileSet(encryptedPath)
		if backupTempPath != "" {
			_ = removeIfExists(backupTempPath)
		}
		if backupPublished {
			_ = removeSQLiteFileSet(backupPath)
		}
	}()

	plain, err := InitDB(path)
	if err != nil {
		return "", err
	}
	// Derive the hex keyspec only here, immediately before it is used, so
	// the raw-key string (which a Go string cannot zero) lives for the
	// shortest possible window rather than across the pre-flight checks.
	hexKey, err := crypto.KeyspecHex(dek)
	if err != nil {
		_ = plain.Close()
		return "", err
	}
	if err := exportEncryptedCopy(plain.Conn, encryptedPath, hexKey); err != nil {
		_ = plain.Close()
		return "", err
	}
	if err := plain.Close(); err != nil {
		return "", err
	}

	verified, err := InitEncryptedDB(encryptedPath, dek)
	if err != nil {
		return "", fmt.Errorf("db: verify encrypted migration: %w", err)
	}
	if err := requireEncryptedIntegrity(verified.Conn); err != nil {
		_ = verified.Close()
		return "", err
	}
	if err := prepareForRename(verified.Conn); err != nil {
		_ = verified.Close()
		return "", err
	}
	if err := verified.Close(); err != nil {
		return "", err
	}

	// Every operation below must finish before the one publication operation.
	// In particular, do not move the live path aside to make the backup: a
	// process exit between that move and publication would leave the canonical
	// project path absent. The private copy is published under its own name
	// while the readable source remains at path.
	if err := removeSQLiteSidecars(path); err != nil {
		return "", fmt.Errorf("db: clear source sidecars: %w", err)
	}
	if err := removeSQLiteSidecars(encryptedPath); err != nil {
		return "", fmt.Errorf("db: clear encrypted temp sidecars: %w", err)
	}
	if err := ensurePrivateSQLiteFiles(encryptedPath); err != nil {
		return "", fmt.Errorf("db: private encrypted temp: %w", err)
	}
	backupTempPath, err = createPlaintextBackupForMigration(path, backupPath)
	if err != nil {
		return "", fmt.Errorf("db: create plaintext backup: %w", err)
	}
	if err := os.Rename(backupTempPath, backupPath); err != nil {
		return "", fmt.Errorf("db: publish plaintext backup: %w", err)
	}
	backupTempPath = ""
	backupPublished = true
	// Make the backup's name durable before the database is replaced, so a
	// power loss can never keep the encrypted database without its backup.
	if err := SyncDirectory(filepath.Dir(path)); err != nil {
		return "", fmt.Errorf("db: make plaintext backup durable: %w", err)
	}

	if err := replaceCanonicalFileForMigration(encryptedPath, path); err != nil {
		return "", fmt.Errorf("db: publish encrypted database: %w", err)
	}
	encryptedPublished = true
	// Publication is complete and cannot be undone, so nothing after it may
	// fail the migration. Syncing the directory makes the replacement
	// survive power loss; Windows' MoveFileEx already wrote it through. A
	// failed sync is not reported, as the database at path is the encrypted
	// one either way. Should a power loss then bring back the old directory
	// entry, the plaintext project it names is intact, but migrating it
	// again is refused until its durable backup is moved away.
	_ = SyncDirectory(filepath.Dir(path))
	return backupPath, nil
}

func createPrivatePlaintextBackup(sourcePath, backupPath string) (string, error) {
	source, err := os.Open(sourcePath) // #nosec G304 -- source was validated by the migration boundary.
	if err != nil {
		return "", err
	}
	defer func() { _ = source.Close() }()

	temp, err := os.CreateTemp(filepath.Dir(backupPath), "."+filepath.Base(backupPath)+".tmp-*")
	if err != nil {
		return "", err
	}
	tempPath := temp.Name()
	defer func() { _ = temp.Close() }()
	if err := temp.Chmod(0o600); err != nil {
		return tempPath, err
	}
	if _, err := io.Copy(temp, source); err != nil {
		return tempPath, err
	}
	if err := temp.Sync(); err != nil {
		return tempPath, err
	}
	if err := temp.Close(); err != nil {
		return tempPath, err
	}
	return tempPath, nil
}

func encryptedDSN(path string, dek []byte) (string, error) {
	// go-sqlcipher treats everything after the first '?' as DSN query options
	// and does not URL-decode the path, so a '?' (or fragment '#') in the path
	// would let the path inject or override _pragma_* options — including the
	// key. GoPMgr's own project folder names replace both characters
	// (projectFolderSafe in internal/desktop); a path that still has one,
	// for example from the user's data folder, is rejected rather than
	// turned into an ambiguous DSN.
	if strings.ContainsAny(path, "?#") {
		return "", fmt.Errorf("db: project path contains an illegal character: %q", path)
	}
	hexKey, err := crypto.KeyspecHex(dek)
	if err != nil {
		return "", err
	}
	return path + "?_pragma_key=x'" + hexKey + "'", nil
}

func exportEncryptedCopy(conn *sql.DB, encryptedPath, hexKey string) error {
	// A plaintext project does not open, so its owner cannot repair it first.
	ok, _, err := ensureIntegrity(conn)
	if err != nil {
		return fmt.Errorf("db: source integrity: %w", err)
	}
	if !ok {
		return errors.New("db: source integrity_check returned non-ok")
	}
	if _, err := conn.Exec("PRAGMA wal_checkpoint(TRUNCATE);"); err != nil {
		return fmt.Errorf("db: checkpoint source: %w", err)
	}
	attach := fmt.Sprintf(
		"ATTACH DATABASE '%s' AS encrypted KEY \"x'%s'\"",
		sqlQuote(encryptedPath),
		hexKey,
	)
	if _, err := conn.Exec(attach); err != nil {
		return fmt.Errorf("db: attach encrypted target: %w", err)
	}
	attached := true
	defer func() {
		if attached {
			_, _ = conn.Exec("DETACH DATABASE encrypted")
		}
	}()
	var ignored sql.NullString
	if err := conn.QueryRow("SELECT sqlcipher_export('encrypted')").Scan(&ignored); err != nil {
		return fmt.Errorf("db: sqlcipher_export: %w", err)
	}
	var userVersion int
	if err := conn.QueryRow("PRAGMA main.user_version").Scan(&userVersion); err != nil {
		return fmt.Errorf("db: read user_version: %w", err)
	}
	if _, err := conn.Exec(fmt.Sprintf("PRAGMA encrypted.user_version = %d", userVersion)); err != nil {
		return fmt.Errorf("db: copy user_version: %w", err)
	}
	if _, err := conn.Exec("DETACH DATABASE encrypted"); err != nil {
		return fmt.Errorf("db: detach encrypted target: %w", err)
	}
	attached = false
	return nil
}

func requireEncryptedIntegrity(conn *sql.DB) error {
	ok, err := checkIntegrity(conn)
	if err != nil {
		return fmt.Errorf("db: encrypted integrity: %w", err)
	}
	if !ok {
		return errors.New("db: encrypted integrity_check returned non-ok")
	}
	rows, err := conn.Query("PRAGMA cipher_integrity_check")
	if err != nil {
		return fmt.Errorf("db: cipher_integrity_check: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		return errors.New("db: cipher_integrity_check reported failures")
	}
	return rows.Err()
}

func prepareForRename(conn *sql.DB) error {
	if _, err := conn.Exec("PRAGMA wal_checkpoint(TRUNCATE);"); err != nil {
		return err
	}
	if _, err := conn.Exec("PRAGMA journal_mode = DELETE;"); err != nil {
		return err
	}
	return nil
}

func checkIntegrity(conn *sql.DB) (bool, error) {
	var result string
	if err := conn.QueryRow("PRAGMA integrity_check;").Scan(&result); err != nil {
		return false, err
	}
	return result == "ok", nil
}

func removeSQLiteFileSet(path string) error {
	if err := removeIfExists(path); err != nil {
		return err
	}
	return removeSQLiteSidecars(path)
}

func removeSQLiteSidecars(path string) error {
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := removeIfExists(path + suffix); err != nil {
			return err
		}
	}
	return nil
}

func sqlQuote(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}
