// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopmgr/internal/cli"
	"gopmgr/internal/crypto"
	"gopmgr/internal/db"
	"gopmgr/internal/export"
	"gopmgr/internal/money"
	"gopmgr/internal/sysmem"
)

// seedHeadlessProject creates a plaintext project DB with one project row
// and returns an open handle.
func seedHeadlessProject(t *testing.T) *db.Database {
	t.Helper()
	d, err := db.InitDB(filepath.Join(t.TempDir(), "project.pmforge"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	if _, err := d.UpsertProject(db.Project{Name: "Headless Demo", Status: "planning", Phase: "planning"}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestParseHeadlessFormat(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in      string
		want    export.ExportFormat
		wantErr bool
	}{
		{"", export.FormatPDF, false},
		{"pdf", export.FormatPDF, false},
		{"DOCX", export.FormatDOCX, false},
		{"odt", export.FormatODT, false},
		{"xlsx", export.FormatXLSX, false},
		{"csv", export.FormatCSV, false},
		{"html", export.FormatHTML, false},
		{"mspdi", export.FormatMSPDI, false},
		{"xml", export.FormatMSPDI, false},
		{"docx ", export.FormatDOCX, false},
		{"bogus", "", true},
	}
	for _, c := range cases {
		got, err := parseHeadlessFormat(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("parseHeadlessFormat(%q) = %q, want error", c.in, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("parseHeadlessFormat(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
}

func TestRunHeadlessExportWritesFile(t *testing.T) {
	t.Parallel()
	d := seedHeadlessProject(t)
	out := filepath.Join(t.TempDir(), "schedule.csv")
	cfg := &cli.Config{ExportPath: out, ExportFormat: "csv"}
	if err := runHeadlessExport(cfg, d); err != nil {
		t.Fatalf("runHeadlessExport: %v", err)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatalf("stat export: %v", err)
	}
	if info.Size() == 0 {
		t.Fatal("export file is empty")
	}
}

// A script that exports on a small computer is held to the same share as the
// window, and no file is left behind (owner decision 2026-12-29).
func TestRunHeadlessExportIsRefusedForMemory(t *testing.T) {
	d := seedHeadlessProject(t)
	useMemory(t, sysmem.Info{Total: 400}, nil)
	out := filepath.Join(t.TempDir(), "schedule.csv")
	err := runHeadlessExport(&cli.Config{ExportPath: out, ExportFormat: "csv"}, d)
	if err == nil || !strings.Contains(err.Error(), "MB of memory") {
		t.Errorf("err = %v, want a refusal about memory", err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("a refused export left a file: %v", err)
	}
}

// TestRunHeadlessExportPropagatesEVMOverflow proves runHeadlessExport
// checks and propagates kernel.ComputeEVM's overflow error rather than
// silently writing an export file with missing or wrong EVM data, for the
// CLI headless path (a separate call site from the Wails-bound schedule
// and combined-report exports covered in report_evm_test.go).
func TestRunHeadlessExportPropagatesEVMOverflow(t *testing.T) {
	t.Parallel()
	d := seedHeadlessProject(t)
	proj, err := d.GetProject()
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	proj.StartDate = "2026-06-01"
	proj.CountryCode = "US"
	if _, err := d.UpsertProject(proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if _, err := d.SaveChart(db.Chart{
		ProjectID: proj.ID,
		Kind:      "cpm",
		Title:     "Overflow Schedule",
		Data: `{"nodes":[
			{"id":"A","duration":1,"budgeted_cost_minor_units":9223372036854775807},
			{"id":"B","duration":1,"budgeted_cost_minor_units":1}
		],"edges":[]}`,
	}); err != nil {
		t.Fatalf("SaveChart: %v", err)
	}

	out := filepath.Join(t.TempDir(), "schedule.csv")
	cfg := &cli.Config{ExportPath: out, ExportFormat: "csv"}
	if err := runHeadlessExport(cfg, d); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("runHeadlessExport error = %v, want ErrOverflow", err)
	}
	if _, statErr := os.Stat(out); statErr == nil {
		t.Fatal("runHeadlessExport wrote an export file despite the EVM overflow error")
	}
}

// TestRunHeadlessExportPrintsEarnedValueInTheProjectCurrency covers the
// --export path's own call site: earned value reads in the project's
// reporting currency, with thousands separators.
func TestRunHeadlessExportPrintsEarnedValueInTheProjectCurrency(t *testing.T) {
	t.Parallel()
	d := seedHeadlessProject(t)
	proj, err := d.GetProject()
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	proj.CurrencyCode, proj.StartDate, proj.CountryCode = "EUR", "2026-06-01", "US"
	if _, err := d.UpsertProject(proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if _, err := d.SaveChart(db.Chart{ProjectID: proj.ID, Kind: "cpm", Title: "Schedule", Data: `{"nodes":[
		{"id":"A","label":"Design","duration":4,"budgeted_cost":642250,"actual_cost":700000,"percent_complete":100},
		{"id":"B","label":"Build","duration":4,"budgeted_cost":642250}
	],"edges":[{"from":"A","to":"B"}]}`}); err != nil {
		t.Fatalf("SaveChart: %v", err)
	}

	out := filepath.Join(t.TempDir(), "schedule.html")
	if err := runHeadlessExport(&cli.Config{ExportPath: out, ExportFormat: "html"}, d); err != nil {
		t.Fatalf("runHeadlessExport: %v", err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read the export: %v", err)
	}
	if want := "Budget at completion (BAC): 1,284,500.00"; !strings.Contains(string(raw), want) {
		t.Errorf("headless schedule report is missing %q", want)
	}
}

func TestRunHeadlessExportEncrypts(t *testing.T) {
	d := seedHeadlessProject(t)
	out := filepath.Join(t.TempDir(), "schedule.csv.enc")
	const pw = "correct horse battery staple"
	t.Setenv("PMF_TEST_PW", pw)
	cfg := &cli.Config{
		ExportPath:    out,
		ExportFormat:  "csv",
		EncryptExport: true,
		PasswordEnv:   "PMF_TEST_PW",
	}
	if err := runHeadlessExport(cfg, d); err != nil {
		t.Fatalf("runHeadlessExport encrypted: %v", err)
	}
	blob, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read encrypted export: %v", err)
	}
	plain, err := crypto.DecryptBuffer(blob, pw)
	if err != nil {
		t.Fatalf("decrypt export: %v", err)
	}
	if len(plain) == 0 {
		t.Fatal("decrypted export is empty")
	}
}

func TestRunHeadlessExportEncryptRequiresPassword(t *testing.T) {
	t.Parallel()
	d := seedHeadlessProject(t)
	out := filepath.Join(t.TempDir(), "schedule.csv.enc")
	cfg := &cli.Config{ExportPath: out, ExportFormat: "csv", EncryptExport: true}
	if err := runHeadlessExport(cfg, d); err == nil {
		t.Fatal("runHeadlessExport with --encrypt but no --password-env should error")
	}
}

func TestPrintHeadlessStatsSucceeds(t *testing.T) {
	t.Parallel()
	d := seedHeadlessProject(t)
	if err := printHeadlessStats(d); err != nil {
		t.Fatalf("printHeadlessStats: %v", err)
	}
}

// TestRunHeadlessExportFormats runs the export through every format the CLI
// accepts and asserts each renderer writes a non-empty file, exercising the
// full render path (the 2026-07-05/07-11 reviews flagged the renderers as
// not dynamically covered).
func TestRunHeadlessExportFormats(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"pdf", "docx", "odt", "xlsx", "csv", "html", "mspdi"} {
		t.Run(format, func(t *testing.T) {
			d := seedHeadlessProject(t)
			out := filepath.Join(t.TempDir(), "schedule."+format)
			cfg := &cli.Config{ExportPath: out, ExportFormat: format}
			if err := runHeadlessExport(cfg, d); err != nil {
				t.Fatalf("runHeadlessExport(%s): %v", format, err)
			}
			info, err := os.Stat(out)
			if err != nil {
				t.Fatalf("stat %s export: %v", format, err)
			}
			if info.Size() == 0 {
				t.Fatalf("%s export is empty", format)
			}
		})
	}
}

// TestRunHeadlessExportRejectsBadFormat confirms an unsupported --format is
// rejected before anything is written.
func TestRunHeadlessExportRejectsBadFormat(t *testing.T) {
	t.Parallel()
	d := seedHeadlessProject(t)
	out := filepath.Join(t.TempDir(), "schedule.bogus")
	cfg := &cli.Config{ExportPath: out, ExportFormat: "bogus"}
	if err := runHeadlessExport(cfg, d); err == nil {
		t.Fatal("runHeadlessExport accepted an unsupported format")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("a file was written for a rejected format: %v", err)
	}
}

// TestHeadlessExportPassword covers every branch of the env-var password
// resolver: a missing --password-env, a named-but-unset variable, and the
// happy path. The password must come from the environment, never a flag.
func TestHeadlessExportPassword(t *testing.T) {
	t.Run("missing password-env", func(t *testing.T) {
		if _, err := headlessExportPassword(&cli.Config{PasswordEnv: "   "}); err == nil {
			t.Fatal("blank --password-env should error")
		}
	})
	t.Run("named variable unset", func(t *testing.T) {
		if _, err := headlessExportPassword(&cli.Config{PasswordEnv: "PMF_DEFINITELY_UNSET"}); err == nil {
			t.Fatal("unset password variable should error")
		}
	})
	t.Run("empty variable", func(t *testing.T) {
		t.Setenv("PMF_EMPTY_PW", "")
		if _, err := headlessExportPassword(&cli.Config{PasswordEnv: "PMF_EMPTY_PW"}); err == nil {
			t.Fatal("empty password variable should error")
		}
	})
	t.Run("resolves from environment", func(t *testing.T) {
		const pw = "correct horse battery staple"
		t.Setenv("PMF_SET_PW", pw)
		got, err := headlessExportPassword(&cli.Config{PasswordEnv: "PMF_SET_PW"})
		if err != nil {
			t.Fatalf("headlessExportPassword: %v", err)
		}
		if got != pw {
			t.Fatalf("password = %q, want %q", got, pw)
		}
	})
}

// TestOpenHeadlessDBUnencrypted confirms a plaintext project opens directly,
// with no --username/--password-env required. (The encrypted happy path and
// the missing-username case are covered in headless_encryption_test.go; this
// adds the plaintext branch and the remaining credential-failure modes.)
func TestOpenHeadlessDBUnencrypted(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "project.pmforge")
	d, err := db.InitDB(path)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	_ = d.Close()

	got, err := openHeadlessDB(&cli.Config{ProjectPath: path})
	if err != nil {
		t.Fatalf("openHeadlessDB(unencrypted): %v", err)
	}
	_ = got.Close()
}

// TestOpenHeadlessDBEncryptedCredentialFailures locks in that an encrypted
// project fails closed when the password cannot be resolved or is wrong:
// a missing --password-env, a named-but-unset variable, and the wrong
// password. Filesystem access alone must not decrypt a project.
func TestOpenHeadlessDBEncryptedCredentialFailures(t *testing.T) {
	path, _ := createHeadlessEncryptedProject(t) // helper uses username "alice"

	t.Run("missing password-env", func(t *testing.T) {
		if _, err := openHeadlessDB(&cli.Config{ProjectPath: path, Username: "alice"}); err == nil {
			t.Fatal("opened encrypted project without --password-env")
		}
	})
	t.Run("password variable unset", func(t *testing.T) {
		if _, err := openHeadlessDB(&cli.Config{ProjectPath: path, Username: "alice", PasswordEnv: "PMF_HL_UNSET"}); err == nil {
			t.Fatal("opened encrypted project with an unset password variable")
		}
	})
	t.Run("wrong password", func(t *testing.T) {
		t.Setenv("PMF_HL_BAD", "not the password")
		if _, err := openHeadlessDB(&cli.Config{ProjectPath: path, Username: "alice", PasswordEnv: "PMF_HL_BAD"}); err == nil {
			t.Fatal("opened encrypted project with the wrong password")
		}
	})
}

// --repair prints the repair log and, only when it wrote a rebuilt copy,
// how to use it. It never changes the project file and never tells the
// user to call an internal function.
func TestRunHeadlessRepairExplainsTheRebuiltCopy(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "project.gopmgr")
	d, err := db.InitDB(path)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	project, err := d.UpsertProject(db.Project{Name: "Repair Demo", Status: "planning", Phase: "planning"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	for i := range 300 {
		if _, err := d.SaveStakeholder(db.Stakeholder{ProjectID: project.ID, Name: fmt.Sprintf("S%d", i), Category: db.StakeholderTeam}); err != nil {
			t.Fatalf("seed stakeholder %d: %v", i, err)
		}
	}

	var healthy bytes.Buffer
	if damaged, err := runHeadlessRepair(d, path, &healthy); err != nil || damaged {
		t.Fatalf("repair of a healthy project = damaged %v, %v; want healthy (exit 0)", damaged, err)
	}
	if out := healthy.String(); !strings.Contains(out, "No corruption found.") || strings.Contains(out, "Check and repair") {
		t.Fatalf("healthy project output = %q, want no next steps", out)
	}
	if err := d.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	damaged, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read project: %v", err)
	}
	damaged[3*4096+1] ^= 0xFF
	if err := os.WriteFile(path, damaged, 0o600); err != nil {
		t.Fatalf("write damaged project: %v", err)
	}
	// GOPMGR_REPAIR_SAMPLE=<path> keeps a copy of the damaged file, to run
	// the built binary's --repair against by hand.
	if sample := os.Getenv("GOPMGR_REPAIR_SAMPLE"); sample != "" {
		if err := os.WriteFile(sample, damaged, 0o600); err != nil {
			t.Fatalf("write sample: %v", err)
		}
	}
	d2, err := db.InitDB(path)
	if err != nil {
		t.Fatalf("reopen damaged project: %v", err)
	}
	t.Cleanup(func() { _ = d2.Close() })

	var out bytes.Buffer
	if damaged, err := runHeadlessRepair(d2, path, &out); err != nil || !damaged {
		t.Fatalf("repair of a damaged project = damaged %v, %v; want damaged (exit 1)\n%s", damaged, err, out.String())
	}
	text := out.String()
	for _, want := range []string{
		"Corruption found.",
		"Wrote the rebuilt copy to " + path + ".bak.\nThe project file was not changed.",
		"open it in GoPMgr and choose Check and repair in Project Settings › Data Protection",
		"keeps the damaged file as " + path + ".corrupt",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output is missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "SwapInSnapshot") {
		t.Errorf("output tells the user to call an internal function:\n%s", text)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, damaged) {
		t.Fatalf("--repair changed the project file (read err %v)", err)
	}
}

// seedHeadlessProjectFile creates a plaintext project file, closes it, and
// returns its path for runHeadless to open.
func seedHeadlessProjectFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "project.gopmgr")
	d, err := db.InitDB(path)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	if _, err := d.UpsertProject(db.Project{Name: "Headless Demo", Status: "planning", Phase: "planning"}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	return path
}

// TestRunHeadlessReturnsExitStatus covers the command-line mode's exit
// statuses. runHeadless returns instead of calling os.Exit or log.Fatal, so
// its deferred Close runs on every path; a reintroduced exit would end this
// test binary rather than fail one case.
func TestRunHeadlessReturnsExitStatus(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		cfg  func(path string) *cli.Config
		want int
	}{
		{"check passes on a healthy project", func(p string) *cli.Config { return &cli.Config{ProjectPath: p, CheckOnly: true} }, 0},
		{"vacuum succeeds", func(p string) *cli.Config { return &cli.Config{ProjectPath: p, Vacuum: true} }, 0},
		{"repair of a healthy project succeeds", func(p string) *cli.Config { return &cli.Config{ProjectPath: p, Repair: true} }, 0},
		{"a missing project file fails", func(p string) *cli.Config {
			return &cli.Config{ProjectPath: filepath.Join(filepath.Dir(p), "missing.gopmgr"), CheckOnly: true}
		}, 1},
		{"an audit export that cannot be written fails", func(p string) *cli.Config {
			return &cli.Config{ProjectPath: p, ExportAuditPath: filepath.Join(filepath.Dir(p), "no-such-dir", "audit.csv")}
		}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := seedHeadlessProjectFile(t)
			if got := runHeadless(tt.cfg(path)); got != tt.want {
				t.Fatalf("runHeadless() = %d, want %d", got, tt.want)
			}
			// A read-write connection removes SQLite's write-ahead log when
			// it closes, so a leftover -wal file means Close did not run.
			// Read-only opens cannot remove it, so only they are skipped.
			cfg := tt.cfg(path)
			if !cfg.Vacuum && !cfg.Repair {
				return
			}
			if _, err := os.Stat(path + "-wal"); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s-wal remains after runHeadless (stat error %v); the database was not closed", path, err)
			}
		})
	}
}

func TestRunHeadlessExportsPreserveExistingDestination(t *testing.T) {
	t.Parallel()
	path := seedHeadlessProjectFile(t)
	for _, name := range []string{"schedule", "audit"} {
		t.Run(name, func(t *testing.T) {
			destination := filepath.Join(t.TempDir(), name+".csv")
			const original = "existing export"
			if err := os.WriteFile(destination, []byte(original), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg := &cli.Config{ProjectPath: path}
			if name == "audit" {
				cfg.ExportAuditPath = destination
			} else {
				cfg.ExportPath = destination
				cfg.ExportFormat = "csv"
			}

			if status := runHeadless(cfg); status != 1 {
				t.Errorf("exit status = %d, want 1", status)
			}
			got, err := os.ReadFile(destination)
			if err != nil || string(got) != original {
				t.Fatalf("destination = %q, %v; want original bytes", got, err)
			}
		})
	}
}
