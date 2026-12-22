// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"context"
	"errors"
	"testing"
	"time"

	"gopmgr/internal/interop/contract"
	v1 "gopmgr/internal/interop/contract/interopv1"
	"gopmgr/internal/interop/ipc"
)

// launchCounter counts launches, each of which opens one endpoint, and can
// refuse the first of them after running onRefuse.
type launchCounter struct {
	ipc.Transport
	onRefuse func() // Nil if no launch is refused.
	launches int
}

func (c *launchCounter) Listen() (ipc.Endpoint, error) {
	c.launches++
	if c.onRefuse != nil && c.launches == 1 {
		c.onRefuse()
		return nil, errors.New("fixture endpoint failure")
	}
	return c.Transport.Listen()
}

func TestRunJobRetriesOnlyAFailedStart(t *testing.T) {
	const noFailure = FailureKind(255)
	for _, tc := range []struct {
		name, role     string
		onRefuse       func(*supervisor, context.CancelFunc)
		schema         uint32
		timeout        time.Duration
		want           FailureKind
		launches, jobs int
		full, canceled bool
	}{
		{name: "second start works", role: "worker-test-grpc-ends-completed", onRefuse: func(*supervisor, context.CancelFunc) {},
			want: noFailure, launches: 2, jobs: 1},
		// With room for one worker, the retry also needs the first one gone.
		{name: "never starts", role: "worker-test-exit-after-bootstrap", want: FailureStart, launches: 2},
		{name: "crash after READY", role: "worker-test-grpc-ends-crash", want: FailureExit, launches: 1, jobs: 1},
		{name: "incompatible", role: "worker-test-grpc-ends-completed", schema: 2,
			want: FailureIncompatible, launches: 1},
		{name: "canceled during a failed launch", role: "worker-test-grpc-ends-completed",
			onRefuse: func(_ *supervisor, cancel context.CancelFunc) { cancel() },
			want:     FailureCanceled, launches: 1},
		{name: "slot taken before the retry", role: "worker-test-grpc-ends-completed",
			onRefuse: func(owner *supervisor, _ context.CancelFunc) {
				owner.mu.Lock()
				defer owner.mu.Unlock()
				owner.maxWorkers = 0
			},
			want: FailureStart, launches: 1},
		{name: "no slot", role: "worker-test-grpc-ends-completed", full: true, want: FailureBusy},
		{name: "canceled while waiting", role: "worker-test-grpc-ends-completed", full: true, canceled: true,
			want: FailureCanceled},
		{name: "caller deadline before READY", role: "worker-test-exit", timeout: time.Nanosecond,
			want: FailureStart, launches: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := supervisor{maxWorkers: 1, limits: fixtureLimits}
			transport := &launchCounter{Transport: fixtureTransport}
			if tc.timeout == 0 {
				tc.timeout = 10 * time.Second
			}
			ctx, cancel := context.WithTimeout(t.Context(), tc.timeout)
			defer cancel()
			if tc.full {
				if _, err := owner.reserve("holder"); err != nil {
					t.Fatal(err)
				}
			}
			if tc.canceled {
				cancel()
			}
			if tc.onRefuse != nil {
				transport.onRefuse = func() { tc.onRefuse(&owner, cancel) }
			}
			schema := max(tc.schema, 1)
			jobs := 0
			err := owner.runJob(ctx, transport, makeWorkerLaunch(t, tc.role), time.Millisecond, 4*time.Second, sessionOffer{
				recordSchemas: &v1.RecordSchemaRange{Minimum: schema, Maximum: schema}, jobID: "fixture-job",
			}, func(stream contract.SessionStream) error {
				jobs++
				if err := stream.Send(&v1.HostCommand{JobId: "fixture-job", Sequence: 2,
					Command: &v1.HostCommand_Execute{Execute: &v1.ExecuteCommand{CapabilityId: "fixture-capability"}},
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
			if transport.launches != tc.launches || jobs != tc.jobs {
				t.Errorf("launches = %d, jobs = %d; want %d, %d", transport.launches, jobs, tc.launches, tc.jobs)
			}
			got := noFailure
			var failure *Failure
			if errors.As(err, &failure) {
				got = failure.Kind
			}
			if got != tc.want || (tc.want == noFailure && err != nil) {
				t.Fatalf("result = kind %d, %v; want kind %d", got, err, tc.want)
			}
		})
	}
}
