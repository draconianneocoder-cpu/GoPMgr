// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"gopmgr/internal/interop/contract"
)

const (
	fixtureMemoryHeld   = 256 << 20
	fixtureMemoryBudget = 400 << 20
)

var fixtureMemory [][]byte

// holdFixtureMemory writes to every page, so that the memory is really used.
func holdFixtureMemory(size int) {
	block := make([]byte, size)
	for i := 0; i < len(block); i += 4096 {
		block[i] = byte(i>>12) | 1
	}
	fixtureMemory = append(fixtureMemory, block)
}

// The figure must cover what the worker started as well as the worker.
func TestMemoryUseCoversEveryProcess(t *testing.T) {
	measure := func(t *testing.T, role string) int64 {
		used, err := startReadyFixture(t, role).memoryUse()
		if err != nil {
			t.Fatal(err)
		}
		return used
	}
	idle := measure(t, "worker-test-descendant")
	t.Logf("an idle fixture uses %d MiB", idle>>20)
	if idle <= 0 || idle >= fixtureMemoryBudget {
		t.Fatalf("idle fixture uses %d bytes, too much for the budgets of these tests", idle)
	}
	for _, role := range []string{"worker-test-memory", "worker-test-memory-leader"} {
		used := measure(t, role)
		if used < fixtureMemoryHeld || used > 6*fixtureMemoryHeld {
			t.Errorf("%s uses %d bytes, want at least the %d that it holds", role, used, fixtureMemoryHeld)
		}
	}
}

func TestWorkerOverMemoryLimitIsEndedAlone(t *testing.T) {
	limits := workerLimits{memory: fixtureMemoryBudget, scratch: fixtureLimits.scratch}
	owner := supervisor{maxWorkers: 2, limits: limits}
	greedy := startFixture(t, &owner, "worker-test-grpc-ends-overuse")
	modest := startFixture(t, &owner, "worker-test-grpc-ends-completed")
	err := serveFixtureJob(t.Context(), modest, func(stream contract.SessionStream) error {
		requireFailure(t, serveFixtureJob(t.Context(), greedy, readUntilEnd),
			Failure{Kind: FailureLimit, Resource: ResourceMemory, ExitCode: -1})
		_, err := stream.Recv()
		return err
	})
	if err != nil {
		t.Fatalf("worker within its budget: %v", err)
	}
}

// Healthy scratch must not hide that the memory cannot be measured.
func TestUnmeasurableMemoryEndsWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		owner := supervisor{maxWorkers: 1, limits: fixtureLimits}
		run, err := owner.reserve("fixture")
		if err != nil {
			t.Fatal(err)
		}
		run.endpoint = &observedEndpoint{}
		run.scratch = t.TempDir()
		refused := errors.New("fixture refusal")
		process := &controlledProcess{exit: make(chan error, 1), reapPermit: make(chan struct{}, 1), memoryErr: refused}
		process.reapPermit <- struct{}{}
		go run.own(process, false)
		select {
		case <-run.stop:
		case <-time.After(time.Minute):
			t.Error("worker kept running although its memory could not be measured")
			run.requestShutdown()
		}
		process.exit <- nil
		<-run.done
		if !errors.Is(run.err, errWorkerUnmeasured) || !errors.Is(run.err, refused) {
			t.Fatalf("worker ended with %v, want the measurement failure", run.err)
		}
	})
}

// A worker can pass its limit and fail over that before the host looks again.
func TestWorkerThatLeftOverItsMemoryLimitReportsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		owner := supervisor{maxWorkers: 1, limits: fixtureLimits}
		run, err := owner.reserve("fixture")
		if err != nil {
			t.Fatal(err)
		}
		run.endpoint = &observedEndpoint{}
		run.scratch = t.TempDir()
		process := &controlledProcess{exit: make(chan error, 1), reapPermit: make(chan struct{}, 1)}
		process.reapPermit <- struct{}{}
		go run.own(process, false)
		synctest.Wait()
		process.memory.Store(fixtureLimits.memory + 1)
		process.exit <- nil
		<-run.done
		failure := run.sessionFailure(errors.New("fixture"), &jobStream{blame: blameWorkerLeft})
		if failure.Kind != FailureLimit || failure.Resource != ResourceMemory {
			t.Errorf("worker that left over its limit = kind %d, resource %d", failure.Kind, failure.Resource)
		}
		// What the worker said about its job still comes first.
		failure = run.sessionFailure(errors.New("fixture"), &jobStream{jobFailed: true})
		if failure.Kind != FailureJob {
			t.Errorf("job that failed by itself = kind %d", failure.Kind)
		}
	})
}
