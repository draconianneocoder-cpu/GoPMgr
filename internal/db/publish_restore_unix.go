// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin || linux

package db

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// publishRestoredFile moves the staged project file source to destination
// without replacing anything already at destination. On success source is
// gone; on failure source is unchanged and destination is as it was.
//
// A no-replace rename is tried first. A file system without one (NFS and
// sshfs on Linux; ExFAT and FAT) falls back to a hard link, which also
// refuses an existing name, and one without hard links either (ExFAT and
// FAT) to a rename after checking the name is free (owner decision of
// 2026-12-08, review R-4). That last step can replace an entry created
// between the check and the rename, but restore publishes into a project
// folder that was just created for it, readable only by the user.
func publishRestoredFile(source, destination string) error {
	err := renameNoReplace(source, destination)
	if err == nil || !renameNoReplaceUnsupported(err) {
		return err
	}
	err = publishByLink(source, destination)
	if err == nil || !linkUnsupported(err) {
		return err
	}
	return publishByCheckedRename(source, destination)
}

// publishBackupFile publishes a complete archive in a shared project
// directory. The caller owns the private staging directory and its cleanup.
func publishBackupFile(source, destination string) error {
	err := renameNoReplace(source, destination)
	if err == nil || !renameNoReplaceUnsupported(err) {
		return err
	}
	err = os.Link(source, destination)
	// Network filesystems can report EEXIST on a retried successful link.
	if errors.Is(err, fs.ErrExist) && sameFile(source, destination) {
		return nil
	}
	if linkUnsupported(err) {
		return fmt.Errorf("backup volume does not support atomic publication: %w", err)
	}
	return err
}

// linkUnsupported reports a file system without hard links. Linux's vfat
// answers EPERM, which for a file this process just created means exactly
// that; ExFAT and FAT on macOS answer ENOTSUP.
func linkUnsupported(err error) bool {
	return errors.Is(err, errors.ErrUnsupported) || errors.Is(err, fs.ErrPermission)
}

// publishByLink links destination to source, then removes source.
func publishByLink(source, destination string) error {
	if err := os.Link(source, destination); err != nil {
		// Over NFS a retried link can report EEXIST although the first
		// attempt created it; the link is ours if both names are one file.
		if !errors.Is(err, fs.ErrExist) || !sameFile(source, destination) {
			return err
		}
	}
	if err := os.Remove(source); err != nil {
		// Leave no second name for the project behind: undo the link.
		if undoErr := os.Remove(destination); undoErr != nil {
			return errors.Join(fmt.Errorf("remove staging name after link: %w", err), fmt.Errorf("undo link: %w", undoErr))
		}
		return fmt.Errorf("remove staging name after link: %w", err)
	}
	return nil
}

// publishByCheckedRename renames source to destination after checking that
// nothing, not even a dangling symbolic link, is at destination.
func publishByCheckedRename(source, destination string) error {
	if _, err := os.Lstat(destination); err == nil {
		return fmt.Errorf("rename %s: %w", destination, fs.ErrExist)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(source, destination)
}

func sameFile(a, b string) bool {
	ai, err := os.Lstat(a)
	if err != nil {
		return false
	}
	bi, err := os.Lstat(b)
	return err == nil && os.SameFile(ai, bi)
}
