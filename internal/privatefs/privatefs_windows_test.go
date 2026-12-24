// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package privatefs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"gopmgr/internal/privatefs/acltest"
)

func write(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func accessList(t *testing.T, path string) string {
	t.Helper()
	security, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	return security.String()
}

func TestNewEntriesInAnOpenFolderArePrivate(t *testing.T) {
	open := acltest.OpenDir(t)

	temporary, err := CreateTemp(open, "report-*.docx")
	if err != nil {
		t.Fatal(err)
	}
	if name := filepath.Base(temporary.Name()); !strings.HasPrefix(name, "report-") || !strings.HasSuffix(name, ".docx") {
		t.Errorf("temporary file is called %q", name)
	}
	if _, err := temporary.WriteString("content"); err != nil {
		t.Fatal(err)
	}
	back := make([]byte, 7)
	if _, err := temporary.ReadAt(back, 0); err != nil || string(back) != "content" {
		t.Errorf("read back %q, %v", back, err)
	}
	if err := temporary.Close(); err != nil {
		t.Fatal(err)
	}
	acltest.RequirePrivate(t, temporary.Name())

	path := filepath.Join(open, "new")
	file, err := CreateNew(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	acltest.RequirePrivate(t, path)
	if _, err := CreateNew(path); !errors.Is(err, fs.ErrExist) {
		t.Errorf("creating a file twice = %v, want it to exist", err)
	}

	folder, err := MkdirTemp(open, "staging-*")
	if err != nil {
		t.Fatal(err)
	}
	acltest.RequirePrivate(t, folder)
	// SQLite and GnuPG create their files here themselves.
	inside := filepath.Join(folder, "inside")
	write(t, inside)
	acltest.RequirePrivate(t, inside)
}

func TestSecureDirClosesAFolderAndWhatIsInside(t *testing.T) {
	open := acltest.OpenDir(t)
	existing := filepath.Join(open, "sub", "existing")
	if err := os.Mkdir(filepath.Dir(existing), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, existing)
	if !acltest.OpenToUsers(t, existing) {
		t.Fatal("the existing file was private already")
	}
	if err := SecureDir(open); err != nil {
		t.Fatal(err)
	}
	later := filepath.Join(open, "sub", "later")
	write(t, later)
	for _, path := range []string{open, filepath.Dir(existing), existing, later} {
		acltest.RequirePrivate(t, path)
	}
}

// A normal install is private already. Changing its list would rewrite the
// access of every project at each start.
func TestSecureDirLeavesAPrivateFolderAlone(t *testing.T) {
	folder, err := MkdirTemp(t.TempDir(), "private-")
	if err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(folder, "child")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	before := accessList(t, child)
	if !strings.Contains(before, "ID;") {
		t.Fatalf("the folder does not take its access from its parent: %s", before)
	}
	if err := SecureDir(child); err != nil {
		t.Fatal(err)
	}
	if after := accessList(t, child); after != before {
		t.Errorf("access list changed from %s to %s", before, after)
	}
}

// A server may know the user by another name, so a list for the local user
// could lock them out of their own file.
func TestNetworkFolderKeepsItsServersAccess(t *testing.T) {
	open := acltest.OpenDir(t)
	drive := filepath.VolumeName(open)
	remote := `\\localhost\` + strings.TrimSuffix(drive, ":") + "$" + strings.TrimPrefix(open, drive)
	if _, err := os.Stat(remote); err != nil {
		t.Skipf("this account cannot reach its own drive as a network share: %v", err)
	}
	if err := SecureDir(remote); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(remote, "new")
	file, err := CreateNew(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	folder, err := MkdirTemp(remote, "staging-")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{open, path, folder} {
		if !acltest.OpenToUsers(t, path) {
			t.Errorf("%s lost the access that its server gave it", path)
		}
	}
}

func TestOpensToOthers(t *testing.T) {
	const user, private = "S-1-5-21-1-2-3-1001", "D:P(A;OICI;FA;;;S-1-5-21-1-2-3-1001)(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
	for _, tc := range []struct {
		name, list string
		want       bool
	}{
		{"its own list", private, false},
		{"a profile folder", "D:AI(A;OICIID;FA;;;SY)(A;OICIID;FA;;;BA)(A;OICIID;FA;;;" + user + ")", false},
		{"the creator of an entry", "D:(A;OICIIO;FA;;;CO)(A;;FA;;;" + user + ")", false},
		{"a refusal", "D:(D;;FA;;;WD)(A;;FA;;;" + user + ")", false},
		{"all users", "D:(A;;FA;;;" + user + ")(A;OICIID;0x1200a9;;;BU)", true},
		{"another user", "D:(A;;FA;;;S-1-5-21-1-2-3-1002)", true},
		{"a conditional entry", `D:(XA;;FX;;;WD;(@User.Title=="PM"))(A;;FA;;;` + user + ")", true},
		{"no list", "D:NO_ACCESS_CONTROL", true},
		{"unreadable", "", true},
	} {
		if got := opensToOthers(tc.list, private); got != tc.want {
			t.Errorf("%s: opens to others = %v, want %v", tc.name, got, tc.want)
		}
	}
}
