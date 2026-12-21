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

	v1 "gopmgr/internal/interop/contract/interopv1"
	"gopmgr/internal/interop/ipc"
)

func TestUnixJavaWorkerSession(t *testing.T) {
	java := os.Getenv("GOPMGR_INTEROP_JAVA")
	classpath := os.Getenv("GOPMGR_INTEROP_JAVA_CLASSPATH")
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

	for _, tc := range []struct {
		name      string
		minor     uint32
		exitCode  int
		continues bool
	}{
		{"ready", 1, 0, true},
		{"incompatible", 3, 31, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var owner supervisor
			launch := makeWorkerLaunch(t, "java-fixture")
			launch.path = java
			launch.argv = []string{java, "-cp", classpath, "org.gopmgr.interop.bootstrap.UnixSessionFixture", tc.name}
			run, err := owner.start(ipc.UnixTransport{}, launch)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = run.shutdown() })
			ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
			defer cancel()
			selected, continued := false, false
			err = run.serveSession(ctx, time.Now().Add(8*time.Second),
				func(hello *v1.WorkerHello) (*v1.HostCommand, error) {
					if hello.GetMinimumProtocol().GetMajor() != 1 || hello.GetMaximumProtocol().GetMinor() != 2 ||
						hello.GetRecordSchemas().GetMinimum() != 1 || hello.GetRecordSchemas().GetMaximum() != 1 {
						return nil, errors.New("unexpected Java fixture offer")
					}
					selected = true
					return &v1.HostCommand{Sequence: 1, Command: &v1.HostCommand_Hello{Hello: &v1.HostHello{
						Protocol: &v1.ProtocolVersion{Major: 1, Minor: tc.minor}, RecordSchemaVersion: 1,
					}}}, nil
				},
				func(stream v1.WorkerSession_ConnectServer) error {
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
					return nil
				})
			if run.state == nil || run.state.ExitCode() != tc.exitCode || run.escalated {
				t.Fatalf("Java worker exit = %v, want status %d without escalation (session error: %v)", run.state, tc.exitCode, err)
			}
			if !selected || continued != tc.continues || (err == nil) != tc.continues {
				t.Fatalf("Java session outcome: selected=%t continued=%t error=%v", selected, continued, err)
			}
		})
	}
}
