// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == platformRole {
		os.Exit(runPlatformRole())
	}
	switch {
	case slices.Equal(os.Args[1:], []string{"worker-test-noise"}):
		os.Exit(writeWorkerNoise())
	case slices.Equal(os.Args[1:], []string{"worker-test-bootstrap-refused"}):
		os.Exit(rejectFixtureBootstrap(20))
	case slices.Equal(os.Args[1:], []string{"worker-test-bootstrap-expired"}):
		os.Exit(rejectFixtureBootstrap(24))
	case len(os.Args) == 2 && (strings.HasPrefix(os.Args[1], "worker-test-grpc-lifecycle-") || strings.HasPrefix(os.Args[1], "worker-test-grpc-ends-") || strings.HasPrefix(os.Args[1], "worker-test-grpc-flow-")):
		os.Exit(grpcFixtureWorker(os.Args[1]))
	case len(os.Args) == 2 && slices.Contains([]string{"worker-test-grpc-ready", "worker-test-grpc-stall", "worker-test-grpc-no-proof", "worker-test-grpc-half-close", "worker-test-grpc-disjoint",
		"worker-test-grpc-early-gap", "worker-test-grpc-wrong-job", "worker-test-grpc-missing-job", "worker-test-grpc-duplicate", "worker-test-grpc-gap", "worker-test-grpc-bad-host"}, os.Args[1]):
		os.Exit(grpcFixtureWorker(os.Args[1]))
	case slices.Equal(os.Args[1:], []string{"worker-test-grpc-raw"}):
		os.Exit(rawFixtureWorker())
	case slices.Equal(os.Args[1:], []string{"worker-test-scratch-early"}):
		if readFixtureBootstrap() == nil || !fillFixtureScratch() {
			os.Exit(92)
		}
		time.Sleep(30 * time.Second)
		os.Exit(93)
	case slices.Equal(os.Args[1:], []string{"worker-test-memory"}):
		holdFixtureMemory(fixtureMemoryHeld)
		_, _ = os.Stdout.Write([]byte{'R'})
		time.Sleep(30 * time.Second)
		os.Exit(92)
	case slices.Equal(os.Args[1:], []string{"worker-test-memory-leader"}):
		descendant := exec.Command(os.Args[0], "worker-test-memory")
		descendant.Stdout = os.Stdout
		if err := descendant.Start(); err != nil {
			os.Exit(90)
		}
		time.Sleep(30 * time.Second)
		os.Exit(92)
	case slices.Equal(os.Args[1:], []string{"worker-test-memory-growing"}):
		// Slower than the host looks, and far beyond the budget at the end.
		for range 200 {
			holdFixtureMemory(4 << 20)
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(30 * time.Second)
		os.Exit(92)
	case slices.Equal(os.Args[1:], []string{"worker-test-connect"}):
		os.Exit(connectTestWorker())
	case slices.Equal(os.Args[1:], []string{"worker-test-environment"}):
		_, _ = os.Stdout.WriteString(strings.Join(os.Environ(), "\n"))
		os.Exit(0)
	case slices.Equal(os.Args[1:], []string{"worker-test-exit"}):
		os.Exit(37)
	case slices.Equal(os.Args[1:], []string{"worker-test-exit-after-bootstrap"}):
		// Like a Java launcher with a broken runtime: it runs, then fails
		// while the host is waiting for its connection.
		_ = readFixtureBootstrap()
		time.Sleep(300 * time.Millisecond)
		os.Exit(37)
	case slices.Equal(os.Args[1:], []string{"worker-test-exit-20"}):
		os.Exit(20)
	case slices.Equal(os.Args[1:], []string{"worker-test-leader"}):
		// The descendant inherits the containment and the pipe's writer. The
		// leader exits while the descendant is still using the writer.
		descendant := exec.Command(os.Args[0], "worker-test-descendant")
		descendant.Stdout = os.Stdout
		if err := descendant.Start(); err != nil {
			os.Exit(90)
		}
		os.Exit(37)
	case slices.Equal(os.Args[1:], []string{"worker-test-descendant"}):
		if _, err := os.Stdout.Write([]byte{'R'}); err != nil {
			os.Exit(91)
		}
		// Give a broken test a bounded lifetime independently of group kill.
		time.Sleep(30 * time.Second)
		os.Exit(92)
	case filepath.Base(os.Args[0]) == path.Base(fixtureProgram) || (len(os.Args) > 1 && strings.HasPrefix(os.Args[1], "worker-test-")):
		// A worker without a known role must not run the tests: they would
		// start more of it without end.
		os.Exit(95)
	}
	os.Exit(m.Run())
}
