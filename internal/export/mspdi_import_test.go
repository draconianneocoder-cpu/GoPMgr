// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package export

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"gopmgr/internal/kernel"
)

const sampleMSPDI = `<?xml version="1.0" encoding="UTF-8"?>
<Project xmlns="http://schemas.microsoft.com/project">
  <Title>Office Move</Title>
  <StartDate>2026-06-01T08:00:00</StartDate>
  <Tasks>
    <Task><UID>0</UID><Name>Summary</Name><Summary>1</Summary><Duration>PT40H0M0S</Duration></Task>
    <Task><UID>1</UID><Name>Pack</Name><Duration>PT16H0M0S</Duration><PercentComplete>50</PercentComplete></Task>
    <Task>
      <UID>2</UID><Name>Move</Name><Duration>PT8H0M0S</Duration>
      <PredecessorLink><PredecessorUID>1</PredecessorUID><Type>1</Type><LinkLag>4800</LinkLag></PredecessorLink>
    </Task>
    <Task>
      <UID>3</UID><Name>Unpack</Name><Duration>PT8H30M0S</Duration>
      <PredecessorLink><PredecessorUID>2</PredecessorUID><Type>3</Type></PredecessorLink>
      <PredecessorLink><PredecessorUID>0</PredecessorUID></PredecessorLink>
    </Task>
    <Task><UID>4</UID><Name>Done</Name><Duration>PT0H0M0S</Duration><Milestone>1</Milestone></Task>
  </Tasks>
  <Resources>
    <Resource><UID>10</UID><Name>alice</Name></Resource>
  </Resources>
  <Assignments>
    <Assignment><TaskUID>1</TaskUID><ResourceUID>10</ResourceUID><Units>0.5</Units></Assignment>
  </Assignments>
</Project>`

// fromMSPDI parses with every field selected, the app's default choice.
func fromMSPDI(data []byte) (ImportedProject, error) {
	return FromMSPDIWithOptions(data, MSPDIImportOptions{IncludeDependencies: true, IncludeProgress: true, IncludeAssignments: true, IncludeConstraints: true}, MSPDILimits{})
}

func TestFromMSPDI(t *testing.T) {
	p, err := fromMSPDI([]byte(sampleMSPDI))
	if err != nil {
		t.Fatalf("fromMSPDI: %v", err)
	}

	if p.Title != "Office Move" || p.StartDate != "2026-06-01" {
		t.Errorf("header = %q / %q", p.Title, p.StartDate)
	}
	// Summary task skipped: 4 importable tasks.
	if len(p.Tasks) != 4 {
		t.Fatalf("tasks = %d, want 4", len(p.Tasks))
	}

	byUID := map[string]ImportedTask{}
	for _, task := range p.Tasks {
		byUID[task.UID] = task
	}

	if d := byUID["1"].DurationDays; d != 2 {
		t.Errorf("Pack duration = %v days, want 2", d)
	}
	if pc := byUID["1"].PercentComplete; pc != 50 {
		t.Errorf("Pack percent = %v, want 50", pc)
	}
	if a := byUID["1"].Assignments; len(a) != 1 || a[0].Resource != "alice" || a[0].Units != 0.5 {
		t.Errorf("Pack assignments = %+v", a)
	}

	move := byUID["2"]
	if len(move.Links) != 1 || move.Links[0].Type != kernel.FinishToStart || move.Links[0].Lag != 1 {
		t.Errorf("Move link = %+v, want FS lag 1 day (4800 tenths of a minute)", move.Links)
	}

	unpack := byUID["3"]
	// Link to the skipped summary task (UID 0) must be dropped.
	if len(unpack.Links) != 1 || unpack.Links[0].Type != kernel.StartToStart {
		t.Errorf("Unpack links = %+v, want single SS link", unpack.Links)
	}
	if d := unpack.DurationDays; d < 1.06 || d > 1.07 {
		t.Errorf("Unpack duration = %v days, want ~1.0625 (8.5h)", d)
	}

	if !byUID["4"].Milestone || byUID["4"].DurationDays != 0 {
		t.Errorf("Done = %+v, want zero-duration milestone", byUID["4"])
	}
}

func TestFromMSPDIKeepsOnlyARealStartDate(t *testing.T) {
	body := `<Project><StartDate>%s</StartDate><Tasks><Task><UID>1</UID><Name>Pack</Name></Task></Tasks></Project>`
	for _, c := range []struct {
		in, want string
	}{
		{"2026-06-01T08:00:00", "2026-06-01"},
		{"\n  2026-06-01T08:00:00\n", "2026-06-01"},
		{"not-a-date!!", ""},
		{"2026-02-31T00:00:00", ""},
	} {
		p, err := fromMSPDI([]byte(fmt.Sprintf(body, c.in)))
		if err != nil {
			t.Fatalf("start %q: %v", c.in, err)
		}
		if p.StartDate != c.want {
			t.Errorf("start %q yielded %q, want %q", c.in, p.StartDate, c.want)
		}
	}
}

func TestFromMSPDIDropsNonFiniteNumbers(t *testing.T) {
	doc := `<Project><Tasks>
		<Task><UID>1</UID><Name>Pack</Name><PercentComplete>NaN</PercentComplete>
			<PredecessorLink><PredecessorUID>2</PredecessorUID><Type>1</Type><LinkLag>NaN</LinkLag></PredecessorLink>
			<PredecessorLink><PredecessorUID>2</PredecessorUID><Type>1</Type><LinkLag>0</LinkLag></PredecessorLink>
		</Task>
		<Task><UID>2</UID><Name>Move</Name><PercentComplete>40</PercentComplete></Task>
	</Tasks>
	<Resources>
		<Resource><UID>10</UID><Name>alice</Name></Resource>
		<Resource><UID>11</UID><Name>bob</Name></Resource>
	</Resources>
	<Assignments>
		<Assignment><TaskUID>1</TaskUID><ResourceUID>10</ResourceUID><Units>NaN</Units></Assignment>
		<Assignment><TaskUID>1</TaskUID><ResourceUID>11</ResourceUID><Units>1</Units></Assignment>
	</Assignments>
	</Project>`
	p, err := fromMSPDI([]byte(doc))
	if err != nil {
		t.Fatalf("fromMSPDI: %v", err)
	}
	byUID := map[string]ImportedTask{}
	for _, task := range p.Tasks {
		byUID[task.UID] = task
	}
	pack := byUID["1"]
	if pack.PercentComplete != 0 {
		t.Errorf("Pack percent = %v, want 0", pack.PercentComplete)
	}
	if len(pack.Links) != 1 || pack.Links[0].Pred != "2" || pack.Links[0].Lag != 0 {
		t.Errorf("Pack links = %+v, want one FS link to 2 with no lag", pack.Links)
	}
	if len(pack.Assignments) != 1 || pack.Assignments[0].Resource != "bob" || pack.Assignments[0].Units != 1 {
		t.Errorf("Pack assignments = %+v, want only bob at 1", pack.Assignments)
	}
	if byUID["2"].PercentComplete != 40 {
		t.Errorf("Move percent = %v, want 40", byUID["2"].PercentComplete)
	}
	// Each value left out or reset is counted, so the receipt shows the loss.
	r := p.Receipt
	if r.SkippedLinks != 1 || r.SkippedAssignments != 1 || r.ResetValues != 1 {
		t.Errorf("receipt skipped links %d, assignments %d, reset values %d; want 1, 1, 1", r.SkippedLinks, r.SkippedAssignments, r.ResetValues)
	}
}

// overflowDuration is a duration whose hours and minutes each read as a
// finite number near the float64 limit, so their sum is +Inf.
var overflowDuration = "PT1797" + strings.Repeat("0", 305) + "H1797" + strings.Repeat("0", 305) + "M"

func TestFromMSPDIResetsADurationThatOverflows(t *testing.T) {
	doc := `<Project><Tasks><Task><UID>1</UID><Name>Huge</Name><Duration>` + overflowDuration + `</Duration></Task></Tasks></Project>`
	p, err := fromMSPDI([]byte(doc))
	if err != nil {
		t.Fatalf("fromMSPDI: %v", err)
	}
	if got := p.Tasks[0].DurationDays; got != 0 {
		t.Errorf("duration = %v, want 0 for a duration that is not a finite number", got)
	}
	if p.Receipt.ResetValues != 1 {
		t.Errorf("receipt reset values = %d, want 1", p.Receipt.ResetValues)
	}
	if _, err := json.Marshal(p); err != nil {
		t.Errorf("the imported project cannot be stored: %v", err)
	}
}

func TestFromMSPDIEmptyErrors(t *testing.T) {
	if _, err := fromMSPDI([]byte(`<Project xmlns="x"><Tasks></Tasks></Project>`)); err == nil {
		t.Error("no importable tasks must error")
	}
	if _, err := fromMSPDI([]byte(`not xml`)); err == nil {
		t.Error("malformed XML must error")
	}
}

func TestFromMSPDIWithOptionsRecordsSelectedFields(t *testing.T) {
	p, err := FromMSPDIWithOptions([]byte(sampleMSPDI), MSPDIImportOptions{
		IncludeDependencies: false,
		IncludeProgress:     false,
		IncludeAssignments:  false,
	}, MSPDILimits{})
	if err != nil {
		t.Fatalf("FromMSPDIWithOptions: %v", err)
	}
	if len(p.Tasks) == 0 || len(p.Tasks[0].Links) != 0 || p.Tasks[0].PercentComplete != 0 || len(p.Tasks[0].Assignments) != 0 {
		t.Fatalf("field options were not applied: %+v", p.Tasks[0])
	}
	// Five options, all off: links, progress, assignments, constraints and
	// levelling delays.
	if len(p.Receipt.ExcludedFields) != 5 {
		t.Fatalf("receipt exclusions = %#v, want 5 selected exclusions", p.Receipt.ExcludedFields)
	}
	if p.Receipt.SkippedSummaryRows != 1 {
		t.Fatalf("summary receipt = %+v, want one skipped summary", p.Receipt)
	}
}

// Every MSPDI ConstraintType code maps to its GoPMgr type (Microsoft's
// published codes: 0 ASAP, 1 ALAP, 2 MSO, 3 MFO, 4 SNET, 5 SNLT, 6 FNET,
// 7 FNLT). ASAP is stored as no constraint. An unknown code, or a dated
// type with no usable date, is left out and counted; with the option off
// nothing is imported.
func TestFromMSPDIConstraints(t *testing.T) {
	task := func(uid, typ, date string) string {
		s := "<Task><UID>" + uid + "</UID><Name>T" + uid + "</Name><Duration>PT8H0M0S</Duration>"
		if typ != "" {
			s += "<ConstraintType>" + typ + "</ConstraintType>"
		}
		if date != "" {
			s += "<ConstraintDate>" + date + "</ConstraintDate>"
		}
		return s + "</Task>"
	}
	xml := `<Project xmlns="http://schemas.microsoft.com/project"><Tasks>` +
		task("1", "0", "2026-06-04T08:00:00") + task("2", "1", "") +
		task("3", "2", "2026-06-04T08:00:00") + task("4", "3", "2026-06-05T17:00:00") +
		task("5", "4", "2026-06-08T08:00:00") + task("6", "5", "2026-06-09T08:00:00") +
		task("7", "6", "2026-06-10T17:00:00") + task("8", "7", "2026-06-11T17:00:00") +
		task("9", "2", "") + task("10", "9", "2026-06-04T08:00:00") + task("11", "5", "NA") +
		task("12", "", "") +
		`</Tasks></Project>`

	p, err := fromMSPDI([]byte(xml))
	if err != nil {
		t.Fatalf("fromMSPDI: %v", err)
	}
	type got struct {
		c    kernel.ConstraintType
		date string
	}
	want := map[string]got{
		"1": {}, "2": {kernel.AsLateAsPossible, ""},
		"3": {kernel.MustStartOn, "2026-06-04"}, "4": {kernel.MustFinishOn, "2026-06-05"},
		"5": {kernel.StartNoEarlierThan, "2026-06-08"}, "6": {kernel.StartNoLaterThan, "2026-06-09"},
		"7": {kernel.FinishNoEarlierThan, "2026-06-10"}, "8": {kernel.FinishNoLaterThan, "2026-06-11"},
		"9": {}, "10": {}, "11": {}, "12": {},
	}
	for _, task := range p.Tasks {
		if g := (got{task.Constraint, task.ConstraintDate}); g != want[task.UID] {
			t.Errorf("task %s: %+v, want %+v", task.UID, g, want[task.UID])
		}
	}
	if p.Receipt.SkippedConstraints != 3 {
		t.Errorf("skipped constraints = %d, want 3 (tasks 9, 10, 11)", p.Receipt.SkippedConstraints)
	}

	off, err := FromMSPDIWithOptions([]byte(xml), MSPDIImportOptions{}, MSPDILimits{})
	if err != nil {
		t.Fatalf("FromMSPDIWithOptions (no constraints): %v", err)
	}
	for _, task := range off.Tasks {
		if task.Constraint != "" || task.ConstraintDate != "" {
			t.Errorf("constraints off: task %s has %s %s", task.UID, task.Constraint, task.ConstraintDate)
		}
	}
	if off.Receipt.SkippedConstraints != 0 {
		t.Errorf("constraints off: skipped = %d, want 0", off.Receipt.SkippedConstraints)
	}
}

func TestMSPDIRoundTrip(t *testing.T) {
	tasks := map[string]*kernel.Task{
		"A": {ID: "A", Title: "Design", Duration: 2, PercentComplete: 25,
			Assignments: []kernel.Assignment{{Resource: "alice", Units: 0.5}},
			Constraint:  kernel.MustStartOn, ConstraintDate: "2026-06-04"},
		"B": {ID: "B", Title: "Build", Duration: 3,
			Links:      []kernel.Link{{Pred: "A", Type: kernel.StartToStart, Lag: 1}},
			Constraint: kernel.FinishNoLaterThan, ConstraintDate: "2026-06-10"},
		"M": {ID: "M", Title: "Ship", Duration: 0, Milestone: true,
			Precedents: []string{"B"}, Constraint: kernel.AsLateAsPossible},
		// A dated constraint without a valid date is not written.
		"X": {ID: "X", Title: "Loose", Duration: 1, Constraint: kernel.StartNoEarlierThan, ConstraintDate: "soon"},
	}
	if !kernel.CalculateCPM(tasks) {
		t.Fatal("CalculateCPM cycle")
	}

	xmlBytes, err := ToMSPDI("Round Trip", "", tasks, nil)
	if err != nil {
		t.Fatalf("ToMSPDI: %v", err)
	}
	back, err := fromMSPDI(xmlBytes)
	if err != nil {
		t.Fatalf("fromMSPDI(ToMSPDI(...)): %v", err)
	}

	// Microsoft Project reads the constraint date at the start of the day
	// for a start constraint and its end for a finish constraint, and the
	// schema puts ConstraintType before PredecessorLink.
	text := string(xmlBytes)
	for _, fragment := range []string{
		"<ConstraintType>2</ConstraintType>", "<ConstraintDate>2026-06-04T08:00:00</ConstraintDate>",
		"<ConstraintType>7</ConstraintType>", "<ConstraintDate>2026-06-10T17:00:00</ConstraintDate>",
		"<ConstraintType>1</ConstraintType>",
	} {
		if !strings.Contains(text, fragment) {
			t.Errorf("exported XML lacks %s", fragment)
		}
	}
	if strings.Contains(text, "soon") || strings.Count(text, "<ConstraintType>") != 3 {
		t.Error("X's constraint has no valid date and must not be written")
	}
	if b := text[strings.Index(text, "<Name>Build</Name>"):]; strings.Index(b, "<ConstraintType>") > strings.Index(b, "<PredecessorLink>") {
		t.Error("ConstraintType must come before PredecessorLink")
	}

	if back.Title != "Round Trip" || len(back.Tasks) != 4 {
		t.Fatalf("round trip lost tasks: %+v", back)
	}
	// Tasks are told apart by name: the file numbers them (UID 1 to 4, in
	// the order of their GoPMgr IDs A, B, M, X).
	id := map[string]string{"Design": "A", "Build": "B", "Ship": "M", "Loose": "X"}
	byUID := map[string]ImportedTask{}
	for _, task := range back.Tasks {
		byUID[id[task.Name]] = task
	}

	if byUID["A"].DurationDays != 2 || byUID["A"].PercentComplete != 25 {
		t.Errorf("A = %+v", byUID["A"])
	}
	if a := byUID["A"].Assignments; len(a) != 1 || a[0].Resource != "alice" || a[0].Units != 0.5 {
		t.Errorf("A assignments = %+v", a)
	}
	if l := byUID["B"].Links; len(l) != 1 || l[0].Pred != "1" ||
		l[0].Type != kernel.StartToStart || l[0].Lag != 1 {
		t.Errorf("B links = %+v, want SS+1 from A", l)
	}
	if l := byUID["M"].Links; len(l) != 1 || l[0].Type != kernel.FinishToStart {
		t.Errorf("M links = %+v, want FS from B", l)
	}
	if !byUID["M"].Milestone {
		t.Error("milestone flag lost in round trip")
	}
	for id, want := range map[string][2]string{
		"A": {"MSO", "2026-06-04"}, "B": {"FNLT", "2026-06-10"}, "M": {"ALAP", ""}, "X": {"", ""},
	} {
		if got := [2]string{string(byUID[id].Constraint), byUID[id].ConstraintDate}; got != want {
			t.Errorf("%s constraint after round trip = %v, want %v", id, got, want)
		}
	}
}

// LevelingDelay is read in tenths of elapsed minutes whatever its format,
// which only says how Microsoft Project shows it (as MPXJ reads it; owner
// decisions 2026-11-23 and 2026-12-08): 28800 is 2 elapsed days in any
// display unit. A missing, null or undocumented format (Microsoft requires
// one), or a value that is unreadable or negative, is skipped and counted;
// zero is no delay.
func TestFromMSPDILevelingDelays(t *testing.T) {
	type delay = kernel.LevelingDelay
	cases := []struct {
		value, format string
		want          *delay
		skipped       bool
	}{
		{"28800", "8", &delay{Minutes: 2880}, false}, // 2 elapsed days
		{"28800", "7", &delay{Minutes: 2880}, false}, // shown in days
		{"3000", "4", &delay{Minutes: 300}, false},   // 5 hours
		{"3000", "39", &delay{Minutes: 300}, false},  // estimated days
		{"4800", "11", &delay{Minutes: 480}, false},  // shown in months
		{"4800", "20", &delay{Minutes: 480}, false},  // shown in elapsed percent
		{"45", "3", &delay{Minutes: 4.5}, false},     // tenths are kept
		{"4800", "21", nil, true},                    // null format
		{"4800", "53", nil, true},
		{"4800", "13", nil, true}, // undocumented
		{"4800", "", nil, true},
		{"abc", "7", nil, true},
		{"-10", "7", nil, true},
		{"0", "7", nil, false},
	}
	var b strings.Builder
	b.WriteString(`<Project xmlns="http://schemas.microsoft.com/project"><Tasks>`)
	b.WriteString(`<Task><UID>P</UID><Name>P</Name><Duration>PT8H0M0S</Duration></Task>`)
	for i, c := range cases {
		fmt.Fprintf(&b, `<Task><UID>%d</UID><Name>T</Name><Duration>PT8H0M0S</Duration><LevelingDelay>%s</LevelingDelay>`, i, c.value)
		if c.format != "" {
			fmt.Fprintf(&b, `<LevelingDelayFormat>%s</LevelingDelayFormat>`, c.format)
		}
		b.WriteString(`<PredecessorLink><PredecessorUID>P</PredecessorUID></PredecessorLink></Task>`)
	}
	b.WriteString(`</Tasks></Project>`)
	data := []byte(b.String())

	// Links off: the delays still come with the file's full network.
	p, err := FromMSPDIWithOptions(data, MSPDIImportOptions{IncludeLevelingDelay: true}, MSPDILimits{})
	if err != nil {
		t.Fatal(err)
	}
	skipped := 0
	for i, c := range cases {
		task := p.Tasks[i+1]
		if !reflect.DeepEqual(task.LevelingDelay, c.want) {
			t.Errorf("%s in format %q: read %+v, want %+v", c.value, c.format, task.LevelingDelay, c.want)
		}
		if c.skipped {
			skipped++
		}
	}
	if p.Receipt.SkippedLevelingDelays != skipped {
		t.Errorf("skipped %d, want %d", p.Receipt.SkippedLevelingDelays, skipped)
	}
	if len(p.Tasks[1].Links) != 0 || len(p.LevelingNetwork) != len(p.Tasks) || len(p.LevelingNetwork[1].Links) != 1 ||
		!reflect.DeepEqual(p.LevelingNetwork[1].LevelingDelay, cases[0].want) {
		t.Errorf("with links off the chart has none, but the levelling network keeps them and the delays: %+v", p.LevelingNetwork[1])
	}

	off, err := FromMSPDIWithOptions(data, MSPDIImportOptions{}, MSPDILimits{})
	if err != nil {
		t.Fatal(err)
	}
	if off.Tasks[1].LevelingDelay != nil || off.Receipt.SkippedLevelingDelays != 0 || off.LevelingNetwork != nil {
		t.Errorf("option off: delay %+v, skipped %d, network %d", off.Tasks[1].LevelingDelay, off.Receipt.SkippedLevelingDelays, len(off.LevelingNetwork))
	}
}

// FuzzFromMSPDI checks that any byte string is either refused with nothing
// imported, or imported as a stable project: real dates, finite numbers,
// and links only to tasks that were imported.
func FuzzFromMSPDI(f *testing.F) {
	f.Add([]byte(sampleMSPDI))
	f.Add([]byte(""))
	f.Add([]byte("not xml"))
	f.Add([]byte(`<?xml version="1.0"?><!DOCTYPE lolz [<!ENTITY lol "lol"><!ENTITY lol2 "&lol;&lol;&lol;&lol;&lol;&lol;&lol;&lol;&lol;&lol;">]><Project><Title>&lol2;</Title><Tasks><Task><UID>1</UID></Task></Tasks></Project>`))
	f.Add([]byte(`<Project><StartDate>not-a-date!!</StartDate><Tasks>` +
		strings.Repeat("<Tasks>", 32) +
		`<Task><UID>1</UID><Duration>PT8H</Duration><PercentComplete>NaN</PercentComplete>` +
		`<PredecessorLink><PredecessorUID>1</PredecessorUID><LinkLag>NaN</LinkLag></PredecessorLink></Task>` +
		strings.Repeat("</Tasks>", 32) + `</Tasks></Project>`))
	f.Add([]byte(`<Project><Tasks><Task><UID>1</UID><Duration>` + overflowDuration + `</Duration></Task></Tasks></Project>`))
	opts := MSPDIImportOptions{
		IncludeDependencies:  true,
		IncludeProgress:      true,
		IncludeAssignments:   true,
		IncludeConstraints:   true,
		IncludeLevelingDelay: true,
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		assertCountCoversParse(t, data)
		// Whatever the file, a success under a small limit stays within it.
		if small, err := FromMSPDIWithOptions(data, opts, MSPDILimits{Tasks: 3}); err == nil {
			links, assignments := 0, 0
			for _, task := range small.Tasks {
				links += len(task.Links)
				assignments += len(task.Assignments)
			}
			if len(small.Tasks) > 3 || assignments > 6 || links > 12 {
				t.Fatalf("a limit of 3 imported %d tasks, %d assignments and %d links", len(small.Tasks), assignments, links)
			}
		}
		p, err := FromMSPDIWithOptions(data, opts, MSPDILimits{})
		if err != nil {
			if !reflect.DeepEqual(p, ImportedProject{}) {
				t.Fatalf("error %v returned a project", err)
			}
			return
		}
		checkImportedProject(t, p)
		again, err := FromMSPDIWithOptions(data, opts, MSPDILimits{})
		if err != nil || !reflect.DeepEqual(p, again) {
			t.Fatalf("second parse err=%v", err)
		}
	})
}

func checkImportedProject(t *testing.T, p ImportedProject) {
	t.Helper()
	if len(p.Tasks) == 0 {
		t.Fatal("success with no tasks")
	}
	if p.StartDate != "" {
		if _, err := time.Parse(kernel.DateLayout, p.StartDate); err != nil {
			t.Fatalf("start date %q", p.StartDate)
		}
	}
	seen := make(map[string]bool, len(p.Tasks))
	for _, task := range p.Tasks {
		if task.UID == "" {
			t.Fatal("empty task uid")
		}
		seen[task.UID] = true
		if !finite(task.DurationDays) || task.DurationDays < 0 {
			t.Fatalf("duration %v", task.DurationDays)
		}
		if !finite(task.PercentComplete) {
			t.Fatalf("percent %v", task.PercentComplete)
		}
		for _, a := range task.Assignments {
			if !finite(a.Units) {
				t.Fatalf("units %v", a.Units)
			}
		}
		if task.LevelingDelay != nil && !finite(task.LevelingDelay.Minutes) {
			t.Fatalf("delay %v", task.LevelingDelay.Minutes)
		}
	}
	for _, task := range p.Tasks {
		for _, link := range task.Links {
			if !seen[link.Pred] || !finite(link.Lag) {
				t.Fatalf("link %+v", link)
			}
		}
	}
}
