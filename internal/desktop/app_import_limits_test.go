// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gopmgr/internal/export"
)

func importLimitsFor(t *testing.T, app *App) string {
	t.Helper()
	return filepath.Join(app.requireUser().DataDir, importLimitsFile)
}

func TestImportLimitsDefault(t *testing.T) {
	t.Parallel()
	app, _ := adminAccessApp(t)
	got, err := app.GetImportLimits()
	if err != nil {
		t.Fatalf("GetImportLimits: %v", err)
	}
	want := ImportLimitsWire{
		TaskLimit: 100_000, AssignmentLimit: 200_000, ResourceLimit: 100_000, LinkLimit: 400_000,
		Source: "default", DefaultTaskLimit: 100_000, MinTaskLimit: 50_000, MaxTaskLimit: 2_500_000, Step: 50_000,
		MeasurementSupported: capacitySupported,
	}
	if got != want {
		t.Errorf("limits = %+v, want %+v", got, want)
	}
}

// A limit above the default is a manual override, which needs the safety
// warning confirmed; lowering it does not.
func TestSetImportTaskLimitNeedsTheWarningConfirmedToRaise(t *testing.T) {
	t.Parallel()
	app, _ := adminAccessApp(t)
	if _, err := app.SetImportTaskLimit(150_000, "manual", false); err == nil || !strings.Contains(err.Error(), "safety warning") {
		t.Fatalf("raise without confirming: err = %v, want a refusal naming the warning", err)
	}
	if _, err := os.Stat(importLimitsFor(t, app)); !os.IsNotExist(err) {
		t.Fatalf("a refused raise wrote the settings file: %v", err)
	}

	got, err := app.SetImportTaskLimit(150_000, "manual", true)
	if err != nil {
		t.Fatalf("raise with the warning confirmed: %v", err)
	}
	if got.TaskLimit != 150_000 || got.AssignmentLimit != 300_000 || got.LinkLimit != 600_000 || got.Source != "manual" || got.SetAt == "" {
		t.Errorf("after raising: %+v", got)
	}
	again, err := app.GetImportLimits()
	if err != nil || again != got {
		t.Errorf("GetImportLimits after raising = %+v, %v; want %+v", again, err, got)
	}
	info, err := os.Stat(importLimitsFor(t, app))
	if err != nil {
		t.Fatalf("stat settings file: %v", err)
	}
	if perm := info.Mode().Perm(); runtime.GOOS != "windows" && perm != 0o600 {
		t.Errorf("settings file mode = %o, want 600", perm)
	}

	if got, err := app.SetImportTaskLimit(50_000, "manual", false); err != nil || got.TaskLimit != 50_000 {
		t.Errorf("lowering without confirming = %+v, %v; want 50,000 accepted", got, err)
	}
}

func TestSetImportTaskLimitRefusesInvalidValues(t *testing.T) {
	t.Parallel()
	app, _ := adminAccessApp(t)
	for _, tc := range []struct {
		limit  int
		source string
	}{
		{0, "manual"}, {-50_000, "manual"}, {49_999, "manual"}, {75_000, "manual"},
		{2_550_000, "manual"}, {150_000, "measured"}, {150_000, ""},
	} {
		if _, err := app.SetImportTaskLimit(tc.limit, tc.source, true); err == nil {
			t.Errorf("SetImportTaskLimit(%d, %q) succeeded, want refused", tc.limit, tc.source)
		}
	}
	if got, _ := app.GetImportLimits(); got.TaskLimit != 100_000 {
		t.Errorf("after refusals the limit is %d, want 100,000", got.TaskLimit)
	}
	if got, err := app.SetImportTaskLimit(2_500_000, "manual", true); err != nil || got.TaskLimit != 2_500_000 {
		t.Errorf("the ceiling = %+v, %v; want accepted", got, err)
	}
}

func TestResetImportLimits(t *testing.T) {
	t.Parallel()
	app, _ := adminAccessApp(t)
	if _, err := app.SetImportTaskLimit(200_000, "manual", true); err != nil {
		t.Fatal(err)
	}
	got, err := app.ResetImportLimits()
	if err != nil || got.TaskLimit != 100_000 || got.Source != "default" {
		t.Fatalf("reset = %+v, %v", got, err)
	}
	if _, err := os.Stat(importLimitsFor(t, app)); !os.IsNotExist(err) {
		t.Errorf("reset left the settings file: %v", err)
	}
	if _, err := app.ResetImportLimits(); err != nil {
		t.Errorf("reset with no file: %v", err)
	}
}

// A file that is not a valid setting gives the default, never a limit
// above it.
func TestImportLimitsFileThatIsNotValidGivesTheDefault(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"not JSON":       "{",
		"off the step":   `{"task_limit": 175000, "source": "manual"}`,
		"over the cap":   `{"task_limit": 5000000, "source": "manual"}`,
		"negative":       `{"task_limit": -1, "source": "manual"}`,
		"oversized":      `{"task_limit": 200000, "source": "manual", "pad": "` + strings.Repeat("x", maxImportLimitsFileSize) + `"}`,
		"unknown source": `{"task_limit": 200000, "source": "imported"}`,
		"no source":      `{"task_limit": 200000}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			app, _ := adminAccessApp(t)
			if err := os.WriteFile(importLimitsFor(t, app), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := app.GetImportLimits()
			if err != nil {
				t.Fatal(err)
			}
			if got.TaskLimit != 100_000 || got.Source != "default" {
				t.Errorf("limits = %+v, want the default", got)
			}
		})
	}
}

// Each account keeps its own limit.
func TestImportLimitsArePerUser(t *testing.T) {
	t.Parallel()
	app, _ := adminAccessApp(t)
	if _, err := app.SetImportTaskLimit(300_000, "manual", true); err != nil {
		t.Fatal(err)
	}
	switchUser(t, app, "bob")
	if got, _ := app.GetImportLimits(); got.TaskLimit != 100_000 {
		t.Errorf("bob's limit = %d, want the default; alice's setting leaked", got.TaskLimit)
	}
}

// An import applies the signed-in user's limit.
func TestImportMSPDIAppliesTheUsersLimit(t *testing.T) {
	t.Parallel()
	app, path := adminAccessApp(t)
	switchUser(t, app, "bob")
	if _, err := app.OpenProject(path); err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	if _, err := app.SetImportTaskLimit(50_000, "manual", false); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString(`<Project><Tasks>`)
	for i := 1; i <= 50_001; i++ {
		fmt.Fprintf(&b, "<Task><UID>%d</UID></Task>", i)
	}
	b.WriteString(`</Tasks></Project>`)
	_, err := app.importMSPDIFromBytesWithOptions([]byte(b.String()), allMSPDIFields, app.captureMSPDIImportTarget())
	var tooLarge *export.ImportTooLargeError
	if !errors.As(err, &tooLarge) || tooLarge.Limit != 50_000 {
		t.Fatalf("err = %v, want a refusal at bob's limit of 50,000", err)
	}
}

// Raising the limit lets a file over the default through the count check.
func TestRaisedImportLimitLetsALargerFileThrough(t *testing.T) {
	t.Parallel()
	app, _ := adminAccessApp(t)
	var b strings.Builder
	b.WriteString(`<Project><Tasks>`)
	for i := 1; i <= export.DefaultMSPDITaskLimit+1; i++ {
		fmt.Fprintf(&b, "<Task><UID>%d</UID></Task>", i)
	}
	b.WriteString(`</Tasks></Project>`)
	file := []byte(b.String())

	var tooLarge *export.ImportTooLargeError
	if _, err := export.FromMSPDIWithOptions(file, allMSPDIFields, mspdiLimits(app.userDir())); !errors.As(err, &tooLarge) {
		t.Fatalf("at the default limit: err = %v, want refused", err)
	}
	if _, err := app.SetImportTaskLimit(150_000, "manual", true); err != nil {
		t.Fatal(err)
	}
	if got := mspdiLimits(app.userDir()).TaskLimit(); got != 150_000 {
		t.Fatalf("limit applied to imports = %d, want 150,000", got)
	}
	if _, err := export.FromMSPDIWithOptions(file, allMSPDIFields, mspdiLimits(app.userDir())); errors.As(err, &tooLarge) {
		t.Fatalf("after raising to 150,000 the 100,001-task file is still refused: %v", err)
	}
}
