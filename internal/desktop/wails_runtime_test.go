// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"errors"
	"testing"

	"gopmgr/internal/desktop/runtimehost"
)

func TestMessageDialogLeaseSurvivesAsynchronousShow(t *testing.T) {
	t.Parallel()
	r := newWailsRuntime()
	var dismiss func()
	if err := r.withDismissibleUI(func(done func()) { dismiss = done }); err != nil {
		t.Fatal(err)
	}
	if !r.life.UIBusy() || !errors.Is(r.life.ReserveQuit(), runtimehost.ErrUIBusy) {
		t.Fatal("Show return released the active dialog")
	}
	if r.life.Context().Err() != nil {
		t.Fatal("busy quit canceled the usable session")
	}
	dismiss()
	dismiss() // Default/cancel notification must not release another dialog.
	if r.life.UIBusy() {
		t.Fatal("dismissal did not release native UI")
	}
	if err := r.life.ReserveQuit(); err != nil {
		t.Fatal(err)
	}
	if err := r.life.BeginShutdown(nil); err != nil {
		t.Fatal(err)
	}
	if err := r.life.FinishAfterRun(); err != nil {
		t.Fatal(err)
	}
}

// On macOS each About request made while the dialog was open queued one more
// copy of it, shown after the first was closed.
func TestAboutOpensOnceAtATime(t *testing.T) {
	t.Parallel()
	r := newWailsRuntime()
	var dismiss []func()
	show := func(done func()) { dismiss = append(dismiss, done) }
	request := func(want int) {
		t.Helper()
		if err := r.withAboutUI(show); err != nil {
			t.Fatal(err)
		}
		if len(dismiss) != want {
			t.Fatalf("shown %d times, want %d", len(dismiss), want)
		}
	}
	request(1)
	request(1)
	dismiss[0]()
	if r.life.UIBusy() {
		t.Fatal("the ignored request still holds native UI")
	}
	request(2)
	dismiss[0]() // A repeated notification must not admit a second dialog.
	request(2)
	dismiss[1]()

	func() {
		defer func() { _ = recover() }()
		_ = r.withAboutUI(func(func()) { panic("launch failure") })
	}()
	request(3)
}

func TestMessageDialogLaunchPanicReleasesLease(t *testing.T) {
	t.Parallel()
	r := newWailsRuntime()
	func() {
		defer func() {
			if recover() != "launch failure" {
				t.Error("launch panic was suppressed")
			}
		}()
		_ = r.withDismissibleUI(func(func()) { panic("launch failure") })
	}()
	if r.life.UIBusy() {
		t.Fatal("failed dialog launch leaked native UI")
	}
}

// Windows reports a cancelled file dialog as an error; the other systems
// return no path. The app treats no path as a cancel.
func TestDialogChoiceTreatsAWindowsCancelAsNoPath(t *testing.T) {
	t.Parallel()
	failed := errors.New("open C:\\plans: cancelled by user policy")
	for name, tc := range map[string]struct {
		path    string
		err     error
		want    string
		wantErr error
	}{
		"chosen":          {path: "plan.xml", want: "plan.xml"},
		"cancelled":       {},
		"Windows cancel":  {err: errors.New("cancelled by user")},
		"another failure": {err: failed, wantErr: failed},
	} {
		if got, err := dialogChoice(tc.path, tc.err); got != tc.want || !errors.Is(err, tc.wantErr) {
			t.Errorf("%s: dialogChoice = %q, %v; want %q, %v", name, got, err, tc.want, tc.wantErr)
		}
	}
}
