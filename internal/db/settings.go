// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"database/sql"
	"strings"
)

const (
	SignatureMethodNone  = "none"
	SignatureMethodPAdES = "pades"
	SignatureMethodGnuPG = "gpg"
)

// UserSettings is the persisted state of GoPMgr's global preferences.
// It is keyed at id=1 (singleton row) so SaveSettings can use UPSERT.
//
// CertPath and SignatureEnabled were added when the Digital Signatures
// feature landed. SignatureMethod/GPGKeyID extend that boolean into an
// explicit signing-policy choice while preserving older databases.
type UserSettings struct {
	DefaultPassword  string `json:"default_password"`
	ExportTheme      string `json:"export_theme"` // "modern" | "classic" | "archival"
	AutoRepair       bool   `json:"auto_repair"`
	CertPath         string `json:"cert_path"`
	SignatureEnabled bool   `json:"signature_enabled"`
	SignatureMethod  string `json:"signature_method"`
	GPGKeyID         string `json:"gpg_key_id"`
	// TimestampEnabled opts PAdES exports into fail-closed RFC 3161
	// timestamping. The remaining fields are deliberately non-secret; TSA
	// credentials are never persisted in a project database.
	TimestampEnabled bool   `json:"timestamp_enabled"`
	TSAEndpoint      string `json:"tsa_endpoint"`
	TSAPolicyOID     string `json:"tsa_policy_oid"`
	TSARootCertPath  string `json:"tsa_root_cert_path"`
	// DefaultFont is the document-export font family (a name from the
	// fonts catalog or a user-imported family). Empty means "use the
	// catalog default".
	DefaultFont string `json:"default_font"`
	// AgileEnabled persists the Software-Dev Pack toggle so the pack
	// state survives project close/reopen without a CLI flag.
	AgileEnabled bool `json:"agile_enabled"`
	// ComplianceMode enables fail-closed checks such as audit hash-chain
	// verification when the project file is opened.
	ComplianceMode bool `json:"compliance_mode"`
}

// ClearSigningSetup switches signing and timestamping off and forgets the
// certificate paths, GnuPG key and timestamp authority a project names. It
// reports whether anything was set. Restore calls it: those settings point
// at files, keys and a server on the machine that made the backup, and the
// backup's author chose them.
func (db *Database) ClearSigningSetup() (cleared bool, err error) {
	before, err := db.GetSettings()
	if err != nil {
		return false, err
	}
	after := before
	after.CertPath = ""
	after.SignatureEnabled = false
	after.SignatureMethod = SignatureMethodNone
	after.GPGKeyID = ""
	after.TimestampEnabled = false
	after.TSAEndpoint = ""
	after.TSAPolicyOID = ""
	after.TSARootCertPath = ""
	if after == before {
		return false, nil
	}
	return true, db.SaveSettings(after)
}

// DefaultUserSettings is the canonical project-settings reset target.
func DefaultUserSettings() UserSettings {
	return UserSettings{ExportTheme: "modern", AutoRepair: true, SignatureMethod: SignatureMethodNone}
}

// SaveSettings upserts the singleton settings row. The id is hard-coded
// to 1 (the CHECK constraint on the settings table enforces this).
func (db *Database) SaveSettings(s UserSettings) error {
	return writeSettings(db.Conn, s)
}

// UpdateSettings stores the export and signing settings of a form opened with
// base, and returns the settings as stored. ErrRecordChanged means that they
// were saved since. The document font and the Software-Dev Pack switch have
// their own controls, so they are neither compared nor changed.
func (db *Database) UpdateSettings(next, base UserSettings) (UserSettings, error) {
	tx, err := db.Conn.Begin()
	if err != nil {
		return UserSettings{}, err
	}
	defer func() { _ = tx.Rollback() }()
	stored, err := readSettings(tx)
	if err != nil {
		return UserSettings{}, err
	}
	ownForm := func(s UserSettings) UserSettings {
		s.DefaultFont, s.AgileEnabled = stored.DefaultFont, stored.AgileEnabled
		return normalizeUserSettings(s)
	}
	next = ownForm(next)
	if next == stored {
		return stored, nil
	}
	if ownForm(base) != stored {
		return UserSettings{}, RecordChanged("project's export and signing settings")
	}
	if err := writeSettings(tx, next); err != nil {
		return UserSettings{}, err
	}
	if err := tx.Commit(); err != nil {
		return UserSettings{}, err
	}
	return next, nil
}

// ChangeSettings applies change to the stored settings in one transaction, so
// that a control for one setting leaves the others as they are stored.
func (db *Database) ChangeSettings(change func(*UserSettings)) error {
	tx, err := db.Conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	s, err := readSettings(tx)
	if err != nil {
		return err
	}
	change(&s)
	if err := writeSettings(tx, s); err != nil {
		return err
	}
	return tx.Commit()
}

func writeSettings(conn rowStore, s UserSettings) error {
	s = normalizeUserSettings(s)
	const q = `
		INSERT INTO settings
			(id, default_password, export_theme, auto_repair, cert_path, signature_enabled, signature_method, gpg_key_id,
			 timestamp_enabled, tsa_endpoint, tsa_policy_oid, tsa_root_cert_path,
			 default_font, agile_enabled, compliance_mode)
		VALUES
			(1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			default_password  = excluded.default_password,
			export_theme      = excluded.export_theme,
			auto_repair       = excluded.auto_repair,
			cert_path         = excluded.cert_path,
			signature_enabled = excluded.signature_enabled,
			signature_method  = excluded.signature_method,
			gpg_key_id        = excluded.gpg_key_id,
			timestamp_enabled = excluded.timestamp_enabled,
			tsa_endpoint      = excluded.tsa_endpoint,
			tsa_policy_oid    = excluded.tsa_policy_oid,
			tsa_root_cert_path = excluded.tsa_root_cert_path,
			default_font      = excluded.default_font,
			agile_enabled     = excluded.agile_enabled,
			compliance_mode   = excluded.compliance_mode
	`
	_, err := conn.Exec(q,
		s.DefaultPassword,
		s.ExportTheme,
		boolToInt(s.AutoRepair),
		s.CertPath,
		boolToInt(s.SignatureEnabled),
		s.SignatureMethod,
		s.GPGKeyID,
		boolToInt(s.TimestampEnabled),
		s.TSAEndpoint,
		s.TSAPolicyOID,
		s.TSARootCertPath,
		s.DefaultFont,
		boolToInt(s.AgileEnabled),
		boolToInt(s.ComplianceMode),
	)
	return err
}

// GetSettings returns the persisted settings, or a sensible default
// (theme=modern, auto-repair=on) when no row has been written yet.
func (db *Database) GetSettings() (UserSettings, error) {
	return readSettings(db.Conn)
}

func readSettings(conn rowStore) (UserSettings, error) {
	var (
		s            UserSettings
		autoRepair   int
		signatureOn  int
		timestampOn  int
		agileEnabled int
		compliance   int
	)
	err := conn.QueryRow(
		`SELECT default_password, export_theme, auto_repair, cert_path, signature_enabled, signature_method, gpg_key_id,
		        timestamp_enabled, tsa_endpoint, tsa_policy_oid, tsa_root_cert_path,
		        default_font, agile_enabled, compliance_mode
		 FROM settings WHERE id = 1`,
	).Scan(
		&s.DefaultPassword,
		&s.ExportTheme,
		&autoRepair,
		&s.CertPath,
		&signatureOn,
		&s.SignatureMethod,
		&s.GPGKeyID,
		&timestampOn,
		&s.TSAEndpoint,
		&s.TSAPolicyOID,
		&s.TSARootCertPath,
		&s.DefaultFont,
		&agileEnabled,
		&compliance,
	)

	if err == sql.ErrNoRows {
		return DefaultUserSettings(), nil
	}
	if err != nil {
		return UserSettings{}, err
	}
	s.AutoRepair = autoRepair != 0
	s.SignatureEnabled = signatureOn != 0
	s.TimestampEnabled = timestampOn != 0
	s.AgileEnabled = agileEnabled != 0
	s.ComplianceMode = compliance != 0
	return normalizeUserSettings(s), nil
}

func normalizeUserSettings(s UserSettings) UserSettings {
	s.TSAEndpoint = strings.TrimSpace(s.TSAEndpoint)
	s.TSAPolicyOID = strings.TrimSpace(s.TSAPolicyOID)
	s.TSARootCertPath = strings.TrimSpace(s.TSARootCertPath)
	switch s.SignatureMethod {
	case SignatureMethodNone, SignatureMethodPAdES, SignatureMethodGnuPG:
	case "":
		if s.SignatureEnabled {
			s.SignatureMethod = SignatureMethodPAdES
		} else {
			s.SignatureMethod = SignatureMethodNone
		}
	default:
		s.SignatureMethod = SignatureMethodNone
	}
	s.SignatureEnabled = s.SignatureMethod != SignatureMethodNone
	if s.SignatureMethod != SignatureMethodPAdES {
		s.TimestampEnabled = false
	}
	return s
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
