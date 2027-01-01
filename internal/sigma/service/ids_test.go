// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import (
	"testing"

	"gopmgr/internal/sigma/domain"
)

// Sigma tool lists gave a new row the ID "<prefix>-<project>-<index>". After a
// user deleted the first of two saved rows and added one, the new row took the
// index, and so the ID, of the row that was left: two rows shared an ID. The
// SIPOC and VoC lists are keyed by ID on screen. A saved list keeps its rows'
// IDs and gives every new row one no other row has.
func TestSaveGivesNewRowsUnusedIDs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		// save stores rows: one already saved under id, then one new row.
		save func(s *ProjectService, id string) error
		// ids returns the stored rows' IDs in order.
		ids func(t *testing.T, s *ProjectService) []string
		// left is the ID the surviving row was given when first saved.
		left string
	}{
		{
			name: "control plan",
			left: "cp-p1-1",
			save: func(s *ProjectService, id string) error {
				return overwriteControlPlan(s, "p1", []domain.ControlPlanItem{{ID: id, Metric: "kept"}, {Metric: "added"}})
			},
			ids: func(t *testing.T, s *ProjectService) []string {
				items, err := s.GetControlPlan("p1")
				mustNot(t, err)
				out := []string{}
				for _, it := range items {
					out = append(out, it.ID)
				}
				return out
			},
		},
		{
			name: "solutions",
			left: "sol-p1-1",
			save: func(s *ProjectService, id string) error {
				return overwriteSolutions(s, "p1", []domain.Solution{{ID: id, Title: "kept"}, {Title: "added"}})
			},
			ids: func(t *testing.T, s *ProjectService) []string {
				items, err := s.GetSolutions("p1")
				mustNot(t, err)
				out := []string{}
				for _, it := range items {
					out = append(out, it.ID)
				}
				return out
			},
		},
		{
			name: "SIPOC",
			left: "sipoc-p1-1",
			save: func(s *ProjectService, id string) error {
				return overwriteSIPOC(s, "p1", domain.SIPOCData{Elements: []domain.SIPOCElement{{ID: id, Description: "kept"}, {Description: "added"}}})
			},
			ids: func(t *testing.T, s *ProjectService) []string {
				data, err := s.GetSIPOC("p1")
				mustNot(t, err)
				out := []string{}
				for _, it := range data.Elements {
					out = append(out, it.ID)
				}
				return out
			},
		},
		{
			name: "VoC",
			left: "voc-p1-1",
			save: func(s *ProjectService, id string) error {
				return overwriteVoC(s, "p1", domain.VoCData{Entries: []domain.VoCEntry{{ID: id, CustomerNeed: "kept"}, {CustomerNeed: "added"}}})
			},
			ids: func(t *testing.T, s *ProjectService) []string {
				data, err := s.GetVoC("p1")
				mustNot(t, err)
				out := []string{}
				for _, it := range data.Entries {
					out = append(out, it.ID)
				}
				return out
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newStatusTestSvc(t)
			if err := tc.save(s, tc.left); err != nil {
				t.Fatalf("save: %v", err)
			}
			ids := tc.ids(t, s)
			if len(ids) != 2 {
				t.Fatalf("stored %d rows, want 2: %v", len(ids), ids)
			}
			if ids[0] != tc.left {
				t.Errorf("kept row's ID = %q, want %q unchanged", ids[0], tc.left)
			}
			if ids[1] == "" || ids[1] == ids[0] {
				t.Errorf("new row's ID = %q, want a non-empty ID other than %q", ids[1], ids[0])
			}
		})
	}
}

func mustNot(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A list stored before the fix can already repeat an ID; the SIPOC view is
// keyed by it. Reading gives the first row the ID and the others unused ones,
// and keeps every row and its content.
func TestGetRepairsRepeatedStoredIDs(t *testing.T) {
	t.Parallel()
	s := newStatusTestSvc(t)
	stored := `{"project_id":"p1","elements":[` +
		`{"id":"sipoc-p1-0","category":"supplier","description":"A"},` +
		`{"id":"sipoc-p1-0","category":"input","description":"B"},` +
		`{"id":"","category":"process","description":"C"}]}`
	if _, err := s.DB.Conn.Exec(`INSERT INTO sigma_sipocs (id, project_id, data_json) VALUES (?, ?, ?)`, "sipoc-p1", "p1", stored); err != nil {
		t.Fatalf("store: %v", err)
	}
	data, err := s.GetSIPOC("p1")
	mustNot(t, err)
	got := data.Elements
	want := []struct{ id, desc string }{{"sipoc-p1-0", "A"}, {"sipoc-p1-1", "B"}, {"sipoc-p1-2", "C"}}
	if len(got) != len(want) {
		t.Fatalf("read %d elements, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].ID != w.id || got[i].Description != w.desc {
			t.Errorf("element %d = (%q, %q), want (%q, %q)", i, got[i].ID, got[i].Description, w.id, w.desc)
		}
	}
}

// New rows take the lowest numbers left free, around the ones in use, and the
// same list saves the same way each time.
func TestSaveFillsFreeIDNumbers(t *testing.T) {
	t.Parallel()
	s := newStatusTestSvc(t)
	save := func() []string {
		mustNot(t, overwriteVoC(s, "p1", domain.VoCData{Entries: []domain.VoCEntry{{ID: "voc-p1-0"}, {}, {ID: "voc-p1-2"}, {}}}))
		data, err := s.GetVoC("p1")
		mustNot(t, err)
		out := []string{}
		for _, e := range data.Entries {
			out = append(out, e.ID)
		}
		return out
	}
	want := []string{"voc-p1-0", "voc-p1-1", "voc-p1-2", "voc-p1-3"}
	for round := 1; round <= 2; round++ {
		got := save()
		if len(got) != len(want) {
			t.Fatalf("round %d: %v, want %v", round, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("round %d: IDs %v, want %v", round, got, want)
				break
			}
		}
	}
}
