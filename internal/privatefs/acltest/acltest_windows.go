// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

// Package acltest lets tests check who can open a file on Windows.
package acltest

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// OpenDir returns a new folder whose files every user of the computer can
// change. The folder that t.TempDir returns is private already, so nothing
// tested there shows that GoPMgr made a file private.
func OpenDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if out, err := exec.Command("icacls", dir, "/grant", "*S-1-5-32-545:(OI)(CI)M").CombinedOutput(); err != nil {
		t.Fatalf("open the folder to all users: %v\n%s", err, out)
	}
	control := filepath.Join(dir, "control")
	if err := os.WriteFile(control, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !OpenToUsers(t, control) {
		t.Fatal("an ordinary file here is not open to all users, so this folder shows nothing")
	}
	if err := os.Remove(control); err != nil {
		t.Fatal(err)
	}
	return dir
}

// OpenToUsers reports whether the group of all users has access to path.
func OpenToUsers(t *testing.T, path string) bool {
	t.Helper()
	for _, trustee := range trustees(t, path) {
		if trustee == "BU" {
			return true
		}
	}
	return false
}

// RequirePrivate checks that only the current user, SYSTEM and Administrators
// have access to path.
func RequirePrivate(t *testing.T, path string) {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, trustee := range trustees(t, path) {
		if trustee == "SY" || trustee == "BA" {
			found[trustee] = true
			continue
		}
		sid, err := windows.StringToSid(trustee)
		if err != nil || !sid.Equals(user.User.Sid) {
			t.Errorf("%s gives access to %s", filepath.Base(path), trustee)
			continue
		}
		found["user"] = true
	}
	if !found["user"] || !found["SY"] || !found["BA"] {
		t.Errorf("%s gives access only to %v", filepath.Base(path), found)
	}
}

var entry = regexp.MustCompile(`\(A;[^;]*;[^;]*;[^;]*;[^;]*;([^)]*)\)`)

func trustees(t *testing.T, path string) []string {
	t.Helper()
	security, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	text := security.String()
	if !strings.Contains(text, "(") {
		t.Fatalf("%s has no access list: %q", path, text)
	}
	var names []string
	for _, match := range entry.FindAllStringSubmatch(text, -1) {
		names = append(names, match[1])
	}
	return names
}
