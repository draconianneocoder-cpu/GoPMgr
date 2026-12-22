// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"gopmgr/internal/interop/contract"
	v1 "gopmgr/internal/interop/contract/interopv1"
	"gopmgr/internal/interop/registry"
)

const (
	fixtureProgram = "bin/worker.exe"
	fixtureData    = "lib/data/table.bin"
	// A worker with its own ID and capability. It refuses any other.
	otherWorkerRole = "worker-test-grpc-ends-other"
)

var (
	fixtureRelease = registry.Release{ID: "fixture-worker", Version: "1.0.0"}
	otherRelease   = registry.Release{ID: "com.example.importer", Version: "0.9.0"}
)

// installBundle installs a worker as a release would, and lists its files
// from the bytes it wrote. The worker never reads the data file, so only the
// file check can notice a change to it.
func installBundle(t *testing.T, release registry.Release, role string, program []byte) Bundle {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "worker")
	bundle := Bundle{Release: release, Dir: dir, Program: fixtureProgram, Arguments: []string{role}, Files: map[string]File{}}
	for name, content := range map[string][]byte{fixtureProgram: program, fixtureData: []byte("table"), "NOTICE": []byte("notice")} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o700); err != nil {
			t.Fatal(err)
		}
		bundle.Files[name] = File{Size: int64(len(content)), SHA256: sha256.Sum256(content)}
	}
	return bundle
}

func testProgram(t *testing.T) []byte {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	return program
}

func overwrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestBundleMustMatchTheRelease(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "table.bin")
	overwrite(t, outside, "table")
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, bundle *Bundle)
		want   error
	}{
		{"intact", func(*testing.T, *Bundle) {}, nil},
		{"not installed", func(t *testing.T, b *Bundle) { must(t, os.RemoveAll(b.Dir)) }, ErrNotInstalled},
		{"a file is in its place", func(t *testing.T, b *Bundle) {
			must(t, os.RemoveAll(b.Dir))
			overwrite(t, b.Dir, "")
		}, ErrFilesDiffer},
		{"all files missing", func(t *testing.T, b *Bundle) {
			must(t, os.RemoveAll(b.Dir))
			must(t, os.Mkdir(b.Dir, 0o700))
		}, ErrFilesDiffer},
		{"one file missing", func(t *testing.T, b *Bundle) { must(t, os.Remove(filepath.Join(b.Dir, "NOTICE"))) }, ErrFilesDiffer},
		{"same size, other content", func(t *testing.T, b *Bundle) {
			overwrite(t, filepath.Join(b.Dir, fixtureData), "tablE")
		}, ErrFilesDiffer},
		{"longer", func(t *testing.T, b *Bundle) { overwrite(t, filepath.Join(b.Dir, fixtureData), "table ") }, ErrFilesDiffer},
		{"extra file", func(t *testing.T, b *Bundle) {
			overwrite(t, filepath.Join(b.Dir, "lib", "data", "injected.jar"), "table")
		}, ErrFilesDiffer},
		{"extra directory", func(t *testing.T, b *Bundle) { must(t, os.Mkdir(filepath.Join(b.Dir, "extra"), 0o700)) }, ErrFilesDiffer},
		{"other case", func(t *testing.T, b *Bundle) {
			must(t, os.Rename(filepath.Join(b.Dir, "NOTICE"), filepath.Join(b.Dir, "notice")))
		}, ErrFilesDiffer},
		{"directory in place of a file", func(t *testing.T, b *Bundle) {
			must(t, os.Remove(filepath.Join(b.Dir, "NOTICE")))
			must(t, os.Mkdir(filepath.Join(b.Dir, "NOTICE"), 0o700))
		}, ErrFilesDiffer},
		// The three links lead to exactly the right content.
		{"linked file", func(t *testing.T, b *Bundle) {
			path := filepath.Join(b.Dir, fixtureData)
			must(t, os.Remove(path))
			must(t, os.Symlink(outside, path))
		}, ErrFilesDiffer},
		{"linked directory", func(t *testing.T, b *Bundle) {
			path := filepath.Join(b.Dir, "lib")
			moved := b.Dir + "-lib"
			must(t, os.Rename(path, moved))
			must(t, os.Symlink(moved, path))
		}, ErrFilesDiffer},
		{"linked bundle", func(t *testing.T, b *Bundle) {
			moved := b.Dir + "-moved"
			must(t, os.Rename(b.Dir, moved))
			must(t, os.Symlink(moved, b.Dir))
		}, ErrFilesDiffer},
		// ADR10-003: what the directory says about itself does not count.
		{"changed file with a matching list beside it", func(t *testing.T, b *Bundle) {
			overwrite(t, filepath.Join(b.Dir, fixtureData), "tablE")
			overwrite(t, filepath.Join(b.Dir, "lock.json"), fmt.Sprintf(`{"files": {%q: "%x"}}`, fixtureData, sha256.Sum256([]byte("tablE"))))
		}, ErrFilesDiffer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bundle := installBundle(t, fixtureRelease, "", []byte("program"))
			tc.change(t, &bundle)
			err := bundle.verify()
			if !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
				t.Fatalf("verify = %v, want %v", err, tc.want)
			}
		})
	}
}

// A file that cannot be read may well be right. The host must not start the
// worker, but it must not report changed files either.
func TestUnreadableBundleIsNotReportedAsChanged(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a file that its owner cannot read")
	}
	bundle := installBundle(t, fixtureRelease, "", []byte("program"))
	must(t, os.Chmod(filepath.Join(bundle.Dir, fixtureData), 0))
	err := bundle.verify()
	if !errors.Is(err, fs.ErrPermission) || errors.Is(err, ErrFilesDiffer) || errors.Is(err, ErrNotInstalled) {
		t.Fatalf("verify = %v, want only a permission error", err)
	}
}

func fixtureManifest(release registry.Release, capability string) []byte {
	id := fixtureTransport.ID()
	return []byte(`{"api_version": "gopmgr.plugin/v1", "id": "` + release.ID + `", "version": "` + release.Version + `",
		"protocol": {"minimum": {"major": 1, "minor": 0}, "maximum": {"major": 1, "minor": 2}},
		"record_schemas": {"minimum": 1, "maximum": 1}, "transports": {"` + runtime.GOOS + `": "` + id + `"},
		"capabilities": [{"id": "` + capability + `", "direction": "read", "formats": [{"id": "mspdi", "families": ["2019"]}]}]}`)
}

func fixtureHost(releases map[registry.Release]registry.Policy) registry.Host {
	return registry.Host{Platform: runtime.GOOS, Transport: fixtureTransport.ID(), MaximumMinor: 2,
		RecordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1}, Releases: releases}
}

func fixturePolicy(capability string, limits registry.Limits) registry.Policy {
	return registry.Policy{Stage: registry.StageImport, Limits: limits,
		Tested: []registry.Capability{{ID: capability, Direction: registry.Read, Format: "mspdi", Family: "2019"}}}
}

func fixtureWorker() registry.Worker {
	return registry.Worker{Release: fixtureRelease, Stage: registry.StageImport, Limits: fixtureLimits, Capabilities: []registry.Capability{{ID: "schedule.inspect"}}}
}

// runBundleJob runs one job on capability and counts how often it was sent.
func runBundleJob(ctx context.Context, owner *supervisor, transport *launchCounter, launch workerLaunch,
	capability string, slotWait time.Duration) (jobs int, err error) {
	err = owner.runJob(ctx, transport, launch, slotWait, 8*time.Second, sessionOffer{
		recordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1}, jobID: "fixture-job",
	}, func(stream contract.SessionStream) error {
		jobs++
		if err := stream.Send(&v1.HostCommand{JobId: "fixture-job", Sequence: 2,
			Command: &v1.HostCommand_Execute{Execute: &v1.ExecuteCommand{CapabilityId: capability}},
		}); err != nil {
			return err
		}
		for {
			event, err := stream.Recv()
			if err != nil || event.GetCompleted() != nil {
				return err
			}
		}
	})
	return jobs, err
}

// TPT-015: the host learns what each worker can do from the registry alone,
// and runs both through the same code. Each fixture refuses the other's ID and
// capability, so a mix-up of the two would fail.
func TestTwoUnrelatedWorkersRunThroughOneHost(t *testing.T) {
	releases := []registry.Release{fixtureRelease, otherRelease}
	capabilities := []string{"schedule.inspect", "schedule.import"}
	roles := []string{"worker-test-grpc-ends-completed", otherWorkerRole}
	program := testProgram(t)
	bundles := map[registry.Release]Bundle{}
	policies := map[registry.Release]registry.Policy{}
	var manifests [][]byte
	for i, release := range releases {
		bundles[release] = installBundle(t, release, roles[i], program)
		policies[release] = fixturePolicy(capabilities[i], fixtureLimits)
		manifests = append(manifests, fixtureManifest(release, capabilities[i]))
	}
	host := fixtureHost(policies)
	workers, err := registry.Load(host, manifests...)
	if err != nil || len(workers) != 2 {
		t.Fatalf("workers = %v, %v", workers, err)
	}
	owner := supervisor{maxWorkers: 1}
	for _, worker := range workers {
		launch, err := newLaunch(host, worker, bundles[worker.Release], "fixture-operation")
		if err != nil {
			t.Fatal(err)
		}
		if launch.pluginID != worker.ID || launch.bootstrap.workerID != worker.ID {
			t.Fatalf("launch is for %q and %q, want %q", launch.pluginID, launch.bootstrap.workerID, worker.ID)
		}
		jobs, err := runBundleJob(t.Context(), &owner, &launchCounter{Transport: fixtureTransport}, launch, worker.Capabilities[0].ID, 0)
		if err != nil || jobs != 1 {
			t.Fatalf("%s: jobs = %d, error = %v", worker.ID, jobs, err)
		}
	}
}

// Two releases of one plugin use the same scratch at the same time. Only the
// one whose own policy allows less is ended.
func TestEachReleaseIsHeldToItsOwnLimits(t *testing.T) {
	program := testProgram(t)
	owner := supervisor{maxWorkers: 2}
	start := func(version string, scratch int64) *worker {
		release := registry.Release{ID: fixtureRelease.ID, Version: version}
		limits := registry.Limits{Memory: fixtureLimits.Memory, Scratch: scratch}
		host := fixtureHost(map[registry.Release]registry.Policy{release: fixturePolicy("schedule.inspect", limits)})
		workers, err := registry.Load(host, fixtureManifest(release, "schedule.inspect"))
		if err != nil || len(workers) != 1 {
			t.Fatalf("workers = %v, %v", workers, err)
		}
		launch, err := newLaunch(host, workers[0], installBundle(t, release, "worker-test-grpc-ends-scratch", program), "fixture-operation")
		if err != nil {
			t.Fatal(err)
		}
		return startLaunch(t, &owner, launch)
	}
	roomy := start("1.1.0", 4*fixtureScratchFill)
	tight := start("1.0.0", fixtureScratchFill/4)
	stayed := errors.New("worker stayed")
	err := serveFixtureJob(t.Context(), roomy, func(stream contract.SessionStream) error {
		requireFailure(t, serveFixtureJob(t.Context(), tight, readUntilEnd),
			Failure{Kind: FailureLimit, Resource: ResourceScratch, ExitCode: -1})
		if err := staysWithFullScratch(stream, roomy); err != nil {
			return err
		}
		return stayed
	})
	if !errors.Is(err, stayed) {
		t.Fatalf("worker within its own limits: %v", err)
	}
}

// The files are checked for every start. A check that ran only once, or before
// the wait for a slot, would miss one of these changes.
func TestChangedBundleIsNeverStarted(t *testing.T) {
	program := testProgram(t)
	tamper := func(bundle Bundle) error {
		return os.WriteFile(filepath.Join(bundle.Dir, fixtureData), []byte("tablE"), 0o600)
	}
	for _, tc := range []struct {
		name     string
		run      func(ctx context.Context, owner *supervisor, transport *launchCounter, launch workerLaunch, bundle Bundle) (int, error)
		want     FailureKind
		launches int
	}{
		{"between two jobs", func(ctx context.Context, owner *supervisor, transport *launchCounter, launch workerLaunch, bundle Bundle) (int, error) {
			if jobs, err := runBundleJob(ctx, owner, transport, launch, "schedule.inspect", 0); jobs != 1 || err != nil {
				return jobs, errors.Join(errors.New("first job failed"), err)
			}
			if err := tamper(bundle); err != nil {
				return 0, err
			}
			return runBundleJob(ctx, owner, transport, launch, "schedule.inspect", 0)
		}, FailureFilesDiffer, 1},
		{"before the retry", func(ctx context.Context, owner *supervisor, transport *launchCounter, launch workerLaunch, bundle Bundle) (int, error) {
			var changed error
			transport.onRefuse = func() { changed = tamper(bundle) }
			jobs, err := runBundleJob(ctx, owner, transport, launch, "schedule.inspect", 0)
			return jobs, errors.Join(err, changed)
		}, FailureFilesDiffer, 1},
		{"while waiting for a slot", func(ctx context.Context, owner *supervisor, transport *launchCounter, launch workerLaunch, bundle Bundle) (int, error) {
			holder, err := owner.reserve("holder")
			if err != nil {
				return 0, err
			}
			changed := make(chan error, 1)
			time.AfterFunc(200*time.Millisecond, func() {
				changed <- tamper(bundle)
				holder.finish(false)
			})
			jobs, err := runBundleJob(ctx, owner, transport, launch, "schedule.inspect", 5*time.Second)
			return jobs, errors.Join(err, <-changed)
		}, FailureFilesDiffer, 0},
		// The user should learn of a changed release even if they canceled.
		{"canceled", func(ctx context.Context, owner *supervisor, transport *launchCounter, launch workerLaunch, bundle Bundle) (int, error) {
			if err := tamper(bundle); err != nil {
				return 0, err
			}
			ctx, cancel := context.WithCancel(ctx)
			cancel()
			return runBundleJob(ctx, owner, transport, launch, "schedule.inspect", 0)
		}, FailureFilesDiffer, 0},
		{"removed", func(ctx context.Context, owner *supervisor, transport *launchCounter, launch workerLaunch, bundle Bundle) (int, error) {
			if err := os.RemoveAll(bundle.Dir); err != nil {
				return 0, err
			}
			return runBundleJob(ctx, owner, transport, launch, "schedule.inspect", 0)
		}, FailureNotInstalled, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bundle := installBundle(t, fixtureRelease, "worker-test-grpc-ends-completed", program)
			launch, err := newLaunch(fixtureHost(nil), fixtureWorker(), bundle, "fixture-operation")
			if err != nil {
				t.Fatal(err)
			}
			owner := supervisor{maxWorkers: 1}
			transport := &launchCounter{Transport: fixtureTransport}
			jobs, err := tc.run(t.Context(), &owner, transport, launch, bundle)
			var failure *Failure
			if !errors.As(err, &failure) || failure.Kind != tc.want {
				t.Fatalf("error = %v, want kind %d", err, tc.want)
			}
			if jobs != 0 || transport.launches != tc.launches {
				t.Errorf("jobs = %d, launches = %d; want 0, %d", jobs, transport.launches, tc.launches)
			}
			next, err := owner.reserve(fixtureRelease.ID)
			if err != nil {
				t.Fatalf("the refused launch kept its slot: %v", err)
			}
			next.finish(false)
		})
	}
}

func TestLaunchNeedsAUsableWorkerAndItsOwnBundle(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(worker *registry.Worker, bundle *Bundle)
		want   FailureKind
	}{
		{"incompatible worker", func(w *registry.Worker, _ *Bundle) { w.Incompatible = errors.New("fixture") }, FailureIncompatible},
		{"release that is off", func(w *registry.Worker, _ *Bundle) { w.Stage, w.Capabilities = registry.StageOff, nil }, FailureNotAvailable},
		{"nothing tested", func(w *registry.Worker, _ *Bundle) { w.Capabilities = nil }, FailureIncompatible},
		{"bundle of another version", func(_ *registry.Worker, b *Bundle) { b.Release.Version = "1.0.1" }, FailureHost},
		// Joined to the worker's scratch directory, this would name a file
		// that the host never checked.
		{"relative directory", func(_ *registry.Worker, b *Bundle) { b.Dir = "worker" }, FailureHost},
		{"unlisted program", func(_ *registry.Worker, b *Bundle) { b.Program = "bin/other" }, FailureHost},
	} {
		t.Run(tc.name, func(t *testing.T) {
			worker := fixtureWorker()
			bundle := installBundle(t, fixtureRelease, "", []byte("program"))
			tc.change(&worker, &bundle)
			_, err := newLaunch(fixtureHost(nil), worker, bundle, "fixture-operation")
			var failure *Failure
			if !errors.As(err, &failure) || failure.Kind != tc.want {
				t.Fatalf("error = %v, want kind %d", err, tc.want)
			}
		})
	}
}

// The system follows a link that a separator comes after, and joining paths
// removes that separator. The check must look at what the launch would start.
func TestLaunchChecksTheDirectoryItStartsFrom(t *testing.T) {
	bundle := installBundle(t, fixtureRelease, "", []byte("program"))
	moved := bundle.Dir + "-moved"
	must(t, os.Rename(bundle.Dir, moved))
	must(t, os.Symlink(moved, bundle.Dir))
	bundle.Dir += string(filepath.Separator)
	launch, err := newLaunch(fixtureHost(nil), fixtureWorker(), bundle, "fixture-operation")
	if err != nil {
		t.Fatal(err)
	}
	if err := launch.verify(); !errors.Is(err, ErrFilesDiffer) {
		t.Fatalf("verify = %v, want %v", err, ErrFilesDiffer)
	}
}

func TestLaunchWithoutAFileCheckIsRefused(t *testing.T) {
	owner := supervisor{maxWorkers: 1}
	launch := makeWorkerLaunch(t, "worker-test-exit")
	launch.verify = nil
	transport := &launchCounter{Transport: fixtureTransport}
	_, err := owner.start(t.Context(), 0, transport, launch)
	var failure *Failure
	if !errors.As(err, &failure) || failure.Kind != FailureHost || transport.launches != 0 {
		t.Fatalf("error = %v, launches = %d", err, transport.launches)
	}
}
