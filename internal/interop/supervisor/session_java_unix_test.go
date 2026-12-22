// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo)

package supervisor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gopmgr/internal/interop/contract"
	v1 "gopmgr/internal/interop/contract/interopv1"
	"gopmgr/internal/interop/ipc"
)

// javaFixture returns the Java executable and test classpath, or skips.
func javaFixture(t *testing.T) (java, classpath string) {
	t.Helper()
	java = os.Getenv("GOPMGR_INTEROP_JAVA")
	classpath = os.Getenv("GOPMGR_INTEROP_JAVA_CLASSPATH")
	if java == "" && classpath == "" {
		t.Skip("run scripts/check-interop-java.sh --unix-session for the Java subprocess")
	}
	if !filepath.IsAbs(java) || classpath == "" {
		t.Fatal("Java fixture requires an absolute Java executable and its test classpath")
	}
	for _, entry := range filepath.SplitList(classpath) {
		if !filepath.IsAbs(entry) {
			t.Fatal("Java fixture classpath must use absolute entries")
		}
	}
	return java, classpath
}

// The real launcher runs but cannot create a Java VM, so it exits by itself
// before it can read the bootstrap or connect.
func TestUnixJavaWorkerReportsBrokenRuntime(t *testing.T) {
	java, classpath := javaFixture(t)
	owner := supervisor{maxWorkers: 1, limits: fixtureLimits}
	launch := makeWorkerLaunch(t, "java-fixture")
	launch.path = java
	launch.argv = []string{java, "-XX:NoSuchGoPMgrOption", "-cp", classpath, "org.gopmgr.interop.bootstrap.UnixSessionFixture", "ready"}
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
	next, err := owner.reserve("fixture")
	if err != nil {
		t.Fatalf("later launch refused: %v", err)
	}
	next.finish(false)
}

func TestUnixJavaWorkerSession(t *testing.T) {
	java, classpath := javaFixture(t)
	for _, tc := range []struct {
		name      string
		exitCode  int
		continues bool
	}{
		{"ready", 0, true},
		{"incompatible", 31, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := supervisor{maxWorkers: 1, limits: fixtureLimits}
			launch := makeWorkerLaunch(t, "java-fixture")
			launch.path = java
			launch.argv = []string{java, "-cp", classpath, "org.gopmgr.interop.bootstrap.UnixSessionFixture", tc.name}
			run, err := owner.start(t.Context(), 0, ipc.UnixTransport{}, launch)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = run.shutdown() })
			ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
			defer cancel()
			continued := false
			deadline := time.Now().Add(8 * time.Second)
			continueSession := func(stream contract.SessionStream) error {
				continued = true
				if err := stream.Send(&v1.HostCommand{JobId: "fixture-job", Sequence: 2,
					Command: &v1.HostCommand_Execute{Execute: &v1.ExecuteCommand{CapabilityId: "fixture-capability"}},
				}); err != nil {
					return err
				}
				ack, err := stream.Recv()
				if err != nil {
					return err
				}
				if ack.GetJobId() != "fixture-job" || ack.GetSequence() != 3 ||
					ack.GetHealth().GetState() != v1.WorkerState_WORKER_STATE_DRAINING {
					return errors.New("Java fixture did not acknowledge the command")
				}
				result, err := stream.Recv()
				if err != nil {
					return err
				}
				if result.GetSequence() != 4 || result.GetCompleted() == nil {
					return errors.New("Java fixture did not send completion")
				}
				return nil
			}
			if tc.continues {
				err = run.serveNegotiatedSession(ctx, deadline, sessionOffer{
					recordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 2},
					jobID:         "fixture-job",
					limits:        &v1.SessionLimits{MaxMessageBytes: 4096},
				}, continueSession)
			} else {
				// The Java verifier must independently reject a host that
				// ignores negotiation and sends an unsupported version.
				err = run.serveSession(ctx, deadline, "fixture-job", func(*v1.WorkerHello) (*v1.HostHello, error) {
					return &v1.HostHello{
						Protocol: &v1.ProtocolVersion{Major: 1, Minor: 3}, RecordSchemaVersion: 1,
					}, nil
				}, continueSession)
			}
			if run.state == nil || run.state.ExitCode() != tc.exitCode || run.escalated {
				t.Fatalf("Java worker exit = %v, want status %d without escalation (session error: %v)", run.state, tc.exitCode, err)
			}
			if continued != tc.continues || (err == nil) != tc.continues {
				t.Fatalf("Java session outcome: continued=%t error=%v", continued, err)
			}
		})
	}
}
