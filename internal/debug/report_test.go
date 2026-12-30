// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package debug

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"testing"
	"time"
)

func resetRecentReports(t *testing.T) {
	t.Helper()
	recentMu.Lock()
	recentReports = recentReports[:0]
	recentMu.Unlock()
}

func TestWrapPopulatesReportAndLogsOnlyNonNilErrors(t *testing.T) {
	var buf strings.Builder
	saved := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(saved) })

	before := time.Now().UTC().Add(-time.Second)
	r := Wrap(errors.New("disk full"), "SNAPSHOT_FAILED")
	after := time.Now().UTC().Add(time.Second)

	if r.Context != "SNAPSHOT_FAILED" || r.Cause != "disk full" || r.Message != "[SNAPSHOT_FAILED] disk full" {
		t.Fatalf("Wrap non-nil = %+v", r)
	}
	if !strings.HasSuffix(r.File, "_test.go") || r.Line <= 0 || r.Stack == "" {
		t.Fatalf("Wrap caller/stack missing: File=%q Line=%d StackLen=%d", r.File, r.Line, len(r.Stack))
	}
	if r.Timestamp.Before(before) || r.Timestamp.After(after) {
		t.Fatalf("Timestamp %v outside [%v, %v]", r.Timestamp, before, after)
	}
	if !strings.Contains(buf.String(), "SNAPSHOT_FAILED") || !strings.Contains(buf.String(), "disk full") {
		t.Fatalf("Wrap non-nil did not log context and cause: %q", buf.String())
	}

	buf.Reset()
	nilReport := Wrap(nil, "PLACEHOLDER")
	if nilReport.Context != "PLACEHOLDER" || nilReport.Message != "PLACEHOLDER" || nilReport.Cause != "" {
		t.Fatalf("Wrap nil = %+v", nilReport)
	}
	if buf.Len() != 0 {
		t.Fatalf("Wrap(nil) emitted unexpected log output: %q", buf.String())
	}
}

func TestToErrorAndReportRoundTrip(t *testing.T) {
	original := Wrap(errors.New("db locked"), "DB_LOCK")
	err := original.ToError()
	if err == nil || err.Error() != original.Message {
		t.Fatalf("ToError() = %v, want message %q", err, original.Message)
	}

	for _, candidate := range []error{err, fmt.Errorf("outer context: %w", err)} {
		got, ok := Report(candidate)
		if !ok || got.Context != original.Context || got.Cause != original.Cause || got.Message != original.Message {
			t.Fatalf("Report(%v) = %+v, %v; want %+v, true", candidate, got, ok, original)
		}
	}

	for _, nonReport := range []error{nil, errors.New("unrelated")} {
		if _, ok := Report(nonReport); ok {
			t.Fatalf("Report(%v) returned ok=true for unwrapped error", nonReport)
		}
	}
}

func TestCaptureRingBufferBoundsOrderAndDefensiveCopy(t *testing.T) {
	resetRecentReports(t)

	if got := Capture(nil); got != nil {
		t.Fatalf("Capture(nil) = %v, want nil", got)
	}
	plain := errors.New("plain error")
	if got := Capture(plain); got != plain { //nolint:errorlint // verifies exact pointer/value passthrough
		t.Fatalf("Capture(plain) = %v, want unchanged plain error", got)
	}
	if reports := RecentReports(); len(reports) != 0 {
		t.Fatalf("RecentReports after nil/plain Capture = %d, want 0", len(reports))
	}

	for i := 0; i < maxRecentReports+1; i++ {
		err := Wrap(errors.New("x"), fmt.Sprintf("CTX_%d", i)).ToError()
		if got := Capture(err); got != err { //nolint:errorlint // verifies exact error value passthrough
			t.Fatalf("Capture(%d) did not return err unchanged", i)
		}
	}

	reports := RecentReports()
	if len(reports) != maxRecentReports {
		t.Fatalf("len(RecentReports) = %d, want %d", len(reports), maxRecentReports)
	}
	for i, r := range reports {
		if want := fmt.Sprintf("CTX_%d", i+1); r.Context != want {
			t.Fatalf("reports[%d].Context = %q, want %q", i, r.Context, want)
		}
	}

	reports[0].Context = "MUTATED"
	if again := RecentReports(); again[0].Context != "CTX_1" {
		t.Fatalf("mutating RecentReports slice leaked into ring buffer: %q", again[0].Context)
	}
}

// Only a run with -race can fail for a missing lock: the buffer ends full either way.
func TestCaptureConcurrentAccessRaceFree(t *testing.T) {
	resetRecentReports(t)

	const goroutines = 50
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func(i int) {
			defer wg.Done()
			Capture(Wrap(errors.New("x"), fmt.Sprintf("CONCURRENT_%d", i)).ToError())
			_ = RecentReports()
		}(i)
	}
	wg.Wait()

	if reports := RecentReports(); len(reports) != maxRecentReports {
		t.Fatalf("after %d concurrent captures, len(RecentReports) = %d, want %d",
			goroutines, len(reports), maxRecentReports)
	}
}
