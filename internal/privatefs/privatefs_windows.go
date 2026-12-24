// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package privatefs

import (
	"crypto/rand"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The access list is the one that Windows gives a user's own profile folder:
// full access for the user, SYSTEM and Administrators, and for nobody else.
// It is protected, so the parent folder cannot add to it.
//
// It has no effect on FAT and exFAT, which store no access lists. On a
// network share the server may know the user by another identity, and the list
// would lock them out of their own file. There the server's access applies.

const inherited = "OICI" // Files and folders created inside get the entry too.

func ownerOnly(flags string) (*windows.SECURITY_DESCRIPTOR, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("read the current user: %w", err)
	}
	var list strings.Builder
	list.WriteString("D:P")
	for _, trustee := range []string{user.User.Sid.String(), "SY", "BA"} {
		list.WriteString("(A;" + flags + ";FA;;;" + trustee + ")")
	}
	return windows.SecurityDescriptorFromString(list.String())
}

// attributes returns what makes a new entry in dir private, or nil where that
// must be left to a server.
func attributes(dir, flags string) (*windows.SecurityAttributes, error) {
	if onNetwork(dir) {
		return nil, nil
	}
	descriptor, err := ownerOnly(flags)
	if err != nil {
		return nil, err
	}
	return &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: descriptor,
	}, nil
}

// CreateTemp is os.CreateTemp for a private file.
func CreateTemp(dir, pattern string) (*os.File, error) {
	name := tempName(dir, pattern)
	return create(name, windows.GENERIC_READ|windows.GENERIC_WRITE)
}

// CreateNew creates a private file for writing. It fails if path exists.
func CreateNew(path string) (*os.File, error) {
	return create(path, windows.GENERIC_WRITE)
}

func create(path string, access uint32) (*os.File, error) {
	private, err := attributes(filepath.Dir(path), "")
	if err != nil {
		return nil, &os.PathError{Op: "create", Path: path, Err: err}
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, &os.PathError{Op: "create", Path: path, Err: err}
	}
	// As os.OpenFile with O_EXCL: a link at path counts as existing.
	handle, err := windows.CreateFile(name, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, private,
		windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "create", Path: path, Err: err}
	}
	return os.NewFile(uintptr(handle), path), nil
}

// MkdirTemp is os.MkdirTemp for a folder that is private, as is everything
// created inside it.
func MkdirTemp(dir, pattern string) (string, error) {
	path := tempName(dir, pattern)
	private, err := attributes(filepath.Dir(path), inherited)
	if err != nil {
		return "", &os.PathError{Op: "mkdir", Path: path, Err: err}
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", &os.PathError{Op: "mkdir", Path: path, Err: err}
	}
	if err := windows.CreateDirectory(name, private); err != nil {
		return "", &os.PathError{Op: "mkdir", Path: path, Err: err}
	}
	return path, nil
}

// tempName fills in the last * of pattern. The name is random enough that
// it need not be tried again.
func tempName(dir, pattern string) string {
	if dir == "" {
		dir = os.TempDir()
	}
	if !os.IsPathSeparator(dir[len(dir)-1]) {
		dir += string(os.PathSeparator)
	}
	prefix, suffix := pattern, ""
	if i := strings.LastIndexByte(pattern, '*'); i >= 0 {
		prefix, suffix = pattern[:i], pattern[i+1:]
	}
	return dir + prefix + rand.Text() + suffix
}

// SecureDir makes an existing folder private, and with it what is inside and
// takes its access from the folder. A folder that is private already is not
// touched. One that cannot be made private stays in use as it was, because
// refusing it would keep the user from their projects.
func SecureDir(path string) error {
	if err := secureDir(path); err != nil {
		log.Printf("other users of this computer may be able to open %q: %v", path, err)
	}
	return nil
}

func secureDir(path string) error {
	if onNetwork(path) {
		return nil
	}
	folder, err := openDir(path, windows.READ_CONTROL|windows.FILE_READ_ATTRIBUTES)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(folder) }()
	var features uint32
	if err := windows.GetVolumeInformationByHandle(folder, nil, 0, nil, nil, &features, nil, 0); err != nil {
		return fmt.Errorf("inspect its drive: %w", err)
	}
	if features&windows.FILE_PERSISTENT_ACLS == 0 {
		return nil
	}
	current, err := windows.GetSecurityInfo(folder, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("read its access list: %w", err)
	}
	private, err := ownerOnly(inherited)
	if err != nil {
		return err
	}
	if !opensToOthers(current.String(), private.String()) {
		return nil
	}
	list, _, err := private.DACL()
	if err != nil {
		return fmt.Errorf("build its access list: %w", err)
	}
	writable, err := openDir(path, windows.READ_CONTROL|windows.WRITE_DAC|windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(writable) }()
	if err := windows.SetSecurityInfo(writable, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, list, nil); err != nil {
		return fmt.Errorf("set its access list: %w", err)
	}
	return nil
}

var accessEntry = regexp.MustCompile(`\(([^()]*)`)

// opensToOthers reports whether the access list current, in Windows' text
// form, lets in anyone whom the list private does not. Windows writes some
// users under a short name, so the trustees are compared in the form in which
// it wrote both. An entry of an unknown form counts as letting others in.
func opensToOthers(current, private string) bool {
	trusted := map[string]bool{
		"CO": true, // Whoever creates an entry, which only the trusted can.
		"OW": true, // The owner of the entry.
	}
	for _, entry := range accessEntry.FindAllStringSubmatch(private, -1) {
		trusted[strings.Split(entry[1], ";")[5]] = true
	}
	entries := accessEntry.FindAllStringSubmatch(current, -1)
	if len(entries) == 0 {
		// Without a list everyone has access; an empty one keeps the user out.
		return true
	}
	for _, entry := range entries {
		fields := strings.Split(entry[1], ";")
		if fields[0] == "D" {
			continue
		}
		if fields[0] != "A" || len(fields) != 6 || !trusted[fields[5]] {
			return true
		}
	}
	return false
}

// onNetwork reports whether an existing folder is on another computer. It
// follows links and mapped drives. A drive that cannot say counts as local.
func onNetwork(dir string) bool {
	folder, err := openDir(dir, windows.FILE_READ_ATTRIBUTES)
	if err != nil {
		return false // Creating the entry will report it.
	}
	defer func() { _ = windows.CloseHandle(folder) }()
	path := make([]uint16, windows.MAX_LONG_PATH)
	const finalDOSName = 0
	length, err := windows.GetFinalPathNameByHandle(folder, &path[0], uint32(len(path)), finalDOSName)
	return err == nil && int(length) <= len(path) &&
		strings.HasPrefix(windows.UTF16ToString(path[:length]), `\\?\UNC\`)
}

func openDir(path string, access uint32) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, &os.PathError{Op: "open", Path: path, Err: err}
	}
	folder, err := windows.CreateFile(name, access,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return 0, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return folder, nil
}
