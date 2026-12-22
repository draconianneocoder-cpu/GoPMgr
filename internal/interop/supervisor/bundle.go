// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"gopmgr/internal/interop/registry"
)

var (
	ErrNotInstalled = errors.New("worker is not installed")
	ErrFilesDiffer  = errors.New("worker files differ from the release")
)

// Bundle is one worker as this build of GoPMgr was released with it. All of it
// comes from host code: nothing in the worker's directory or manifest can
// change what is expected or how the worker is started.
type Bundle struct {
	Release registry.Release
	Dir     string // Absolute.
	// Files lists every file, by its slash-separated path below Dir.
	Files     map[string]File
	Program   string   // One of Files.
	Arguments []string // Without the program's own name.
}

// File is the expected content of one file.
type File struct {
	Size   int64
	SHA256 [sha256.Size]byte
}

// newLaunch prepares every start of worker from bundle. Its error is a
// *Failure. The files are checked at each start, not here.
func newLaunch(host registry.Host, worker registry.Worker, bundle Bundle, operationID string) (workerLaunch, error) {
	refuse := func(kind FailureKind, cause error) (workerLaunch, error) {
		return workerLaunch{}, &Failure{Kind: kind, ExitCode: -1, cause: cause}
	}
	if worker.Incompatible != nil {
		return refuse(FailureIncompatible, worker.Incompatible)
	}
	if worker.Stage == registry.StageOff {
		return refuse(FailureNotAvailable, fmt.Errorf("worker %v is off", worker.Release))
	}
	if len(worker.Capabilities) == 0 {
		return refuse(FailureIncompatible, fmt.Errorf("worker %v offers nothing", worker.Release))
	}
	if bundle.Release != worker.Release {
		return refuse(FailureHost, fmt.Errorf("worker %v has the files of %v", worker.Release, bundle.Release))
	}
	// The worker starts in its scratch directory, so a relative path would
	// name a file there.
	if _, listed := bundle.Files[bundle.Program]; !listed || !filepath.IsAbs(bundle.Dir) {
		return refuse(FailureHost, fmt.Errorf("worker %v has no listed program in an absolute directory", worker.Release))
	}
	// The check and the launch must name the same directory.
	bundle.Dir = filepath.Clean(bundle.Dir)
	program := filepath.Join(bundle.Dir, filepath.FromSlash(bundle.Program))
	return workerLaunch{
		pluginID: worker.ID,
		limits:   worker.Limits,
		verify:   bundle.verify,
		path:     program,
		argv:     append([]string{program}, bundle.Arguments...),
		bootstrap: bootstrapIdentity{operationID: operationID, workerID: worker.ID,
			minimumMinor: host.MinimumMinor, maximumMinor: host.MaximumMinor},
	}, nil
}

// verify compares the installed files with the release. Any other error than
// ErrNotInstalled and ErrFilesDiffer means that they could not be checked.
//
// A program that runs as the same user can still change a file between this
// check and its use.
func (b Bundle) verify() error {
	info, err := os.Lstat(b.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %w", ErrNotInstalled, err)
	}
	if err != nil {
		return fmt.Errorf("find worker files: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s is not a directory", ErrFilesDiffer, b.Dir)
	}
	root, err := os.OpenRoot(b.Dir)
	if err == nil {
		defer func() { _ = root.Close() }()
		err = b.compare(root)
	}
	if errors.Is(err, fs.ErrNotExist) {
		// It was there a moment ago.
		return fmt.Errorf("%w: %w", ErrFilesDiffer, err)
	}
	return err
}

func (b Bundle) compare(root *os.Root) error {
	expected := map[string]bool{".": true}
	for name := range b.Files {
		for dir := path.Dir(name); !expected[dir]; dir = path.Dir(dir) {
			expected[dir] = true
		}
	}
	// The names come from the directory, because some systems would also open
	// a listed name that is spelled in another case.
	found := 0
	err := fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("read worker files: %w", err)
		}
		if entry.IsDir() && expected[name] {
			return nil
		}
		want, listed := b.Files[name]
		if !listed || !entry.Type().IsRegular() {
			return fmt.Errorf("%w: unexpected %s", ErrFilesDiffer, name)
		}
		found++
		return want.compare(root, name)
	})
	if err == nil && found != len(b.Files) {
		err = fmt.Errorf("%w: %d of %d files found", ErrFilesDiffer, found, len(b.Files))
	}
	return err
}

func (f File) compare(root *os.Root, name string) error {
	file, err := root.Open(name)
	if err != nil {
		return fmt.Errorf("open worker file: %w", err)
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	// One byte more shows that the file is too long, whatever its length.
	if _, err := io.Copy(hash, io.LimitReader(file, f.Size+1)); err != nil {
		return fmt.Errorf("read worker file: %w", err)
	}
	if [sha256.Size]byte(hash.Sum(nil)) != f.SHA256 {
		return fmt.Errorf("%w: %s has other content", ErrFilesDiffer, name)
	}
	return nil
}
