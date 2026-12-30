// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"bytes"
	"flag"
	"os"
	"strings"
	"testing"
)

func parseArgs(t *testing.T, args ...string) *Config {
	t.Helper()
	oldArgs := os.Args
	oldCommandLine := flag.CommandLine
	t.Cleanup(func() {
		os.Args = oldArgs
		flag.CommandLine = oldCommandLine
	})
	os.Args = append([]string{"gopmgr"}, args...)
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	return ParseFlags()
}

func TestPrintVersion_ContainsBanner(t *testing.T) {
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w
	t.Cleanup(func() { os.Stdout = old })

	PrintVersion()

	_ = w.Close()
	os.Stdout = old

	var buf bytes.Buffer
	if _, err := buf.ReadFrom(r); err != nil {
		t.Fatalf("ReadFrom: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"GoPMgr " + Version, "GPL"} {
		if !strings.Contains(out, want) {
			t.Errorf("PrintVersion output %q missing %q", out, want)
		}
	}
}

func TestParseFlags_Defaults(t *testing.T) {
	cfg := parseArgs(t)
	want := Config{ExportFormat: "pdf"}
	if *cfg != want {
		t.Fatalf("ParseFlags() defaults = %+v, want %+v", *cfg, want)
	}
}

// One flag at a time, so that two flags bound to each other's field (-check
// running a repair, for example) are caught.
func TestParseFlags_BoolFlags(t *testing.T) {
	for arg, want := range map[string]Config{
		"-version":     {ShowVersion: true},
		"-check":       {CheckOnly: true},
		"-repair":      {Repair: true},
		"-update":      {UpdateCheck: true},
		"-schema-dump": {SchemaDump: true},
		"-stats":       {ShowStats: true},
		"-vacuum":      {Vacuum: true},
		"-encrypt":     {EncryptExport: true},
		"-debug":       {DebugMode: true},
	} {
		t.Run(arg, func(t *testing.T) {
			want.ExportFormat = "pdf"
			if got := *parseArgs(t, arg); got != want {
				t.Fatalf("ParseFlags(%s) = %+v, want %+v", arg, got, want)
			}
		})
	}
}

func TestParseFlags_StringFlags(t *testing.T) {
	cfg := parseArgs(t,
		"-export-audit", "/tmp/audit.csv",
		"-username", "alice",
		"-password-env", "GOPMGR_PW",
		"-format", "docx",
		"-export", "/tmp/out.docx",
	)
	want := Config{
		ExportAuditPath: "/tmp/audit.csv",
		Username:        "alice",
		PasswordEnv:     "GOPMGR_PW",
		ExportFormat:    "docx",
		ExportPath:      "/tmp/out.docx",
	}
	if *cfg != want {
		t.Fatalf("ParseFlags() = %+v, want %+v", *cfg, want)
	}
}

func TestParseFlags_PositionalProjectPath(t *testing.T) {
	for _, tc := range []struct {
		name      string
		args      []string
		wantPath  string
		wantStats bool
	}{
		{"flag without positional path", []string{"-check"}, "", false},
		{"flag with space-containing path", []string{"-stats", "/Users/alice/My Plan.gopmgr"}, "/Users/alice/My Plan.gopmgr", true},
		{"multiple positional args uses first", []string{"first.gopmgr", "second.gopmgr"}, "first.gopmgr", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := parseArgs(t, tc.args...)
			if cfg.ProjectPath != tc.wantPath || cfg.ShowStats != tc.wantStats {
				t.Fatalf("parseArgs(%v) -> ProjectPath=%q ShowStats=%v, want %q %v",
					tc.args, cfg.ProjectPath, cfg.ShowStats, tc.wantPath, tc.wantStats)
			}
		})
	}
}
