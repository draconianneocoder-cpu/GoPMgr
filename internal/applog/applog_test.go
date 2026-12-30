// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package applog

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func restoreLogger(t *testing.T) {
	t.Helper()
	w := log.Writer()
	flags := log.Flags()
	prefix := log.Prefix()
	t.Cleanup(func() {
		log.SetOutput(w)
		log.SetFlags(flags)
		log.SetPrefix(prefix)
	})
}

// captureStderr replaces os.Stderr itself, because Init's failure branches call
// log.SetOutput(os.Stderr). The cleanup restores it even if a test stops early.
func captureStderr(t *testing.T) func() string {
	t.Helper()
	orig := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stderr = w
	var captured string
	stopped := false
	stop := func() string {
		if stopped {
			return captured
		}
		stopped = true
		os.Stderr = orig
		_ = w.Close()
		data, _ := io.ReadAll(r)
		_ = r.Close()
		captured = string(data)
		return captured
	}
	t.Cleanup(func() { stop() })
	return stop
}

func TestInitWritesAndAppendsDatedLogFile(t *testing.T) {
	restoreLogger(t)

	dir := t.TempDir()
	path1, cleanup1 := Init(dir)
	if path1 == "" {
		t.Fatal("Init returned empty logPath for writable directory")
	}
	if got, want := filepath.Dir(path1), filepath.Join(dir, "logs"); got != want {
		t.Fatalf("log directory = %q, want %q", got, want)
	}
	if base := filepath.Base(path1); !strings.HasPrefix(base, "gopmgr-") || !strings.HasSuffix(base, ".log") {
		t.Fatalf("log filename %q does not match gopmgr-<date>.log", base)
	}
	log.Print("first-line-marker")
	cleanup1()

	path2, cleanup2 := Init(dir)
	log.Print("second-line-marker")
	cleanup2()

	if path1 != path2 {
		t.Fatalf("expected same dated file across calls, got %q and %q", path1, path2)
	}
	data, err := os.ReadFile(path1)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	if got := string(data); !strings.Contains(got, "first-line-marker") || !strings.Contains(got, "second-line-marker") {
		t.Fatalf("append mode lost a line; contents:\n%s", got)
	}
}

func TestInitDegradesToStderrOnFilesystemFailures(t *testing.T) {
	t.Run("unresolvable log dir", func(t *testing.T) {
		restoreLogger(t)
		stop := captureStderr(t)
		origHome, origTemp := userHomeDir, tempDir
		t.Cleanup(func() { userHomeDir = origHome; tempDir = origTemp })
		userHomeDir = func() (string, error) { return "", errors.New("no home") }
		tempDir = func() string { return "" }

		logPath, cleanup := Init("")
		defer cleanup()
		captured := stop()
		if logPath != "" || !strings.Contains(captured, "no writable log directory found") {
			t.Fatalf("Init(\"\") = %q, stderr=%q", logPath, captured)
		}
	})

	t.Run("MkdirAll blocked by file", func(t *testing.T) {
		restoreLogger(t)
		stop := captureStderr(t)
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "logs"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}

		logPath, cleanup := Init(dir)
		defer cleanup()
		captured := stop()
		if logPath != "" || !strings.Contains(captured, "cannot create log dir") {
			t.Fatalf("Init(%q) = %q, stderr=%q", dir, logPath, captured)
		}
	})

	t.Run("OpenFile blocked by directory", func(t *testing.T) {
		restoreLogger(t)
		stop := captureStderr(t)
		dir := t.TempDir()
		logDir := filepath.Join(dir, "logs")
		// Block today and tomorrow so a midnight boundary between time.Now() calls cannot flake.
		now := time.Now()
		for _, d := range []time.Time{now, now.AddDate(0, 0, 1)} {
			if err := os.MkdirAll(filepath.Join(logDir, fmt.Sprintf("gopmgr-%s.log", d.Format("2006-01-02"))), 0o700); err != nil {
				t.Fatal(err)
			}
		}

		logPath, cleanup := Init(dir)
		defer cleanup()
		captured := stop()
		if logPath != "" || !strings.Contains(captured, "cannot open log file") {
			t.Fatalf("Init(%q) = %q, stderr=%q", dir, logPath, captured)
		}
	})
}

func TestLogDirFallbacks(t *testing.T) {
	origHome, origTemp := userHomeDir, tempDir
	t.Cleanup(func() { userHomeDir = origHome; tempDir = origTemp })

	preferred := filepath.Join("data", "GoPMgr")
	if got, want := LogDir(preferred), filepath.Join(preferred, "logs"); got != want {
		t.Fatalf("LogDir(%q) = %q, want %q", preferred, got, want)
	}

	userHomeDir = func() (string, error) { return "/fake-home", nil }
	tempDir = func() string { return "/fake-tmp" }
	wantHome := filepath.Join("/fake-home", "Documents", "GoPMgr", "logs")
	for _, blank := range []string{"", "   "} {
		if got := LogDir(blank); got != wantHome {
			t.Fatalf("LogDir(%q) = %q, want %q", blank, got, wantHome)
		}
	}

	userHomeDir = func() (string, error) { return "", errors.New("no home") }
	if got, want := LogDir(""), filepath.Join("/fake-tmp", "GoPMgr", "logs"); got != want {
		t.Fatalf("LogDir(\"\") temp fallback = %q, want %q", got, want)
	}

	tempDir = func() string { return "" }
	if got := LogDir(""); got != "" {
		t.Fatalf("LogDir(\"\") with no home or temp = %q, want empty", got)
	}
}

func TestFatalAndEmptyDialogFallback(t *testing.T) {
	restoreLogger(t)
	var logBuf strings.Builder
	log.SetOutput(&logBuf)

	origShowError, origExit := showError, osExit
	t.Cleanup(func() { showError = origShowError; osExit = origExit })

	var gotTitle, gotMessage string
	showError = func(title, message string) {
		gotTitle, gotMessage = title, message
	}
	gotCode := -1
	osExit = func(code int) { gotCode = code }

	Fatal("TAG", "user msg", "/tmp/gopmgr.log", errors.New("boom"))

	if gotCode != 1 || gotTitle != "TAG" {
		t.Fatalf("Fatal exit=%d title=%q, want 1 and TAG", gotCode, gotTitle)
	}
	for _, want := range []string{"user msg", "boom", "/tmp/gopmgr.log"} {
		if !strings.Contains(gotMessage, want) {
			t.Errorf("dialog message missing %q: %q", want, gotMessage)
		}
	}
	for _, want := range []string{"FATAL STARTUP: TAG", "user msg", "boom", "/tmp/gopmgr.log", "stack:"} {
		if !strings.Contains(logBuf.String(), want) {
			t.Errorf("logged fatal output missing %q:\n%s", want, logBuf.String())
		}
	}
	if got := dialogMessage("", "", nil); strings.TrimSpace(got) == "" {
		t.Fatal("dialogMessage with empty inputs returned blank")
	}
}

func TestInitPrunesOldLogsOnly(t *testing.T) {
	restoreLogger(t)
	root := t.TempDir()
	logDir := filepath.Join(root, "logs")
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		t.Fatal(err)
	}

	old := filepath.Join(logDir, "gopmgr-2020-01-01.log")
	recent := filepath.Join(logDir, "gopmgr-recent.log")
	// Each foreign name matches one half of gopmgr-*.log, so neither half alone may delete it.
	foreign := []string{filepath.Join(logDir, "notes.log"), filepath.Join(logDir, "gopmgr-notes.txt")}
	for _, p := range append([]string{old, recent}, foreign...) {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ancient := time.Now().AddDate(0, 0, -(retentionDays + 10))
	for _, p := range append([]string{old}, foreign...) {
		if err := os.Chtimes(p, ancient, ancient); err != nil {
			t.Fatal(err)
		}
	}

	_, cleanup := Init(root)
	defer cleanup()

	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old log was not pruned (err=%v)", err)
	}
	if _, err := os.Stat(recent); err != nil {
		t.Fatalf("recent log was pruned: %v", err)
	}
	for _, p := range foreign {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("non-GoPMgr file was pruned: %v", err)
		}
	}
}
