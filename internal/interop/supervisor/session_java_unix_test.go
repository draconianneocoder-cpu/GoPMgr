// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo)

package supervisor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"gopmgr/internal/interop/contract"
	v1 "gopmgr/internal/interop/contract/interopv1"
	"gopmgr/internal/interop/ipc"
)

const (
	javaFixtureHeap = 32 << 20
	// The fixture prints this and puts it in a file and in an exception.
	javaFixtureNote = "Task note: pay invoice 4711"
)

// javaLaunch prepares the Java fixture as a release would: from a directory
// with its own runtime and jars, whose files are checked at each start.
func javaLaunch(t *testing.T, mode string, options ...string) workerLaunch {
	t.Helper()
	dir := os.Getenv("GOPMGR_INTEROP_JAVA_BUNDLE")
	if dir == "" {
		t.Skip("run scripts/check-interop-java.sh --unix-session for the Java subprocess")
	}
	bundle := Bundle{Release: fixtureRelease, Dir: dir, Program: "runtime/bin/java", Files: map[string]File{}}
	var jars []string
	root := os.DirFS(dir)
	if err := fs.WalkDir(root, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := fs.ReadFile(root, name)
		bundle.Files[name] = File{Size: int64(len(content)), SHA256: sha256.Sum256(content)}
		if path.Dir(name) == "lib" {
			jars = append(jars, name)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	arguments, err := bundle.JavaArguments(javaFixtureHeap, "org.gopmgr.interop.bootstrap.UnixSessionFixture", jars...)
	if err != nil {
		t.Fatal(err)
	}
	bundle.Arguments = slices.Concat(options, arguments, []string{mode})
	launch, err := newLaunch(fixtureHost(nil), fixtureWorker(), bundle, "fixture-operation")
	if err != nil {
		t.Fatal(err)
	}
	return launch
}

// The real launcher runs but cannot create a Java VM, so it exits by itself
// before it can read the bootstrap or connect.
func TestUnixJavaWorkerReportsBrokenRuntime(t *testing.T) {
	owner := supervisor{maxWorkers: 1, limits: fixtureLimits}
	launch := javaLaunch(t, "ready", "-XX:NoSuchGoPMgrOption")
	continued := false
	run, err := owner.start(t.Context(), 0, ipc.UnixTransport{}, launch)
	if err == nil {
		t.Cleanup(func() { _ = run.shutdown() })
		err = run.serveNegotiatedSession(t.Context(), time.Now().Add(8*time.Second), sessionOffer{
			recordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1},
			jobID:         "fixture-job",
		}, func(contract.SessionStream) error {
			continued = true
			return nil
		})
		if run.state == nil || run.state.ExitCode() != 1 || run.escalated {
			t.Fatalf("Java launcher exit = %v, escalated=%t, want its own status 1", run.state, run.escalated)
		}
	}
	// The launcher can also exit while start is still writing the bootstrap.
	var failure workerStartupFailure
	if !errors.As(err, &failure) || failure == workerHandshakeExpired || continued {
		t.Fatalf("broken Java runtime: failure=%q continued=%t error=%v", failure, continued, err)
	}
	next, err := owner.reserve(launch.pluginID)
	if err != nil {
		t.Fatalf("later launch refused: %v", err)
	}
	next.finish(false)
}

// The Java verifier must independently reject a host that ignores negotiation
// and sends an unsupported version.
func TestUnixJavaWorkerRefusesAnUnsupportedVersion(t *testing.T) {
	owner := supervisor{maxWorkers: 1, limits: fixtureLimits}
	run, err := owner.start(t.Context(), 0, ipc.UnixTransport{}, javaLaunch(t, "incompatible"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = run.shutdown() })
	continued := false
	err = run.serveSession(t.Context(), time.Now().Add(8*time.Second), "fixture-job", func(*v1.WorkerHello) (*v1.HostHello, error) {
		return &v1.HostHello{
			Protocol: &v1.ProtocolVersion{Major: 1, Minor: 3}, RecordSchemaVersion: 1,
		}, nil
	}, func(contract.SessionStream) error {
		continued = true
		return nil
	})
	if run.state == nil || run.state.ExitCode() != 31 || run.escalated {
		t.Fatalf("Java worker exit = %v, want status 31 without escalation (session error: %v)", run.state, err)
	}
	if continued || err == nil {
		t.Fatalf("Java session outcome: continued=%t error=%v", continued, err)
	}
}

// A Java worker's arguments decide how the host sees each of these endings.
// In all of them the worker has printed text from the user's project (TPT-021).
func TestUnixJavaWorkerOutcomes(t *testing.T) {
	const noFailure = FailureKind(255)
	sendSource := func(stream contract.SessionStream) error {
		return stream.Send(&v1.HostCommand{JobId: "fixture-job", Sequence: 3,
			Command: &v1.HostCommand_Source{Source: &v1.SourceBlock{Last: true}}})
	}
	for _, tc := range []struct {
		name, capability string
		act              func(stream contract.SessionStream, pid int, cancel context.CancelFunc) error
		want             FailureKind
		exitCode         int
	}{
		{"completes", "fixture-capability", func(stream contract.SessionStream, pid int, _ context.CancelFunc) error {
			return errors.Join(refusesToAttach(pid), sendSource(stream))
		}, noFailure, 0},
		{"out of memory", "fixture-out-of-memory", func(stream contract.SessionStream, _ int, _ context.CancelFunc) error {
			return sendSource(stream)
		}, FailureExit, 3},
		{"uncaught exception", "fixture-exception", func(stream contract.SessionStream, _ int, _ context.CancelFunc) error {
			return sendSource(stream)
		}, FailureExit, 1},
		// A runtime that aborts leaves a core file and has no exit code.
		{"crash of the runtime", "fixture-capability", func(_ contract.SessionStream, pid int, _ context.CancelFunc) error {
			return syscall.Kill(pid, syscall.SIGSEGV)
		}, FailureExit, 1},
		{"caller cancels", "fixture-capability", func(_ contract.SessionStream, _ int, cancel context.CancelFunc) error {
			cancel()
			return nil
		}, FailureCanceled, 21},
		{"cancel command", "fixture-capability", func(stream contract.SessionStream, _ int, _ context.CancelFunc) error {
			return stream.Send(&v1.HostCommand{JobId: "fixture-job", Sequence: 3,
				Command: &v1.HostCommand_Cancel{Cancel: &v1.CancelCommand{Reason: v1.CancelReason_CANCEL_REASON_REQUESTED}}})
		}, FailureCanceled, 21},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logged bytes.Buffer
			previous := log.Writer()
			log.SetOutput(&logged)
			t.Cleanup(func() { log.SetOutput(previous) })

			// Low enough that a worker without its heap limit reaches this first.
			owner := supervisor{maxWorkers: 1, limits: workerLimits{memory: 1 << 30, scratch: fixtureLimits.scratch}}
			run, err := owner.start(t.Context(), 0, ipc.UnixTransport{}, javaLaunch(t, "ready"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = run.shutdown() })
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			var checks error
			err = run.serveNegotiatedSession(ctx, time.Now().Add(8*time.Second), sessionOffer{
				recordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 2},
				jobID:         "fixture-job",
				limits:        &v1.SessionLimits{MaxMessageBytes: 4096},
			}, func(stream contract.SessionStream) error {
				pid, err := startJavaJob(stream, tc.capability, run.scratch)
				if err != nil {
					checks = err
					return err
				}
				if checks = errors.Join(staysInScratch(pid), tc.act(stream, pid, cancel)); checks != nil {
					return checks
				}
				result, err := stream.Recv()
				if err != nil {
					return err
				}
				if result.GetSequence() != 4 || result.GetCompleted() == nil {
					checks = errors.New("Java fixture did not send completion")
				}
				return checks
			})
			if checks != nil {
				t.Fatal(checks)
			}
			if run.state == nil || run.state.ExitCode() != tc.exitCode || run.escalated {
				t.Errorf("Java worker exit = %v, escalated=%t, want status %d by itself (session error: %v)",
					run.state, run.escalated, tc.exitCode, err)
			}
			var failure *Failure
			if tc.want == noFailure {
				if err != nil {
					t.Errorf("job failed: %v", err)
				}
			} else if !errors.As(err, &failure) || failure.Kind != tc.want {
				t.Errorf("error = %v, want kind %d", err, tc.want)
			}
			if failure != nil && failure.Kind == FailureExit && failure.ExitCode != tc.exitCode {
				t.Errorf("reported exit code = %d, want %d", failure.ExitCode, tc.exitCode)
			}

			if least := uint64(len(javaFixtureNote)); run.stdout.withinWindow < least || run.stderr.withinWindow < least {
				t.Errorf("worker output = %+v, %+v; the note was not printed", run.stdout, run.stderr)
			}
			if err != nil && strings.Contains(err.Error(), javaFixtureNote) {
				t.Errorf("error contains the worker's text: %v", err)
			}
			if strings.Contains(logged.String(), javaFixtureNote) {
				t.Errorf("log contains the worker's text: %s", logged.String())
			}
			if _, err := os.Lstat(run.scratch); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("worker's directory after the job: %v, want none", err)
			}
		})
	}
}

// startJavaJob starts a job and returns the process ID that the worker put in
// the name of a temporary file.
func startJavaJob(stream contract.SessionStream, capability, scratch string) (int, error) {
	if err := stream.Send(&v1.HostCommand{JobId: "fixture-job", Sequence: 2,
		Command: &v1.HostCommand_Execute{Execute: &v1.ExecuteCommand{CapabilityId: capability}},
	}); err != nil {
		return 0, err
	}
	ack, err := stream.Recv()
	if err != nil {
		return 0, err
	}
	if ack.GetJobId() != "fixture-job" || ack.GetSequence() != 3 ||
		ack.GetHealth().GetState() != v1.WorkerState_WORKER_STATE_DRAINING {
		return 0, errors.New("Java fixture did not acknowledge the command")
	}
	found, err := filepath.Glob(filepath.Join(scratch, "pid-*"))
	if err != nil || len(found) != 1 {
		return 0, errors.Join(errors.New("Java fixture's temporary file is not in its scratch directory"), err)
	}
	return strconv.Atoi(strings.Split(filepath.Base(found[0]), "-")[1])
}

// staysInScratch looks for the performance file that Java by default keeps in
// the system's temporary directory while it runs.
func staysInScratch(pid int) error {
	for _, dir := range []string{"/tmp", os.TempDir()} {
		found, err := filepath.Glob(filepath.Join(dir, "hsperfdata_*", strconv.Itoa(pid)))
		if err != nil || len(found) != 0 {
			return errors.Join(errors.New("Java worker has a file outside its scratch directory"), err)
		}
	}
	return nil
}

// refusesToAttach uses the tool with which any program of the same user could
// load code into a Java runtime.
func refusesToAttach(pid int) error {
	output, err := exec.Command("jcmd", "-J-Dsun.tools.attach.attachTimeout=1000", strconv.Itoa(pid), "VM.version").CombinedOutput()
	var refused *exec.ExitError
	if !errors.As(err, &refused) || !bytes.Contains(output, []byte("AttachNotSupportedException")) {
		return errors.Join(errors.New("Java worker let a tool attach, or the tool did not run: "+string(output)), err)
	}
	return nil
}
