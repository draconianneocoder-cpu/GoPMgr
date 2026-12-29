// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"fmt"
	"strings"
	"testing"

	"gopmgr/internal/db"
	"gopmgr/internal/sysmem"
)

// The sizes are what Node 24 gives for
// Buffer.byteLength(JSON.stringify(text)), which is how the window writes the
// texts of a call.
func TestCallTextBytesMatchesTheWindow(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]int{
		"":                               2,
		"abc":                            5,
		"\"\\":                           6,
		"\b\t\n\f\r\x00\x1f":             24,
		"\x7f":                           3,
		"<&>/":                           6,
		"\u2028\u2029":                   8,
		"é漢😀":                            11,
		`{"label":"say \"hi\""}`:         32,
		"{\"label\":\"a\u2028\\u003c\"}": 29,
	} {
		if got := callTextBytes(text); got != want {
			t.Errorf("callTextBytes(%q) = %d, want %d", text, got, want)
		}
	}
}

const mostCallBytes = 64 << 20 // Wails refuses a larger call

func wantTooLarge(t *testing.T, err error, kind heavyKind) {
	t.Helper()
	if err == nil || !strings.HasPrefix(err.Error(), heavyRefusal[kind].outcome+": ") ||
		!strings.Contains(err.Error(), "could not be saved after an edit") {
		t.Fatalf("err = %v, want a refusal because the chart could not be saved", err)
	}
}

// An imported schedule whose editor could never save it (MI-4) is refused
// before anything is stored, the project's start date included.
func TestImportRefusesAChartTooLargeToSave(t *testing.T) {
	app, d, _ := newMonteCarloTestApp(t)
	useMemory(t, sysmem.Info{Total: 1 << 40}, nil)
	proj, err := d.GetProject()
	if err != nil {
		t.Fatal(err)
	}
	proj.StartDate = ""
	if _, err := d.UpsertProject(proj); err != nil {
		t.Fatal(err)
	}
	// Under what one call can carry, but an edit could take it over. A quote
	// takes four bytes: it is escaped once in the chart's JSON, and that is
	// escaped again in the call's.
	name := strings.Repeat(`"`, mostCallBytes/4-100_000)
	_, err = app.importMSPDIFromBytesWithOptions([]byte(`<Project><StartDate>2026-06-01T08:00:00</StartDate><Tasks><Task><UID>1</UID><Name>`+
		name+`</Name><Duration>PT8H0M0S</Duration></Task></Tasks></Project>`), allMSPDIFields, app.captureMSPDIImportTarget())
	wantTooLarge(t, err, heavyScheduleImport)
	if saved, err := storedCharts(d, proj.ID, "cpm"); err != nil || len(saved) != 1 {
		t.Errorf("a refused import left %d charts, want the 1 before it (%v)", len(saved), err)
	}
	if now, err := d.GetProject(); err != nil || now.StartDate != "" {
		t.Errorf("a refused import set the project's start date to %q (%v)", now.StartDate, err)
	}
}

// A histogram names every resource twice, so it can be too large for its
// editor when the schedule it comes from is not.
func TestHistogramTooLargeToSaveIsRefused(t *testing.T) {
	app, d, chart := newMonteCarloTestApp(t)
	useMemory(t, sysmem.Info{Total: 1 << 40}, nil)
	chart.Data = fmt.Sprintf(`{"nodes":[{"id":"a","duration":1,"assignments":[{"resource":"%s","units":1}]}],"edges":[]}`,
		strings.Repeat(`\"`, 8_500_000))
	chart, err := d.SaveChart(chart)
	if err != nil {
		t.Fatal(err)
	}
	_, err = app.GenerateResourceHistogram(chart.ID)
	wantTooLarge(t, err, heavyHistogram)
	if saved, err := storedCharts(d, chart.ProjectID, "bar"); err != nil || len(saved) != 0 {
		t.Errorf("a refused histogram left %d charts (%v)", len(saved), err)
	}
}

// Levelling adds to a chart. It must not take one that its editor can save
// past the size of a call.
func TestLevellingKeepsAChartSmallEnoughToSave(t *testing.T) {
	app, d, chart := newMonteCarloTestApp(t)
	useMemory(t, sysmem.Info{Total: 1 << 40}, nil)
	chart.Data = fmt.Sprintf(`{"nodes":[{"id":"a","label":"%s","duration":2,"assignments":[{"resource":"R","units":1}]},`+
		`{"id":"b","label":"b","duration":2,"assignments":[{"resource":"R","units":1}]}],"edges":[]}`,
		strings.Repeat("x", mostCallBytes-1<<20-300))
	chart, err := d.SaveChart(chart)
	if err != nil {
		t.Fatal(err)
	}
	_, err = app.LevelChartResources(chart.ID, "", false, false)
	wantTooLarge(t, err, heavyLevelling)
	if now, err := d.GetChart(chart.ID); err != nil || now.Version != chart.Version {
		t.Errorf("a refused levelling left version %d after %d (%v)", now.Version, chart.Version, err)
	}
}

// A chart that already could not be saved loses nothing by being levelled, and
// levelling is all that can still change it. The last MiB is kept for edits.
func TestAMadeChartLeavesRoomForAnEdit(t *testing.T) {
	t.Parallel()
	const mib = 1 << 20
	for _, tc := range []struct {
		before, made int
		refused      bool
	}{
		{0, 63 * mib, false},
		{0, 63*mib + 1, true},
		{62 * mib, 63*mib + 1, true},
		{63*mib + 5, 63*mib + 6, true},
		{63*mib + 5, 63*mib + 5, false},
		{64 * mib, 64*mib + 1, true},
		{64*mib + 1, 65 * mib, false},
	} {
		// Three texts, and two quotes around each.
		err := admitMadeChart(heavyLevelling, tc.before, db.Chart{Data: strings.Repeat("x", tc.made-6)})
		if tc.refused {
			wantTooLarge(t, err, heavyLevelling)
		} else if err != nil {
			t.Errorf("%d bytes after %d: %v", tc.made, tc.before, err)
		}
	}
}
