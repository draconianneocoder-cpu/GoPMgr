// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"gopmgr/internal/export"
)

// importLimitsFile holds the signed-in user's MSPDI import task limit
// (owner decision 2026-12-01: 100,000 by default, raised at the user's
// discretion). It is read and checked here, in Go; the import never takes a
// limit from the frontend.
const importLimitsFile = "import-limits.json"

// maxImportLimitsFileSize bounds the read of that file, which holds three
// short fields.
const maxImportLimitsFileSize = 4 << 10

// Import limit sources.
const (
	importLimitDefault = "default"
	importLimitManual  = "manual"
)

// ImportLimitsWire is the import-limit setting as the settings screen shows it.
type ImportLimitsWire struct {
	TaskLimit       int `json:"task_limit"`
	AssignmentLimit int `json:"assignment_limit"`
	ResourceLimit   int `json:"resource_limit"`
	LinkLimit       int `json:"link_limit"`
	// Source is "default", or "manual" when the user set the limit.
	Source string `json:"source"`
	// SetAt is when the user set it (RFC 3339), empty for the default.
	SetAt            string `json:"set_at"`
	DefaultTaskLimit int    `json:"default_task_limit"`
	MinTaskLimit     int    `json:"min_task_limit"`
	MaxTaskLimit     int    `json:"max_task_limit"`
	Step             int    `json:"step"`
}

type storedImportLimits struct {
	TaskLimit int    `json:"task_limit"`
	Source    string `json:"source"`
	SetAt     string `json:"set_at"`
}

func defaultImportLimits() storedImportLimits {
	return storedImportLimits{TaskLimit: export.DefaultMSPDITaskLimit, Source: importLimitDefault}
}

// validImportTaskLimit reports whether n is a limit a user may set: a
// multiple of the step, from one step up to the ceiling.
func validImportTaskLimit(n int) bool {
	return n >= export.MSPDITaskLimitStep && n <= export.MaxMSPDITaskLimit && n%export.MSPDITaskLimitStep == 0
}

func (a *App) importLimitsPath() (string, error) {
	user := a.requireUser()
	if user == nil {
		return "", errors.New("not signed in")
	}
	return filepath.Join(user.DataDir, importLimitsFile), nil
}

// loadImportLimits reads the signed-in user's limit. A missing, oversized,
// unreadable or invalid file, or nobody signed in, gives the default.
func (a *App) loadImportLimits() storedImportLimits {
	path, err := a.importLimitsPath()
	if err != nil {
		return defaultImportLimits()
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxImportLimitsFileSize {
		return defaultImportLimits()
	}
	f, err := os.Open(path) // #nosec G304 -- path is under the user's own data folder.
	if err != nil {
		return defaultImportLimits()
	}
	defer func() { _ = f.Close() }() // read-only; a close error cannot lose data
	data, err := io.ReadAll(io.LimitReader(f, maxImportLimitsFileSize+1))
	if err != nil || len(data) > maxImportLimitsFileSize {
		return defaultImportLimits()
	}
	var s storedImportLimits
	if json.Unmarshal(data, &s) != nil || !validImportTaskLimit(s.TaskLimit) {
		return defaultImportLimits()
	}
	// Only the user's own manual setting changes the limit; any other
	// source is not one this version writes, so it reads as the default.
	if s.Source != importLimitManual {
		return defaultImportLimits()
	}
	return s
}

// mspdiLimits is the limit an import by the signed-in user applies.
func (a *App) mspdiLimits() export.MSPDILimits {
	return export.MSPDILimits{Tasks: a.loadImportLimits().TaskLimit}
}

func importLimitsWire(s storedImportLimits) ImportLimitsWire {
	n := s.TaskLimit
	return ImportLimitsWire{
		TaskLimit:        n,
		AssignmentLimit:  n * export.MSPDIAssignmentsPerTask,
		ResourceLimit:    n,
		LinkLimit:        n * export.MSPDILinksPerTask,
		Source:           s.Source,
		SetAt:            s.SetAt,
		DefaultTaskLimit: export.DefaultMSPDITaskLimit,
		MinTaskLimit:     export.MSPDITaskLimitStep,
		MaxTaskLimit:     export.MaxMSPDITaskLimit,
		Step:             export.MSPDITaskLimitStep,
	}
}

// GetImportLimits returns the signed-in user's MSPDI import limits.
func (a *App) GetImportLimits() (ImportLimitsWire, error) {
	if a.requireUser() == nil {
		return ImportLimitsWire{}, errors.New("not signed in")
	}
	return importLimitsWire(a.loadImportLimits()), nil
}

// SetImportTaskLimit sets the signed-in user's MSPDI import task limit.
// source names how the user chose it; "manual" is the only source for now.
// A limit above the default needs acknowledged, the user's confirmation of
// the safety warning shown with the manual setting.
func (a *App) SetImportTaskLimit(taskLimit int, source string, acknowledged bool) (ImportLimitsWire, error) {
	path, err := a.importLimitsPath()
	if err != nil {
		return ImportLimitsWire{}, err
	}
	if source != importLimitManual {
		return ImportLimitsWire{}, errors.New("the import limit can only be set manually")
	}
	if !validImportTaskLimit(taskLimit) {
		return ImportLimitsWire{}, errors.New("the import limit must be a multiple of 50,000 from 50,000 to 2,500,000 tasks")
	}
	if taskLimit > export.DefaultMSPDITaskLimit && !acknowledged {
		return ImportLimitsWire{}, errors.New("raising the import limit above 100,000 tasks needs the safety warning confirmed")
	}
	s := storedImportLimits{TaskLimit: taskLimit, Source: importLimitManual, SetAt: time.Now().UTC().Format(time.RFC3339)}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return ImportLimitsWire{}, err
	}
	if err := writeFileAtomic(path, data, 0o600); err != nil {
		return ImportLimitsWire{}, err
	}
	log.Printf("MSPDI import task limit set to %d (manual, warning confirmed: %v)", taskLimit, acknowledged)
	return importLimitsWire(s), nil
}

// ResetImportLimits returns the signed-in user's MSPDI import limit to the
// default.
func (a *App) ResetImportLimits() (ImportLimitsWire, error) {
	path, err := a.importLimitsPath()
	if err != nil {
		return ImportLimitsWire{}, err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return ImportLimitsWire{}, err
	}
	log.Printf("MSPDI import task limit reset to the default %d", export.DefaultMSPDITaskLimit)
	return importLimitsWire(defaultImportLimits()), nil
}

// writeFileAtomic writes data to a temporary file beside path and renames it
// over path, so a crash leaves the old file or the new one, not a part.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
