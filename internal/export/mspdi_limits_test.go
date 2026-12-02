// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package export

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// mspdiWith builds a file with the given numbers of tasks, links (all on
// the first task), resources and assignments, in Microsoft Project's
// default namespace.
func mspdiWith(tasks, links, resources, assignments int) []byte {
	var b strings.Builder
	b.WriteString(`<Project xmlns="http://schemas.microsoft.com/project"><Tasks>`)
	for i := 1; i <= tasks; i++ {
		fmt.Fprintf(&b, "<Task><UID>%d</UID><Name>T%d</Name><Duration>PT8H0M0S</Duration>", i, i)
		if i == 1 {
			for j := 0; j < links; j++ {
				b.WriteString("<PredecessorLink><PredecessorUID>2</PredecessorUID></PredecessorLink>")
			}
		}
		b.WriteString("</Task>")
	}
	b.WriteString("</Tasks><Resources>")
	for i := 1; i <= resources; i++ {
		fmt.Fprintf(&b, "<Resource><UID>%d</UID><Name>R%d</Name></Resource>", i, i)
	}
	b.WriteString("</Resources><Assignments>")
	for i := 1; i <= assignments; i++ {
		b.WriteString("<Assignment><TaskUID>1</TaskUID><ResourceUID>1</ResourceUID><Units>1</Units></Assignment>")
	}
	b.WriteString("</Assignments></Project>")
	return []byte(b.String())
}

var allOptions = MSPDIImportOptions{IncludeDependencies: true, IncludeProgress: true, IncludeAssignments: true, IncludeConstraints: true, IncludeLevelingDelay: true}

func TestFromMSPDIRefusesMoreElementsThanTheLimit(t *testing.T) {
	limits := MSPDILimits{Tasks: 10}
	for _, tc := range []struct {
		name                    string
		tasks, links, res, asgs int
		element                 string
		count, limit            int
	}{
		{"tasks", 11, 0, 1, 0, "tasks", 11, 10},
		{"assignments", 2, 0, 1, 21, "assignments", 21, 20},
		{"resources", 2, 0, 11, 0, "resources", 11, 10},
		{"links", 2, 41, 1, 0, "predecessor links", 41, 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := FromMSPDIWithOptions(mspdiWith(tc.tasks, tc.links, tc.res, tc.asgs), allOptions, limits)
			var tooLarge *ImportTooLargeError
			if !errors.As(err, &tooLarge) {
				t.Fatalf("err = %v, want ImportTooLargeError", err)
			}
			if tooLarge.Element != tc.element || tooLarge.Count != tc.count || tooLarge.Limit != tc.limit {
				t.Errorf("refusal = %+v, want %s %d over %d", *tooLarge, tc.element, tc.count, tc.limit)
			}
			if len(p.Tasks) != 0 {
				t.Errorf("a refused import returned %d tasks", len(p.Tasks))
			}
		})
	}
}

func TestFromMSPDIAcceptsExactlyTheLimit(t *testing.T) {
	p, err := FromMSPDIWithOptions(mspdiWith(10, 40, 10, 20), allOptions, MSPDILimits{Tasks: 10})
	if err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	if len(p.Tasks) != 10 {
		t.Errorf("imported %d tasks, want 10", len(p.Tasks))
	}
}

func TestMSPDILimitsDefault(t *testing.T) {
	if got := (MSPDILimits{}).TaskLimit(); got != 100_000 {
		t.Errorf("zero limits = %d, want the 100,000 default", got)
	}
	if got := (MSPDILimits{Tasks: MaxMSPDITaskLimit + 1}).TaskLimit(); got != 2_500_000 {
		t.Errorf("a limit above the ceiling = %d, want 2,500,000", got)
	}
	c := countMSPDI(mspdiWith(DefaultMSPDITaskLimit+1, 0, 0, 0))
	var tooLarge *ImportTooLargeError
	if err := (MSPDILimits{}).check(c); !errors.As(err, &tooLarge) || tooLarge.Count != 100_001 {
		t.Errorf("default limit with 100,001 tasks: %v", err)
	}
}

// The count must never be below what the parse decodes, or the limit
// could be passed; it may be above (elements Unmarshal does not reach).
func TestCountMSPDICountsAtLeastWhatTheParseDecodes(t *testing.T) {
	for _, doc := range [][]byte{
		[]byte(sampleMSPDI),
		mspdiWith(5, 3, 2, 4),
		// Elements outside the paths Unmarshal reads are counted too.
		[]byte(`<Project><Extra><Tasks><Task/></Tasks></Extra><Tasks><Task><UID>1</UID></Task></Tasks></Project>`),
	} {
		assertCountCoversParse(t, doc)
	}
}

func assertCountCoversParse(t *testing.T, data []byte) {
	t.Helper()
	raw, err := decodeMSPDI(data)
	if err != nil {
		return
	}
	links := 0
	for _, task := range raw.Tasks {
		links += len(task.Predecessors)
	}
	c := countMSPDI(data)
	if c.tasks < len(raw.Tasks) || c.links < links || c.resources < len(raw.Resources) || c.assignments < len(raw.Assignments) {
		t.Fatalf("count %+v is below the decoded tasks %d, links %d, resources %d, assignments %d",
			c, len(raw.Tasks), links, len(raw.Resources), len(raw.Assignments))
	}
}
