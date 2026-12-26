// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package kernel

import (
	"context"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
)

func TestRunMonteCarloUsesDeterministicDurations(t *testing.T) {
	tasks := map[string]*Task{}
	mkTask(tasks, "A", 2)
	mkTask(tasks, "B", 3, "A")

	result := RunMonteCarlo(context.Background(), tasks, 8, 2)

	if !result.Valid {
		t.Fatalf("RunMonteCarlo returned invalid result: %s", result.Error)
	}
	near(t, "P50", result.P50, 5)
	near(t, "P80", result.P80, 5)
	near(t, "P90", result.P90, 5)
	near(t, "A critical frequency", result.CriticalPathFrequency["A"], 1)
	near(t, "B critical frequency", result.CriticalPathFrequency["B"], 1)
	if got := result.DurationPercentiles["A"]; got != [3]float64{2, 2, 2} {
		t.Fatalf("A duration percentiles = %v, want [2 2 2]", got)
	}
	if len(result.FinishCDF) != 21 {
		t.Fatalf("FinishCDF points = %d, want 21", len(result.FinishCDF))
	}
	for i, point := range result.FinishCDF {
		near(t, "FinishCDF day", point.Day, 5)
		near(t, "FinishCDF probability", point.Probability, float64(i)/20)
	}
	if tasks["A"].EF != 0 || tasks["B"].EF != 0 {
		t.Fatal("RunMonteCarlo mutated the source task schedule")
	}
}

func TestRunMonteCarloIsStableAcrossWorkerCounts(t *testing.T) {
	tasks := map[string]*Task{
		"A": {
			ID: "A",
			DurationEstimate: DurationEstimate{
				Optimistic:   1,
				MostLikely:   2,
				Pessimistic:  4,
				Distribution: "triangular",
			},
		},
		"B": {
			ID:         "B",
			Precedents: []string{"A"},
			DurationEstimate: DurationEstimate{
				Optimistic:   2,
				MostLikely:   4,
				Pessimistic:  8,
				Distribution: "beta-pert",
			},
		},
	}

	serial := RunMonteCarlo(context.Background(), tasks, 250, 1)
	parallel := RunMonteCarlo(context.Background(), tasks, 250, 4)

	if !serial.Valid {
		t.Fatalf("serial RunMonteCarlo invalid: %s", serial.Error)
	}
	if !parallel.Valid {
		t.Fatalf("parallel RunMonteCarlo invalid: %s", parallel.Error)
	}
	near(t, "P50", parallel.P50, serial.P50)
	near(t, "P80", parallel.P80, serial.P80)
	near(t, "P90", parallel.P90, serial.P90)
	near(t, "A P90 duration", parallel.DurationPercentiles["A"][2], serial.DurationPercentiles["A"][2])
	near(t, "B P90 duration", parallel.DurationPercentiles["B"][2], serial.DurationPercentiles["B"][2])
	if len(parallel.FinishCDF) != len(serial.FinishCDF) {
		t.Fatalf("FinishCDF lengths differ: %d != %d", len(parallel.FinishCDF), len(serial.FinishCDF))
	}
	for i := range parallel.FinishCDF {
		near(t, "FinishCDF day", parallel.FinishCDF[i].Day, serial.FinishCDF[i].Day)
		near(t, "FinishCDF probability", parallel.FinishCDF[i].Probability, serial.FinishCDF[i].Probability)
	}
}

func TestRunMonteCarloFinishCDFIsMonotonic(t *testing.T) {
	tasks := map[string]*Task{
		"A": {
			ID: "A",
			DurationEstimate: DurationEstimate{
				Optimistic:   1,
				MostLikely:   3,
				Pessimistic:  7,
				Distribution: "triangular",
			},
		},
	}

	result := RunMonteCarlo(context.Background(), tasks, 200, 3)

	if !result.Valid {
		t.Fatalf("RunMonteCarlo returned invalid result: %s", result.Error)
	}
	if len(result.FinishCDF) != 21 {
		t.Fatalf("FinishCDF points = %d, want 21", len(result.FinishCDF))
	}
	near(t, "first probability", result.FinishCDF[0].Probability, 0)
	near(t, "last probability", result.FinishCDF[len(result.FinishCDF)-1].Probability, 1)
	for i := 1; i < len(result.FinishCDF); i++ {
		if result.FinishCDF[i].Day < result.FinishCDF[i-1].Day {
			t.Fatalf("FinishCDF day decreased at %d: %v < %v", i, result.FinishCDF[i].Day, result.FinishCDF[i-1].Day)
		}
		if result.FinishCDF[i].Probability < result.FinishCDF[i-1].Probability {
			t.Fatalf("FinishCDF probability decreased at %d: %v < %v", i, result.FinishCDF[i].Probability, result.FinishCDF[i-1].Probability)
		}
	}
}

func TestRunMonteCarloRanksTornadoDriversByCriticalDurationSpread(t *testing.T) {
	tasks := map[string]*Task{
		"A": {
			ID: "A",
			DurationEstimate: DurationEstimate{
				Optimistic:   2,
				MostLikely:   2,
				Pessimistic:  2,
				Distribution: "triangular",
			},
		},
		"B": {
			ID:         "B",
			Title:      "Pour slab",
			Precedents: []string{"A"},
			DurationEstimate: DurationEstimate{
				Optimistic:   1,
				MostLikely:   5,
				Pessimistic:  10,
				Distribution: "triangular",
			},
		},
	}

	result := RunMonteCarlo(context.Background(), tasks, 500, 4)

	if !result.Valid {
		t.Fatalf("RunMonteCarlo returned invalid result: %s", result.Error)
	}
	if len(result.TornadoDrivers) == 0 {
		t.Fatal("RunMonteCarlo did not return tornado drivers")
	}
	driver := result.TornadoDrivers[0]
	if driver.TaskID != "B" {
		t.Fatalf("top tornado driver = %q, want B", driver.TaskID)
	}
	if driver.TaskTitle != "Pour slab" {
		t.Fatalf("top tornado driver title = %q, want Pour slab", driver.TaskTitle)
	}
	near(t, "B critical frequency", driver.CriticalFrequency, 1)
	if driver.DurationSpread <= 0 {
		t.Fatalf("B duration spread = %v, want positive", driver.DurationSpread)
	}
	near(t, "B spread", driver.DurationSpread, driver.P90Duration-driver.P50Duration)
	near(t, "B score", driver.Score, driver.CriticalFrequency*driver.DurationSpread)
}

func TestRunMonteCarloTornadoDriversAreLimitedAndSorted(t *testing.T) {
	tasks := make(map[string]*Task)
	for i := 0; i < 12; i++ {
		id := string(rune('A' + i))
		tasks[id] = &Task{
			ID: id,
			DurationEstimate: DurationEstimate{
				Optimistic:   1,
				MostLikely:   2 + float64(i),
				Pessimistic:  4 + float64(i*2),
				Distribution: "triangular",
			},
		}
	}

	result := RunMonteCarlo(context.Background(), tasks, 300, 3)

	if !result.Valid {
		t.Fatalf("RunMonteCarlo returned invalid result: %s", result.Error)
	}
	if len(result.TornadoDrivers) != 10 {
		t.Fatalf("tornado drivers = %d, want top 10", len(result.TornadoDrivers))
	}
	for i := 1; i < len(result.TornadoDrivers); i++ {
		previous := result.TornadoDrivers[i-1]
		current := result.TornadoDrivers[i]
		if current.Score > previous.Score {
			t.Fatalf("tornado drivers not sorted by score at %d: %v > %v", i, current.Score, previous.Score)
		}
	}
}

func TestRunMonteCarloReportsBranchCriticalPathFrequency(t *testing.T) {
	tasks := map[string]*Task{
		"A": {ID: "A", Duration: 4},
		"B": {
			ID: "B",
			DurationEstimate: DurationEstimate{
				Optimistic:   1,
				MostLikely:   5,
				Pessimistic:  9,
				Distribution: "triangular",
			},
		},
		"Finish": {ID: "Finish", Precedents: []string{"A", "B"}},
	}

	result := RunMonteCarlo(context.Background(), tasks, 500, 3)

	if !result.Valid {
		t.Fatalf("RunMonteCarlo returned invalid result: %s", result.Error)
	}
	if got := result.CriticalPathFrequency["A"]; got <= 0 || got >= 1 {
		t.Fatalf("A critical frequency = %v, want a partial branch frequency", got)
	}
	if got := result.CriticalPathFrequency["B"]; got <= 0 || got >= 1 {
		t.Fatalf("B critical frequency = %v, want a partial branch frequency", got)
	}
	near(t, "Finish critical frequency", result.CriticalPathFrequency["Finish"], 1)
}

func TestRunMonteCarloRejectsInvalidInputs(t *testing.T) {
	tests := []struct {
		name       string
		tasks      map[string]*Task
		iterations int
	}{
		{
			name:       "zero iterations",
			tasks:      map[string]*Task{"A": {ID: "A", Duration: 1}},
			iterations: 0,
		},
		{
			// A caller bypassing the GUI clamp must not be able to request an
			// unbounded number of iterations (O(iterations x tasks) memory).
			name:       "iterations over maximum",
			tasks:      map[string]*Task{"A": {ID: "A", Duration: 1}},
			iterations: maxMonteCarloIterations + 1,
		},
		{
			name: "invalid estimate ordering",
			tasks: map[string]*Task{
				"A": {
					ID: "A",
					DurationEstimate: DurationEstimate{
						Optimistic:  5,
						MostLikely:  3,
						Pessimistic: 8,
					},
				},
			},
			iterations: 10,
		},
		{
			name: "cycle",
			tasks: map[string]*Task{
				"A": {ID: "A", Duration: 1, Precedents: []string{"B"}},
				"B": {ID: "B", Duration: 1, Precedents: []string{"A"}},
			},
			iterations: 10,
		},
		{
			name: "map key mismatch",
			tasks: map[string]*Task{
				"wrong": {ID: "A", Duration: 1},
			},
			iterations: 10,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := RunMonteCarlo(context.Background(), tt.tasks, tt.iterations, 1)
			if result.Valid {
				t.Fatal("RunMonteCarlo returned valid result for invalid input")
			}
			if result.Error == "" {
				t.Fatal("RunMonteCarlo did not include an error message")
			}
		})
	}
}

// TestRunMonteCarloClampsWorkers verifies that an oversized worker count is
// clamped rather than spawning that many goroutines. Results stay valid and
// the reported worker count never exceeds the cap.
func TestRunMonteCarloClampsWorkers(t *testing.T) {
	tasks := map[string]*Task{
		"A": {ID: "A", Duration: 2},
		"B": {ID: "B", Duration: 3, Precedents: []string{"A"}},
	}
	result := RunMonteCarlo(context.Background(), tasks, 500, 1_000_000)
	if !result.Valid {
		t.Fatalf("RunMonteCarlo failed: %s", result.Error)
	}
	if result.Workers > maxMonteCarloWorkers {
		t.Fatalf("workers = %d, want <= %d", result.Workers, maxMonteCarloWorkers)
	}
}

// TestRunMonteCarloMemoryDoesNotGrowWithTheSamples holds the simulation to a
// fixed amount of sample memory (MR-1, docs/design/resource-resilience.md).
// Keeping every sampled duration would take 80 MB here, and 4 GB for 50,000
// tasks at the editor's 10,000 runs.
func TestRunMonteCarloMemoryDoesNotGrowWithTheSamples(t *testing.T) {
	const (
		tasks      = 1000
		iterations = 10_000
		limit      = 40 << 20
	)
	network := benchmarkMonteCarloSchedule(tasks)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	result := RunMonteCarlo(context.Background(), network, iterations, 4)
	runtime.ReadMemStats(&after)
	if !result.Valid {
		t.Fatalf("simulation refused: %s", result.Error)
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > limit {
		t.Fatalf("simulating %d tasks %d times allocated %d bytes, want at most %d", tasks, iterations, allocated, limit)
	}
}

// TestRunMonteCarloPercentilesAreExactPastOneBatch compares each task's
// duration percentiles with ones taken from every sample at once, on a
// simulation whose samples do not fit in one batch. The network mixes every
// distribution with fixed durations, which draw no random numbers.
func TestRunMonteCarloPercentilesAreExactPastOneBatch(t *testing.T) {
	t.Parallel()
	const iterations = maxMonteCarloIterations
	network := equivalenceNetwork(31, 120)
	result := RunMonteCarlo(context.Background(), network, iterations, 0)
	if !result.Valid {
		t.Fatalf("simulation refused: %s", result.Error)
	}

	ids := slices.Sorted(maps.Keys(network))
	varying := 0
	samples := make([][]float64, len(ids))
	for k, id := range ids {
		samples[k] = make([]float64, iterations)
		if !network[id].DurationEstimate.Empty() {
			varying++
		}
	}
	if varying < 45 {
		t.Fatalf("only %d of %d tasks have an estimate; the samples may fit in one batch", varying, len(ids))
	}
	for i := range iterations {
		src := rand.NewPCG(monteCarloSeedA+uint64(i)*0x9e3779b97f4a7c15, monteCarloSeedB^uint64(i))
		for k, id := range ids {
			samples[k][i] = sampleDuration(network[id], src)
		}
	}
	for k, id := range ids {
		want := [3]float64{
			referencePercentile(samples[k], 0.50),
			referencePercentile(samples[k], 0.80),
			referencePercentile(samples[k], 0.90),
		}
		if got := result.DurationPercentiles[id]; got != want {
			t.Errorf("task %s: percentiles = %v, want %v", id, got, want)
		}
	}
}

// stopAtCheck is a context that ends when it has been asked n times whether
// it has, so a test can stop a simulation at a chosen point.
type stopAtCheck struct {
	context.Context
	n, checks atomic.Int64
}

func (c *stopAtCheck) Err() error {
	if c.checks.Add(1) > c.n.Load() {
		return context.Canceled
	}
	return nil
}

func TestRunMonteCarloStopsWhereverItIs(t *testing.T) {
	t.Parallel()
	// 30 varying tasks at this many iterations take two batches, so the
	// simulation goes through every one of its stages.
	const iterations = maxMonteCarloIterations
	network := benchmarkMonteCarloSchedule(30)
	run := func(n int64, workers int) (SimResult, int64) {
		ctx := &stopAtCheck{Context: context.Background()}
		ctx.n.Store(n)
		return RunMonteCarlo(ctx, network, iterations, workers), ctx.checks.Load()
	}
	full, total := run(math.MaxInt64, 1)
	if !full.Valid {
		t.Fatalf("simulation refused: %s", full.Error)
	}
	if total < 2*iterations {
		t.Fatalf("the simulation asked %d times whether to stop, want at least once an iteration in both passes", total)
	}
	for _, n := range []int64{0, 1, iterations / 2, iterations + 10, iterations + iterations/2, total - 1} {
		for _, workers := range []int{1, 4} {
			got, checks := run(n, workers)
			if got.Valid || got.Error == "" {
				t.Errorf("stopped at check %d with %d workers: valid = %v, error = %q; want a refusal", n, workers, got.Valid, got.Error)
			}
			if len(got.FinishCDF)+len(got.CriticalPathFrequency)+len(got.DurationPercentiles)+len(got.TornadoDrivers) != 0 || got.P50 != 0 {
				t.Errorf("stopped at check %d with %d workers: got part of a result: %+v", n, workers, got)
			}
			// Each worker asks once more and leaves; the caller asks once.
			if late := checks - n; late > int64(workers)+1 {
				t.Errorf("stopped at check %d with %d workers: %d more checks followed", n, workers, late)
			}
		}
	}
}

// TestMonteCarloMemoryCoversWhatAWorkerAllocates compares the estimate with
// what the runtime counts for the workers added to one simulation. A field
// or a list added to a worker's copy of the network and left out of the
// estimate would let a simulation use more memory than it was allowed.
func TestMonteCarloMemoryCoversWhatAWorkerAllocates(t *testing.T) {
	const added = 4
	for _, perTask := range []int{0, 1, 3} {
		tasks := make(map[string]*Task)
		links := 0
		for i := range 5000 {
			task := &Task{ID: fmt.Sprintf("T%05d", i), Duration: 2}
			for back := 1; back <= perTask && back <= i; back++ {
				task.Links = append(task.Links, Link{Pred: fmt.Sprintf("T%05d", i-back), Type: FinishToStart})
				links++
			}
			tasks[task.ID] = task
		}
		allocated := func(workers int) uint64 {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			if r := RunMonteCarlo(context.Background(), tasks, 10, workers); !r.Valid {
				t.Fatalf("simulation refused: %s", r.Error)
			}
			runtime.ReadMemStats(&after)
			return after.TotalAlloc - before.TotalAlloc
		}
		allocated(1) // the first run may allocate what later ones reuse
		got := (allocated(1+added) - allocated(1)) / added
		_, estimate := MonteCarloMemory(len(tasks), links, 10)
		if estimate < got*99/100 || estimate > got*115/100 {
			t.Errorf("%d links per task: estimated %d bytes a worker, allocated %d", perTask, estimate, got)
		}
	}
}

// The samples stop growing at one batch, however many tasks there are.
func TestMonteCarloMemorySharedByWorkers(t *testing.T) {
	for _, tc := range []struct {
		tasks, iterations int
		want              uint64
	}{
		{0, 0, 0},
		{10, 100, 10*100*8 + 100*32},
		{50_000, 10_000, 16<<20 + 10_000*32},
		{2_500_000, 100_000, 16<<20 + 100_000*32},
		{10, -1, 0},                                  // refused by the simulation itself
		{10, math.MaxInt, 10*100_000*8 + 100_000*32}, // likewise
	} {
		if got, _ := MonteCarloMemory(tc.tasks, 0, tc.iterations); got != tc.want {
			t.Errorf("%d tasks, %d iterations: %d bytes, want %d", tc.tasks, tc.iterations, got, tc.want)
		}
	}
}
