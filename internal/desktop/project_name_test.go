// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopmgr/internal/users"
)

// SEC-04: a project named "Phase #2" could not be created. The name became
// part of the folder path, and the encrypted database refuses a path with
// '#' or '?' (they would be read as connection options). The folder name is
// now made safe for that; the project keeps the name the user typed.
func TestCreateProjectAcceptsAHashInItsName(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("user1", "User One", "a-strong-password-123", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	acceptNoRecoveryCodes(t, app)

	pf, err := app.CreateProject("Phase #2", "", "", "")
	if err != nil {
		t.Fatalf("CreateProject(%q): %v", "Phase #2", err)
	}
	if pf.Name != "Phase #2" {
		t.Fatalf("project name = %q, want the name as typed", pf.Name)
	}
	if folder := filepath.Base(filepath.Dir(pf.Path)); strings.ContainsAny(folder, "#?") {
		t.Fatalf("project folder %q still contains a character the database refuses", folder)
	}
	if _, err := app.CloneProject(pf.Path); err != nil {
		t.Fatalf("CloneProject of a project named with '#': %v", err)
	}
	if list, err := app.ListProjects(); err != nil || len(list) != 2 {
		t.Fatalf("ListProjects: err=%v len=%d, want 2", err, len(list))
	}
}

// When the project database cannot be created, CreateProject used to leave
// the folder it had reserved behind, empty. Here the account's own data
// folder contains '#', so the encrypted database refuses every project path.
func TestCreateProjectRemovesTheFolderItCouldNotUse(t *testing.T) {
	t.Parallel()
	store, err := users.Open(filepath.Join(t.TempDir(), "root#data"))
	if err != nil {
		t.Fatalf("users.Open: %v", err)
	}
	app := &App{store: store}
	t.Cleanup(func() { app.shutdown(context.Background()) })
	if _, err := app.CreateAccount("user1", "User One", "a-strong-password-123", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	acceptNoRecoveryCodes(t, app)

	if _, err := app.CreateProject("Plan", "", "", ""); err == nil {
		t.Fatal("CreateProject succeeded under a data folder the database refuses")
	}
	projects := filepath.Join(app.currentSession().user.DataDir, "projects")
	entries, err := os.ReadDir(projects)
	if err != nil {
		t.Fatalf("read projects folder: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("a failed CreateProject left %d entries behind, first %q", len(entries), entries[0].Name())
	}
}

// The Projects page showed the name in a project's folder. The folder keeps
// the name the project was created with, so a renamed project had its old name
// there, and a restored one was called "restored-project". A clone's own
// database kept its source's name.
func TestListAndCloneUseTheStoredProjectName(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("user1", "User One", "a-strong-password-123", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	path := mustOpenProject(t, app, "First Name")
	meta, err := app.GetProjectMeta()
	if err != nil {
		t.Fatalf("GetProjectMeta: %v", err)
	}
	meta.Name = "Second Name"
	if _, err := app.UpdateProjectMeta(meta); err != nil {
		t.Fatalf("UpdateProjectMeta: %v", err)
	}
	// One clone of the open project, one of the closed project: they are
	// copied in different ways.
	fromOpen, err := app.CloneProject(path)
	if err != nil {
		t.Fatalf("CloneProject (open): %v", err)
	}
	if err := app.CloseProject(); err != nil {
		t.Fatal(err)
	}
	fromClosed, err := app.CloneProject(fromOpen.Path)
	if err != nil {
		t.Fatalf("CloneProject (closed): %v", err)
	}
	// A file that is not a readable project keeps its folder's name.
	damaged := filepath.Join(filepath.Dir(filepath.Dir(path)), "20260102-030405-Damaged", "project.gopmgr")
	if err := os.MkdirAll(filepath.Dir(damaged), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(damaged, []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		path:            "Second Name",
		fromOpen.Path:   "Second Name copy",
		fromClosed.Path: "Second Name copy copy",
		damaged:         "Damaged",
	}
	if fromOpen.Name != want[fromOpen.Path] || fromClosed.Name != want[fromClosed.Path] {
		t.Errorf("clones are named %q and %q", fromOpen.Name, fromClosed.Name)
	}
	list, err := app.ListProjects()
	if err != nil {
		t.Fatal(err)
	}
	overview, err := app.ProjectsOverview()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != len(want) || len(overview) != len(want) {
		t.Fatalf("listed %d and overview %d projects, want %d", len(list), len(overview), len(want))
	}
	for _, p := range list {
		if p.Name != want[p.Path] {
			t.Errorf("ListProjects names %s %q, want %q", p.Path, p.Name, want[p.Path])
		}
	}
	for _, p := range overview {
		if p.Name != want[p.Path] {
			t.Errorf("ProjectsOverview names %s %q, want %q", p.Path, p.Name, want[p.Path])
		}
	}
}

// Projects can store the same name: a person may type it twice, and a clone
// made by an earlier version kept its source's name. The list must still tell
// them apart, because it is where one is chosen for deletion.
func TestListTellsProjectsWithTheSameNameApart(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("user1", "User One", "a-strong-password-123", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	first := mustOpenProject(t, app, "Plan")
	if err := app.CloseProject(); err != nil {
		t.Fatal(err)
	}
	second := mustOpenProject(t, app, "Plan")
	if err := app.CloseProject(); err != nil {
		t.Fatal(err)
	}
	other := mustOpenProject(t, app, "Budget")
	if err := app.CloseProject(); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"Plan copy", "Plan copy 2", "Plan copy 3"} {
		clone, err := app.CloneProject(first)
		if err != nil {
			t.Fatalf("clone %d: %v", i+1, err)
		}
		if clone.Name != want {
			t.Errorf("clone %d is named %q, want %q", i+1, clone.Name, want)
		}
	}

	list, err := app.ListProjects()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, p := range list {
		names[p.Path] = p.Name
	}
	for _, path := range []string{first, second} {
		if want := "Plan (" + filepath.Base(filepath.Dir(path)) + ")"; names[path] != want {
			t.Errorf("ListProjects names %s %q, want %q", path, names[path], want)
		}
	}
	if names[other] != "Budget" {
		t.Errorf("a name used once is listed as %q", names[other])
	}
}
