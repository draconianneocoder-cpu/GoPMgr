// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// Two simulations at once would double the memory one is held to, so the
// second waits for the first instead of being refused.
func TestSimulationsRunOneAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var q simulationQueue
		first, err := q.enter(nil)
		if err != nil {
			t.Fatal(err)
		}
		entered := false
		go func() {
			second, err := q.enter(nil)
			if err != nil {
				t.Errorf("the waiting simulation was refused: %v", err)
				return
			}
			entered = true
			second.leave()
		}()
		synctest.Wait()
		if entered {
			t.Fatal("a second simulation started beside the first")
		}
		first.leave()
		first.leave() // a second call must not free another simulation's turn
		synctest.Wait()
		if !entered {
			t.Fatal("the waiting simulation did not start when the first had ended")
		}
	})
}

// A stop reaches every simulation asked for before it, running or waiting,
// and none asked for after it.
func TestStoppingEndsRunningAndWaitingSimulations(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var q simulationQueue
		running, err := q.enter(nil)
		if err != nil {
			t.Fatal(err)
		}
		waiting := make(chan error, 1)
		go func() {
			_, err := q.enter(nil)
			waiting <- err
		}()
		synctest.Wait()

		reason := errors.New("why")
		q.stop(reason)
		if got := context.Cause(running.ctx); got != reason {
			t.Errorf("running simulation ended with %v, want %v", got, reason)
		}
		if got := <-waiting; got != reason {
			t.Errorf("waiting simulation got %v, want %v", got, reason)
		}
		running.leave()

		next, err := q.enter(nil)
		if err != nil {
			t.Fatalf("a simulation asked for after the stop was refused: %v", err)
		}
		if err := next.ctx.Err(); err != nil {
			t.Errorf("a simulation asked for after the stop is stopped: %v", err)
		}
		next.leave()
	})
}

// Each of these ends the project or the session a simulation is working
// for. The host context is the one closing the window cancels before it
// waits for running calls, so a simulation that ignored it kept the
// application open until it had finished.
func TestSimulationsStopWithTheirProjectSessionAndApplication(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "alice-password", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	acceptNoRecoveryCodes(t, app)
	file, err := app.CreateProject("Simulated", "", "", "")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	host, closeWindow := context.WithCancel(context.Background())
	defer closeWindow()

	for _, tc := range []struct {
		name string
		end  func() error
		want error
	}{
		{"stop", func() error { app.StopSimulations(); return nil }, errSimulationStopped},
		{"another project opens", func() error { _, err := app.OpenProject(file.Path); return err }, errSimulationProjectClosed},
		{"the project closes", app.CloseProject, errSimulationProjectClosed},
		{"sign-out", app.Logout, errSessionChanged},
		{"the window closes", func() error { closeWindow(); return nil }, errSimulationStopped},
	} {
		if app.requireUser() != nil {
			if _, err := app.OpenProject(file.Path); err != nil {
				t.Fatalf("OpenProject: %v", err)
			}
		}
		sim, err := app.simulations.enter(host)
		if err != nil {
			t.Fatalf("%s: enter: %v", tc.name, err)
		}
		if err := tc.end(); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		select {
		case <-sim.ctx.Done():
			if got := context.Cause(sim.ctx); got != tc.want {
				t.Errorf("%s: the simulation ended with %v, want %v", tc.name, got, tc.want)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("%s: the simulation was not stopped", tc.name)
		}
		sim.leave()
	}
}
