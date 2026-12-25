// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin || linux

// Command ps00bench is Layer A of the PS-00 automated baseline: it times
// the backend half of the operations a user waits for, through the real
// App methods the frontend calls, on a disposable encrypted project, and
// checks every result against an independent oracle before it counts.
//
// The parent process runs each (cohort, tier, operation) as independent
// sessions. Each session is a fresh child process with its own data root:
// it creates an account and an encrypted project, saves the fixture chart,
// then repeats one operation and reports each sample. The parent records
// the child's peak resident memory from the operating system and
// summarises the samples by the OWN-10 §3 rule (nearest-rank p95 with a
// session-clustered bootstrap interval). With no approved budget, every
// verdict is MEASURED.
//
// It never opens a user's data: each child's HOME and XDG_DATA_HOME point
// into a temporary directory that is deleted afterwards.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gopmgr/internal/db"
	"gopmgr/internal/desktop"
	"gopmgr/spikes/adr010-s0-baseline/ps00"
)

// Operations measured in this slice.
const (
	OpLayout = "layout" // App.LayoutChart on a Gantt chart: the backend half of PERF-FIRSTVIEW
	OpAudit  = "audit"  // App.AuditSchedule on a CPM chart: SQA-024
)

var allOps = []string{OpLayout, OpAudit}

// Record is one evidence line. Kind is "session", "sample" or "summary".
type Record struct {
	Kind    string         `json:"kind"`
	RunID   string         `json:"run_id"`
	Cohort  string         `json:"cohort"`
	Tasks   int            `json:"tasks"`
	Op      string         `json:"op"`
	Session int            `json:"session"`
	Sample  int            `json:"sample,omitempty"`
	Status  string         `json:"status"` // ok, failed, MEASURED
	Error   string         `json:"error,omitempty"`
	Metrics map[string]any `json:"metrics,omitempty"`
	Fixture string         `json:"fixture_sha256,omitempty"`
	Head    string         `json:"source_head,omitempty"`
	Host    map[string]any `json:"host,omitempty"`
	At      string         `json:"at"`
}

func main() {
	child := flag.Bool("child", false, "internal: run one session and write samples to stdout")
	out := flag.String("out", "", "evidence file to append JSON Lines to (required)")
	head := flag.String("head", "", "source commit the binary was built from (default: its embedded VCS revision)")
	tiersFlag := flag.String("tiers", "500,50000", "comma-separated task counts (multiples of 100)")
	cohortsFlag := flag.String("cohorts", "s0v2,s0v2-partday", "comma-separated fixture cohorts")
	opsFlag := flag.String("ops", "layout,audit", "comma-separated operations")
	sessions := flag.Int("sessions", 5, "independent sessions per cohort, tier and operation")
	perSession := flag.Int("per-session", 30, "operations per session")
	timeout := flag.Duration("session-timeout", 30*time.Minute, "kill a session that runs longer")
	cohort := flag.String("cohort", "", "internal: child cohort")
	tasks := flag.Int("tasks", 0, "internal: child task count")
	op := flag.String("op", "", "internal: child operation")
	digest := flag.String("digest", "", "internal: fixture digest the parent generated")
	flag.Parse()

	if *child {
		if err := runSession(ps00.Cohort(*cohort), *tasks, *op, *digest, *perSession); err != nil {
			fmt.Fprintln(os.Stderr, "ps00bench session:", err)
			os.Exit(1)
		}
		return
	}
	if *out == "" {
		fmt.Fprintln(os.Stderr, "ps00bench: -out is required")
		os.Exit(2)
	}
	if *sessions < 1 || *perSession < 1 {
		fmt.Fprintln(os.Stderr, "ps00bench: -sessions and -per-session must be at least 1")
		os.Exit(2)
	}
	build := buildInfo()
	if *head == "" {
		*head = build["vcs_revision"]
	}
	if *head == "" {
		fmt.Fprintln(os.Stderr, "ps00bench: the binary has no VCS revision; build it inside the repository or pass -head")
		os.Exit(2)
	}
	cfg := runConfig{out: *out, head: *head, build: build, sessions: *sessions, perSession: *perSession, timeout: *timeout}
	var err error
	if cfg.tiers, err = parseInts(*tiersFlag); err == nil {
		cfg.cohorts, cfg.ops = splitList(*cohortsFlag), splitList(*opsFlag)
		err = run(cfg)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ps00bench:", err)
		os.Exit(1)
	}
}

type runConfig struct {
	out, head            string
	build                map[string]string
	tiers                []int
	cohorts, ops         []string
	sessions, perSession int
	timeout              time.Duration
}

func run(cfg runConfig) error {
	for _, op := range cfg.ops {
		if op != OpLayout && op != OpAudit {
			return fmt.Errorf("unknown operation %q: use %s", op, strings.Join(allOps, " or "))
		}
	}
	f, err := os.OpenFile(cfg.out, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	self, err := os.Executable()
	if err != nil {
		return err
	}
	host := hostInfo()
	host["gomaxprocs"] = runtime.GOMAXPROCS(0)
	for k, v := range cfg.build {
		host["build_"+k] = v
	}
	if cfg.build["vcs_modified"] == "true" {
		fmt.Fprintln(os.Stderr, "ps00bench: warning: built from a modified worktree; source_head alone does not identify the code")
	}
	runID := time.Now().UTC().Format("20060102T150405Z")
	emit := func(r Record) error {
		r.RunID, r.Head, r.Host = runID, cfg.head, host
		if r.At == "" {
			r.At = time.Now().UTC().Format(time.RFC3339Nano)
		}
		line, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if _, err := f.Write(append(line, '\n')); err != nil {
			return fmt.Errorf("write evidence %s: %w", cfg.out, err)
		}
		return nil
	}
	fmt.Printf("run %s at %s on %v, %v CPUs\n", runID, cfg.head, host["cpu"], host["cpus"])
	for _, c := range cfg.cohorts {
		for _, n := range cfg.tiers {
			fx, err := ps00.Generate(ps00.Cohort(c), n)
			if err != nil {
				return err
			}
			for _, op := range cfg.ops {
				var samples [][]float64
				var peaks []float64
				planned := cfg.sessions * cfg.perSession
				for s := 1; s <= cfg.sessions; s++ {
					// runChild records the session's outcome itself; an error
					// here is a failure to write evidence, which ends the run.
					got, peak, err := runChild(self, cfg, fx, op, s, emit)
					if err != nil {
						return err
					}
					samples = append(samples, got)
					if peak > 0 {
						peaks = append(peaks, peak)
					}
				}
				sum := summarize(samples, planned)
				if len(peaks) > 0 {
					sum["session_peak_rss_mib_max"] = maxOf(peaks)
				}
				if err := emit(Record{Kind: "summary", Cohort: c, Tasks: n, Op: op, Status: "MEASURED",
					Metrics: sum, Fixture: fx.Digest}); err != nil {
					return err
				}
				fmt.Printf("%-13s %6d %-6s valid %v/%v  p50 %s  p95 %s [%s, %s]  max %s  peak RSS %s\n",
					c, n, op, sum["n_valid"], planned, num(sum["p50_ms"], "ms"), num(sum["p95_ms"], "ms"),
					num(sum["p95_ci_low_ms"], "ms"), num(sum["p95_ci_high_ms"], "ms"), num(sum["max_ms"], "ms"),
					num(sum["session_peak_rss_mib_max"], "MiB"))
			}
		}
	}
	return nil
}

// num formats a summary metric for the console table; a metric with no
// valid samples prints as "n/a" rather than a number.
func num(v any, unit string) string {
	f, ok := v.(float64)
	if !ok {
		return "n/a"
	}
	return fmt.Sprintf("%.1f %s", f, unit)
}

// runChild runs one session and returns its valid sample times in
// milliseconds and its peak resident memory in MiB. It writes exactly one
// "session" record whatever the outcome; the returned error is only a
// failure to write evidence. A session that fails, times out, reports a
// malformed line or fewer samples than planned is recorded as failed, and
// its missing samples stay in the summary's denominator.
func runChild(self string, cfg runConfig, fx ps00.Fixture, op string, session int, emit func(Record) error) ([]float64, float64, error) {
	setup := Record{Kind: "session", Metrics: map[string]any{}}
	finish := func(valid []float64, peak float64, failure error) ([]float64, float64, error) {
		setup.Kind, setup.Cohort, setup.Tasks, setup.Op, setup.Session, setup.Fixture = "session", string(fx.Cohort), len(fx.Tasks), op, session, fx.Digest
		if setup.Metrics == nil {
			setup.Metrics = map[string]any{}
		}
		setup.Metrics["session_peak_rss_mib"] = round3(peak)
		setup.Metrics["samples_reported"] = len(valid)
		setup.Status, setup.Error = "ok", ""
		if failure != nil {
			setup.Status, setup.Error = "failed", failure.Error()
			fmt.Fprintf(os.Stderr, "ps00bench: %s %d %s session %d failed: %v\n", fx.Cohort, len(fx.Tasks), op, session, failure)
		}
		return valid, peak, emit(setup)
	}
	root, err := os.MkdirTemp("", "ps00bench-")
	if err != nil {
		return finish(nil, 0, err)
	}
	defer os.RemoveAll(root)
	ctx, cancel := context.WithTimeout(context.Background(), cfg.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, "-child", "-cohort", string(fx.Cohort), "-tasks", strconv.Itoa(len(fx.Tasks)),
		"-op", op, "-digest", fx.Digest, "-per-session", strconv.Itoa(cfg.perSession))
	cmd.Env = append(isolatedEnv(), "HOME="+root, "XDG_DATA_HOME="+filepath.Join(root, "data"), "TMPDIR="+root)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return finish(nil, 0, err)
	}
	if err := cmd.Start(); err != nil {
		return finish(nil, 0, err)
	}
	var (
		valid    []float64
		reported int
		problem  error
	)
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		var r Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil || (r.Kind != "session" && r.Kind != "sample") {
			// The child writes only records to stdout; anything else means
			// its output can no longer be trusted to be complete.
			if problem == nil {
				problem = fmt.Errorf("unexpected child output %.120q", sc.Text())
			}
			continue
		}
		r.Cohort, r.Tasks, r.Op, r.Session, r.Fixture = string(fx.Cohort), len(fx.Tasks), op, session, fx.Digest
		if r.Kind == "session" {
			setup = r
			continue
		}
		reported++
		if r.Status == "ok" {
			v, ok := r.Metrics["ms"].(float64)
			if !ok {
				r.Status, r.Error = "failed", "sample has no time"
			} else {
				valid = append(valid, v)
			}
		}
		if err := emit(r); err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return valid, 0, err
		}
	}
	if err := sc.Err(); err != nil && problem == nil {
		problem = fmt.Errorf("read child output: %w", err)
	}
	waitErr := cmd.Wait()
	peak := 0.0
	if ru, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok {
		peak = maxRSSMiB(ru)
	}
	switch {
	case ctx.Err() != nil:
		problem = fmt.Errorf("timed out after %s", cfg.timeout)
	case waitErr != nil:
		problem = waitErr
	case problem == nil && reported != cfg.perSession:
		problem = fmt.Errorf("child reported %d of %d samples", reported, cfg.perSession)
	}
	return finish(valid, peak, problem)
}

// isolatedEnv is the parent's environment without anything that points a
// child at real user data.
func isolatedEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		switch key {
		case "HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME", "TMPDIR":
			continue
		}
		env = append(env, kv)
	}
	return env
}

// runSession is the child: one isolated App session. It writes one
// "session" record and then one "sample" record per operation to stdout.
func runSession(cohort ps00.Cohort, n int, op, digest string, perSession int) error {
	if perSession < 1 {
		return errors.New("per-session must be at least 1")
	}
	t0 := time.Now()
	fx, err := ps00.Generate(cohort, n)
	if err != nil {
		return err
	}
	if fx.Digest != digest {
		return fmt.Errorf("fixture digest %s differs from the parent's %s", fx.Digest, digest)
	}
	exp := ps00.Oracle(fx)

	app, err := desktop.NewApp()
	if err != nil {
		return fmt.Errorf("NewApp: %w", err)
	}
	if _, err := app.CreateAccount("ps00", "PS-00 baseline", "ps00 disposable baseline passphrase", false); err != nil {
		return fmt.Errorf("CreateAccount: %w", err)
	}
	if err := app.AcceptEncryptionWithoutRecoveryCodes(); err != nil {
		return fmt.Errorf("AcceptEncryptionWithoutRecoveryCodes: %w", err)
	}
	file, err := app.CreateProject("PS-00 baseline", "Disposable synthetic project", "", "")
	if err != nil {
		return fmt.Errorf("CreateProject: %w", err)
	}
	encrypted, err := db.IsEncryptedFile(file.Path)
	if err != nil || !encrypted {
		return fmt.Errorf("project %s is not encrypted (%v)", file.Path, err)
	}
	meta, err := app.OpenProject(file.Path)
	if err != nil {
		return fmt.Errorf("OpenProject: %w", err)
	}
	meta.StartDate, meta.CountryCode, meta.TimeZone = "2026-07-13", "US", ""
	if _, err := app.UpdateProjectMeta(meta); err != nil {
		return fmt.Errorf("UpdateProjectMeta: %w", err)
	}
	kind := "gantt"
	if op == OpAudit {
		kind = "cpm"
	}
	saved, err := app.SaveChart(db.Chart{Kind: kind, Title: "PS-00 " + string(cohort), Data: fx.ChartJSON})
	if err != nil {
		return fmt.Errorf("SaveChart: %w", err)
	}
	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(Record{Kind: "session", Metrics: map[string]any{
		"setup_ms":           ms(time.Since(t0)),
		"setup_peak_rss_mib": round3(selfMaxRSSMiB()),
		"project_encrypted":  true,
		"chart_kind":         kind,
	}}); err != nil {
		return err
	}

	for i := 1; i <= perSession; i++ {
		var (
			elapsed time.Duration
			check   error
			size    int
		)
		switch op {
		case OpLayout:
			start := time.Now()
			res, err := app.LayoutChart(saved.ID)
			elapsed = time.Since(start)
			if check = err; err == nil {
				size = len(res.Body)
				check = verifyLayout(res.Body, fx, exp)
			}
		case OpAudit:
			start := time.Now()
			res, err := app.AuditSchedule(context.Background(), saved.ID, "", "default")
			elapsed = time.Since(start)
			if check = err; err == nil {
				size = len(res.Findings)
				check = verifyAudit(res, exp)
			}
		default:
			return fmt.Errorf("unknown operation %q", op)
		}
		r := Record{Kind: "sample", Sample: i, Status: "ok", Metrics: map[string]any{"ms": ms(elapsed)}}
		if op == OpLayout {
			r.Metrics["body_bytes"] = size
		} else {
			r.Metrics["findings"] = size
		}
		if check != nil {
			r.Status, r.Error = "failed", check.Error()
		}
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	_ = app.CloseProject()
	_ = app.Logout()
	return nil
}

func ms(d time.Duration) float64 { return round3(float64(d.Nanoseconds()) / 1e6) }

func round3(v float64) float64 { return float64(int64(v*1000+0.5)) / 1000 }

func maxOf(v []float64) float64 {
	m := v[0]
	for _, x := range v[1:] {
		m = max(m, x)
	}
	return m
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func parseInts(s string) ([]int, error) {
	var out []int
	for _, part := range splitList(s) {
		v, err := strconv.Atoi(part)
		if err != nil {
			return nil, fmt.Errorf("tier %q: %w", part, err)
		}
		out = append(out, v)
	}
	return out, nil
}

// buildInfo is the VCS revision and modified flag Go embedded when the
// binary was built, so evidence names the code that ran rather than
// whatever the checkout holds when it runs.
func buildInfo() map[string]string {
	out := map[string]string{}
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return out
	}
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			out["vcs_revision"] = s.Value
		case "vcs.modified":
			out["vcs_modified"] = s.Value
		}
	}
	return out
}
