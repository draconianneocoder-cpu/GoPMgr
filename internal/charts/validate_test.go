// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package charts

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// A save must refuse what the editor could not show, and nothing else.
func TestValidateGivesTheErrorOfTheLayout(t *testing.T) {
	for name, tc := range map[string]struct {
		data    string
		refused bool
	}{
		"empty":           {`{}`, false},
		"plain":           {`{"nodes":[{"id":"a","duration":2},{"id":"b","duration":1}],"edges":[{"from":"a","to":"b"}]}`, false},
		"missing end":     {`{"nodes":[{"id":"a"}],"edges":[{"from":"a","to":"x"},{"from":"x","to":"a"}]}`, false},
		"levelled split":  {`{"nodes":[{"id":"a","duration":2,"level_start":"2026-01-05","work_segments":[{"start":0,"end":1},{"start":4,"end":5}]}]}`, false},
		"cycle":           {`{"nodes":[{"id":"a"},{"id":"b"}],"edges":[{"from":"a","to":"b"},{"from":"b","to":"a"}]}`, true},
		"own successor":   {`{"nodes":[{"id":"a"}],"edges":[{"from":"a","to":"a"}]}`, true},
		"cycle of starts": {`{"nodes":[{"id":"a"},{"id":"b"}],"edges":[{"from":"a","to":"b","label":"SS"},{"from":"b","to":"a","label":"SS"}]}`, true},
		"same ID twice":   {`{"nodes":[{"id":"a"},{"id":"a"}]}`, true},
		"too long":        {`{"nodes":[{"id":"a","duration":1e300}]}`, true},
		"too long lag":    {`{"nodes":[{"id":"a"},{"id":"b"}],"edges":[{"from":"a","to":"b","label":"FS+9e99d"}]}`, false},
		"wrong type":      {`{"nodes":[{"id":"a","duration":"long"}]}`, true},
		"not JSON":        {`{"nodes":`, true},
	} {
		for _, kind := range []Kind{KindCPM, KindGantt, KindPERT} {
			t.Run(name+"/"+string(kind), func(t *testing.T) {
				_, want := Layout(kind, tc.data)
				got := Validate(kind, tc.data)
				if fmt.Sprint(got) != fmt.Sprint(want) {
					t.Fatalf("Validate = %v, Layout = %v", got, want)
				}
				if kind == KindCPM && (got != nil) != tc.refused {
					t.Fatalf("Validate = %v, want refused: %v", got, tc.refused)
				}
			})
		}
	}
	if err := Validate("nothing", `{}`); err == nil {
		t.Fatal("an unknown kind was accepted")
	}
}

func bigSchedule(tasks int) string {
	var nodes, edges strings.Builder
	for i := range tasks {
		if i > 0 {
			nodes.WriteString(",")
			fmt.Fprintf(&edges, `,{"from":"task-%d","to":"task-%d"}`, i/2, i)
		}
		fmt.Fprintf(&nodes, `{"id":"task-%d","label":"Install and commission unit %d","duration":3}`, i, i)
	}
	return `{"nodes":[` + nodes.String() + `],"edges":[` + edges.String()[1:] + `]}`
}

// Every save validates the chart, and the layout of a schedule took more memory
// than any other part of a save.
func TestValidateMakesNoLayoutOfASchedule(t *testing.T) {
	data := bigSchedule(20000)
	allocated := func(f func() error) uint64 {
		var start, end runtime.MemStats
		runtime.ReadMemStats(&start)
		if err := f(); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&end)
		return end.TotalAlloc - start.TotalAlloc
	}
	for _, kind := range []Kind{KindCPM, KindGantt} {
		layout := allocated(func() error { _, err := Layout(kind, data); return err })
		check := allocated(func() error { return Validate(kind, data) })
		// It was 55% of the layout's.
		if check > layout*3/4 {
			t.Errorf("%s: validating allocated %d KiB, and the layout %d KiB", kind, check>>10, layout>>10)
		}
	}
}
