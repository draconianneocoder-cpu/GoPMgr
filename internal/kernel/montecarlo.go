// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package kernel

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"gonum.org/v1/gonum/stat/distuv"
)

const (
	MonteCarloTriangular DistributionName = "triangular"
	MonteCarloBetaPERT   DistributionName = "beta-pert"
	MonteCarloNormal     DistributionName = "normal"

	monteCarloSeedA uint64 = 0x504d466f72676531
	monteCarloSeedB uint64 = 0x6b65726e656c4d43

	// maxMonteCarloIterations bounds a single simulation. The finish and the
	// generator state of every run are kept, and time grows with the number
	// of runs, so an unbounded value from a caller would exhaust memory or
	// never end. The GUI already clamps to 10,000; this backend ceiling is
	// the real guard for any caller (a compromised webview) that does not.
	maxMonteCarloIterations = 100_000

	// monteCarloBatchSamples is how many sampled durations are held at once
	// (16 MiB). Every sample of every task would take 8 bytes x tasks x
	// iterations: 4 GB for 50,000 tasks run 10,000 times. A batch is a block
	// size, not a limit: a larger simulation takes more batches and gives
	// the same results.
	monteCarloBatchSamples = 2 << 20

	// maxMonteCarloWorkers caps the goroutine fan-out. Results are
	// deterministic per iteration index regardless of worker count, so
	// clamping is invisible; it only prevents a huge `workers` argument from
	// spawning that many goroutines.
	maxMonteCarloWorkers = 128
)

// DistributionName names a supported Monte Carlo duration
// distribution.
type DistributionName string

// DurationEstimate is a three-point duration estimate for
// probabilistic scheduling. Optimistic, MostLikely, and Pessimistic
// are working-day durations. Distribution defaults to triangular.
type DurationEstimate struct {
	Optimistic   float64          `json:"optimistic,omitempty"`
	MostLikely   float64          `json:"most_likely,omitempty"`
	Pessimistic  float64          `json:"pessimistic,omitempty"`
	Distribution DistributionName `json:"distribution,omitempty"`
}

// Empty reports whether the estimate should fall back to Task.Duration.
func (e DurationEstimate) Empty() bool {
	return e.Optimistic == 0 && e.MostLikely == 0 && e.Pessimistic == 0 && e.Distribution == ""
}

// ProbabilityPoint is one cumulative probability point for a sampled
// finish-day curve.
type ProbabilityPoint struct {
	Day         float64 `json:"day"`
	Probability float64 `json:"probability"`
}

// TornadoDriver ranks a task's schedule-risk contribution for compact
// tornado chart rendering.
type TornadoDriver struct {
	TaskID            string  `json:"task_id"`
	TaskTitle         string  `json:"task_title,omitempty"`
	CriticalFrequency float64 `json:"critical_frequency"`
	P50Duration       float64 `json:"p50_duration"`
	P80Duration       float64 `json:"p80_duration"`
	P90Duration       float64 `json:"p90_duration"`
	DurationSpread    float64 `json:"duration_spread"`
	Score             float64 `json:"score"`
}

// SimResult is the output of a Monte Carlo schedule simulation. P50,
// P80, and P90 are finish-day percentiles. FinishCDF stores a compact
// cumulative finish-day curve for S-curve rendering. DurationPercentiles stores
// each task's sampled P50/P80/P90 durations in that order. TornadoDrivers ranks
// the top schedule-risk drivers by critical-path frequency multiplied by
// P90-P50 duration spread.
type SimResult struct {
	Valid                 bool                  `json:"valid"`
	Error                 string                `json:"error,omitempty"`
	Iterations            int                   `json:"iterations"`
	Workers               int                   `json:"workers"`
	P50                   float64               `json:"p50"`
	P80                   float64               `json:"p80"`
	P90                   float64               `json:"p90"`
	FinishCDF             []ProbabilityPoint    `json:"finish_cdf"`
	CriticalPathFrequency map[string]float64    `json:"critical_path_frequency"`
	DurationPercentiles   map[string][3]float64 `json:"duration_percentiles"`
	TornadoDrivers        []TornadoDriver       `json:"tornado_drivers"`
}

// RunMonteCarlo samples task durations, runs CPM for each sampled
// network, and aggregates finish percentiles plus critical-path
// frequency. A task whose levelled split the schedule uses works its split
// days in each run (splitFinish). Sampling is deterministic by iteration index, so results
// are stable regardless of worker count.
//
// When ctx ends, every worker finishes the iteration it is on and the
// result is refused: a simulation gives all of its results or none.
func RunMonteCarlo(ctx context.Context, tasks map[string]*Task, iterations int, workers int) SimResult {
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	if workers < 1 {
		workers = 1
	}
	if workers > iterations && iterations > 0 {
		workers = iterations
	}
	if workers > maxMonteCarloWorkers {
		workers = maxMonteCarloWorkers
	}

	taskIDs, err := validateMonteCarloInputs(tasks, iterations)
	if err != nil {
		return refusedSimulation(iterations, workers, err)
	}
	if len(taskIDs) == 0 {
		result := newSimResult(iterations, workers)
		result.Valid = true
		return result
	}
	result, err := simulate(ctx, tasks, taskIDs, iterations, workers)
	if err != nil {
		return refusedSimulation(iterations, workers, fmt.Errorf("monte carlo: stopped: %w", err))
	}
	return result
}

// MonteCarloMemory estimates the bytes RunMonteCarlo allocates to simulate a
// network, above the network itself: what every worker shares, and what each
// adds. It counts the samples, the random states and each worker's copy of
// the network, not the results, which are kept for every task once.
func MonteCarloMemory(tasks, links, iterations int) (shared, perWorker uint64) {
	t := uint64(max(tasks, 0))
	l := uint64(max(links, 0))
	n := uint64(min(max(iterations, 0), maxMonteCarloIterations))
	const float = 8
	// Each iteration has a finish, a repeated fixed duration and a state.
	shared = min(t*n, monteCarloBatchSamples)*float + n*(2*float+uint64(reflect.TypeFor[rand.PCG]().Size()))
	// monteCarloWorker.clone and cpmPlan.clone: the task, a pointer to it in
	// the plan's order and in clones, its count, its lists of links in and
	// out, and each link in both.
	perWorker = t*uint64(reflect.TypeFor[Task]().Size()+2*reflect.TypeFor[*Task]().Size()+reflect.TypeFor[int]().Size()+2*reflect.TypeFor[[]cpmLink]().Size()) +
		l*uint64(2*reflect.TypeFor[cpmLink]().Size())
	return shared, perWorker
}

func newSimResult(iterations, workers int) SimResult {
	return SimResult{
		Iterations:            iterations,
		Workers:               workers,
		CriticalPathFrequency: map[string]float64{},
		DurationPercentiles:   map[string][3]float64{},
	}
}

func refusedSimulation(iterations, workers int, reason error) SimResult {
	result := newSimResult(iterations, workers)
	result.Error = reason.Error()
	return result
}

// simulate runs a simulation of checked inputs, or returns ctx's error.
func simulate(ctx context.Context, tasks map[string]*Task, taskIDs []string, iterations, workers int) (SimResult, error) {
	if err := ctx.Err(); err != nil {
		return SimResult{}, err
	}
	// Only a task whose estimate varies needs its samples kept; any other
	// takes the same duration in every run and draws no random numbers.
	var varying []int
	for k, id := range taskIDs {
		if durationVaries(tasks[id]) {
			varying = append(varying, k)
		}
	}
	batch := newMonteCarloBatch(tasks, taskIDs, varying, iterations)

	// Each iteration writes only its own slots, so workers share finishes
	// and the batch without locking. Critical-path counts are kept per
	// worker and summed after every worker has finished.
	finishes := make([]float64, iterations)
	sims := make([]*monteCarloWorker, workers)
	sims[0] = newMonteCarloWorker(tasks, taskIDs)
	for w := range sims[1:] {
		if err := ctx.Err(); err != nil {
			return SimResult{}, err
		}
		sims[w+1] = sims[0].clone()
	}
	if err := forEachOnWorkers(ctx, workers, iterations, func(w, iteration int) {
		finishes[iteration] = sims[w].run(iteration, batch)
	}); err != nil {
		return SimResult{}, err
	}

	result := newSimResult(iterations, workers)
	sort.Float64s(finishes)
	result.P50 = sortedPercentile(finishes, 0.50)
	result.P80 = sortedPercentile(finishes, 0.80)
	result.P90 = sortedPercentile(finishes, 0.90)
	result.FinishCDF = finishCDF(finishes)
	for k, id := range taskIDs {
		critical := 0
		for _, sim := range sims {
			critical += sim.criticalCounts[k]
		}
		result.CriticalPathFrequency[id] = float64(critical) / float64(iterations)
	}

	// A fixed duration's percentiles are taken from samples like any other
	// task's, so that they are interpolated and rounded alike.
	fixed := map[float64][3]float64{}
	same := make([]float64, iterations)
	for _, id := range taskIDs {
		if durationVaries(tasks[id]) {
			continue
		}
		duration := sampleDuration(tasks[id], nil)
		percentiles, ok := fixed[duration]
		if !ok {
			for i := range same {
				same[i] = duration
			}
			percentiles = durationPercentiles(same)
			fixed[duration] = percentiles
		}
		result.DurationPercentiles[id] = percentiles
	}

	// The main pass filled the first batch; each later one is drawn again.
	for {
		percentiles := make([][3]float64, len(batch.samples))
		if err := forEachOnWorkers(ctx, workers, len(batch.samples), func(_, i int) {
			sort.Float64s(batch.samples[i])
			percentiles[i] = durationPercentiles(batch.samples[i])
		}); err != nil {
			return SimResult{}, err
		}
		for i, k := range batch.tasks() {
			result.DurationPercentiles[taskIDs[k]] = percentiles[i]
		}
		if !batch.next() {
			break
		}
		if err := forEachOnWorkers(ctx, workers, iterations, func(_, iteration int) { batch.draw(iteration) }); err != nil {
			return SimResult{}, err
		}
	}
	result.TornadoDrivers = tornadoDrivers(taskIDs, result.CriticalPathFrequency, result.DurationPercentiles)
	for i := range result.TornadoDrivers {
		result.TornadoDrivers[i].TaskTitle = tasks[result.TornadoDrivers[i].TaskID].Title
	}
	result.Valid = true
	return result, nil
}

func validateMonteCarloInputs(tasks map[string]*Task, iterations int) ([]string, error) {
	if iterations <= 0 {
		return nil, fmt.Errorf("monte carlo: iterations must be positive")
	}
	if iterations > maxMonteCarloIterations {
		return nil, fmt.Errorf("monte carlo: iterations %d exceeds maximum %d", iterations, maxMonteCarloIterations)
	}
	ids := make([]string, 0, len(tasks))
	for id, task := range tasks {
		if task == nil {
			return nil, fmt.Errorf("monte carlo: task %q is nil", id)
		}
		if task.ID == "" {
			return nil, fmt.Errorf("monte carlo: task key %q has empty task id", id)
		}
		if task.ID != id {
			return nil, fmt.Errorf("monte carlo: task key %q does not match task id %q", id, task.ID)
		}
		if task.Duration < 0 {
			return nil, fmt.Errorf("monte carlo: task %q has negative duration", task.ID)
		}
		if err := validateDurationEstimate(task); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if err := checkTaskLimits(tasks); err != nil {
		return nil, fmt.Errorf("monte carlo: %w", err)
	}
	if _, ok := topoSort(tasks); !ok {
		return nil, fmt.Errorf("monte carlo: task graph contains a cycle")
	}
	return ids, nil
}

func validateDurationEstimate(task *Task) error {
	e := task.DurationEstimate
	if e.Empty() {
		return nil
	}
	distribution := normalizedDistribution(e.Distribution)
	switch distribution {
	case MonteCarloTriangular, MonteCarloBetaPERT, MonteCarloNormal:
	default:
		return fmt.Errorf("monte carlo: task %q has unsupported distribution %q", task.ID, e.Distribution)
	}
	if e.Optimistic < 0 || e.MostLikely < 0 || e.Pessimistic < 0 {
		return fmt.Errorf("monte carlo: task %q has negative duration estimate", task.ID)
	}
	if e.Optimistic > e.MostLikely || e.MostLikely > e.Pessimistic {
		return fmt.Errorf("monte carlo: task %q estimate must satisfy optimistic <= most likely <= pessimistic", task.ID)
	}
	return nil
}

// forEachOnWorkers calls fn(w, i) once for every i below n, on goroutines
// numbered w below workers. It returns when none is still running: nil if
// every call was made, or ctx's error if ctx ended first.
func forEachOnWorkers(ctx context.Context, workers, n int, fn func(w, i int)) error {
	var (
		next atomic.Int64
		wg   sync.WaitGroup
	)
	for w := range min(workers, n) {
		wg.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				fn(w, i)
			}
		})
	}
	wg.Wait()
	return ctx.Err()
}

// monteCarloBatch holds the sampled durations of as many varying tasks as
// monteCarloBatchSamples allows, and moves through the rest a batch at a
// time. An iteration draws its tasks in order from one generator, so its
// saved generator state is all that is needed to go on drawing where the
// batch before it stopped, with the values the simulation used.
type monteCarloBatch struct {
	originals []*Task     // by taskIDs index
	varying   []int       // taskIDs indexes of every varying task, ascending
	first     int         // the batch is varying[first : first+len(samples)]
	samples   [][]float64 // by position in the batch, then iteration
	states    []rand.PCG  // by iteration, after its last draw; nil if one batch holds all
}

func newMonteCarloBatch(tasks map[string]*Task, taskIDs []string, varying []int, iterations int) *monteCarloBatch {
	b := &monteCarloBatch{originals: make([]*Task, len(taskIDs)), varying: varying}
	for k, id := range taskIDs {
		b.originals[k] = tasks[id]
	}
	size := min(len(varying), max(1, monteCarloBatchSamples/iterations))
	b.samples = make([][]float64, size)
	for i := range b.samples {
		b.samples[i] = make([]float64, iterations)
	}
	if size < len(varying) {
		b.states = make([]rand.PCG, iterations)
	}
	return b
}

// tasks gives the taskIDs indexes of the tasks in the batch.
func (b *monteCarloBatch) tasks() []int {
	return b.varying[b.first : b.first+len(b.samples)]
}

// next moves to the tasks after the batch, whose samples must then be
// drawn, and reports whether there are any.
func (b *monteCarloBatch) next() bool {
	b.first += len(b.samples)
	b.samples = b.samples[:min(len(b.samples), len(b.varying)-b.first)]
	return len(b.samples) > 0
}

// draw fills one iteration's samples from where its generator stopped.
func (b *monteCarloBatch) draw(iteration int) {
	src := b.states[iteration]
	for i, k := range b.tasks() {
		b.samples[i][iteration] = sampleDuration(b.originals[k], &src)
	}
	b.states[iteration] = src
}

// monteCarloWorker reruns the schedule pass on its own copy of the
// network. The copy and its plan are built once; each iteration only sets
// new durations, because the pass recomputes every output from them.
type monteCarloWorker struct {
	originals      []*Task // by taskIDs index, for sampling
	clones         []*Task // by taskIDs index, scheduled each iteration
	positions      []int   // by taskIDs index, the clone's place in plan.order
	plan           *cpmPlan
	criticalCounts []int // by taskIDs index
	splits         []monteCarloSplit
}

// monteCarloSplit is a task the schedule runs split (levelled split days
// kept in PlannedWorkSegments): its taskIDs index and its working days
// counted from its start, ascending.
type monteCarloSplit struct {
	k    int
	days []int
}

// monteCarloSplits finds the tasks whose saved split the schedule uses,
// by RebuildSplitDays' rule on the network scheduled with its planned
// durations, so that at the planned durations every run finishes when the
// schedule does (owner decision 2026-11-24, "follow the split days"). It
// schedules sim's copy, which must not have run an iteration yet; each
// iteration recomputes every result from the sampled durations.
func monteCarloSplits(sim *monteCarloWorker) []monteCarloSplit {
	if !slices.ContainsFunc(sim.clones, func(t *Task) bool { return len(t.PlannedWorkSegments) > 0 }) {
		return nil
	}
	sim.plan.run()
	var out []monteCarloSplit
	for k, t := range sim.clones {
		days, ok := splitDays(t)
		if !ok {
			continue
		}
		start := int(math.Round(t.ES))
		rel := make([]int, len(days))
		for i, d := range days {
			rel[i] = d - start
		}
		out = append(out, monteCarloSplit{k: k, days: rel})
	}
	return out
}

// splitFinish is when a split task starting at es with a sampled duration
// finishes: it works its split days in order, a whole day each as
// levelling books them, so a duration of up to len(days) ends with the
// split day it reaches; longer work continues right after the last split
// day for the rest.
func splitFinish(es, duration float64, days []int) float64 {
	if !(duration > 0) {
		return es
	}
	n := len(days)
	if reached := int(math.Ceil(duration - 1e-9)); reached <= n {
		return es + float64(days[max(reached, 1)-1]+1)
	}
	return es + float64(days[n-1]+1) + duration - float64(n)
}

func newMonteCarloWorker(tasks map[string]*Task, taskIDs []string) *monteCarloWorker {
	sim := &monteCarloWorker{
		originals:      make([]*Task, len(taskIDs)),
		clones:         make([]*Task, len(taskIDs)),
		positions:      make([]int, len(taskIDs)),
		criticalCounts: make([]int, len(taskIDs)),
	}
	network := make(map[string]*Task, len(taskIDs))
	index := make(map[string]int, len(taskIDs))
	for k, id := range taskIDs {
		sim.originals[k] = tasks[id]
		sim.clones[k] = cloneTaskForSimulation(tasks[id])
		network[id] = sim.clones[k]
		index[id] = k
	}
	// validateMonteCarloInputs has already rejected a cyclic network.
	sim.plan, _ = newCPMPlan(network)
	for i, t := range sim.plan.order {
		sim.positions[index[t.ID]] = i
	}
	sim.splits = monteCarloSplits(sim) // needs the planned durations
	// A task that does not vary takes the same duration in every run.
	for k, original := range sim.originals {
		if !durationVaries(original) {
			sim.clones[k].Duration = sampleDuration(original, nil)
		}
	}
	return sim
}

// clone returns a worker with its own copy of the network and its own
// counts, sharing what no run changes. sim must not have counted a run.
func (sim *monteCarloWorker) clone() *monteCarloWorker {
	out := *sim
	out.plan = sim.plan.clone()
	out.clones = make([]*Task, len(sim.clones))
	for k, i := range sim.positions {
		out.clones[k] = out.plan.order[i]
	}
	out.criticalCounts = make([]int, len(sim.criticalCounts))
	return &out
}

// run samples and schedules one iteration, records the sampled durations
// of the first batch's tasks, counts critical tasks, and returns the
// project finish. Sampling depends only on the iteration index, so the
// result does not depend on which worker runs it.
func (sim *monteCarloWorker) run(iteration int, batch *monteCarloBatch) float64 {
	// #nosec G115 -- iteration is bounded [0, maxMonteCarloIterations] by
	// validateMonteCarloInputs, so the int->uint64 conversion cannot
	// overflow; and this seeds a statistical PRNG, not a security boundary.
	src := rand.NewPCG(monteCarloSeedA+uint64(iteration)*0x9e3779b97f4a7c15, monteCarloSeedB^uint64(iteration))
	for i, k := range batch.varying {
		if i == len(batch.samples) {
			batch.states[iteration] = *src
		}
		duration := sampleDuration(sim.originals[k], src)
		sim.clones[k].Duration = duration
		if i < len(batch.samples) {
			batch.samples[i][iteration] = duration
		}
	}
	sim.plan.run()
	for _, split := range sim.splits {
		task := sim.clones[split.k]
		task.EF = splitFinish(task.ES, task.Duration, split.days)
	}
	finish := 0.0
	for k, task := range sim.clones {
		if task.EF > finish {
			finish = task.EF
		}
		if task.IsCritical {
			sim.criticalCounts[k]++
		}
	}
	return finish
}

func cloneTaskForSimulation(original *Task) *Task {
	task := *original
	task.Precedents = append([]string(nil), original.Precedents...)
	task.Links = append([]Link(nil), original.Links...)
	task.Assignments = append([]Assignment(nil), original.Assignments...)
	return &task
}

// durationVaries reports whether sampleDuration draws a random number for
// the task.
func durationVaries(task *Task) bool {
	e := task.DurationEstimate
	return !e.Empty() && e.Optimistic != e.Pessimistic
}

func sampleDuration(task *Task, src rand.Source) float64 {
	e := task.DurationEstimate
	if e.Empty() {
		return task.Duration
	}
	if e.Optimistic == e.Pessimistic {
		return e.Optimistic
	}

	switch normalizedDistribution(e.Distribution) {
	case MonteCarloBetaPERT:
		scale := e.Pessimistic - e.Optimistic
		alpha := 1 + 4*((e.MostLikely-e.Optimistic)/scale)
		beta := 1 + 4*((e.Pessimistic-e.MostLikely)/scale)
		sample := distuv.Beta{Alpha: alpha, Beta: beta, Src: src}.Rand()
		return e.Optimistic + sample*scale
	case MonteCarloNormal:
		sigma := (e.Pessimistic - e.Optimistic) / 6
		sample := distuv.Normal{Mu: e.MostLikely, Sigma: sigma, Src: src}.Rand()
		return clamp(sample, e.Optimistic, e.Pessimistic)
	default:
		return distuv.NewTriangle(e.Optimistic, e.Pessimistic, e.MostLikely, src).Rand()
	}
}

func normalizedDistribution(name DistributionName) DistributionName {
	normalized := DistributionName(strings.ToLower(strings.TrimSpace(string(name))))
	if normalized == "" {
		return MonteCarloTriangular
	}
	return normalized
}

// sortedPercentile interpolates the q-quantile of values, which must be
// sorted in ascending order. Each product is converted to float64 so that it
// is rounded by itself: otherwise the compiler may fuse it with the sum on
// some processors, differently in each place it inlines this, and equal
// samples give percentiles that differ in the last digit.
func sortedPercentile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	position := float64(q * float64(len(sorted)-1))
	lower := int(math.Floor(position))
	upper := int(math.Ceil(position))
	if lower == upper {
		return sorted[lower]
	}
	weight := position - float64(lower)
	return float64(sorted[lower]*(1-weight)) + float64(sorted[upper]*weight)
}

// durationPercentiles gives the P50, P80 and P90 of sorted samples.
func durationPercentiles(sorted []float64) [3]float64 {
	return [3]float64{
		sortedPercentile(sorted, 0.50),
		sortedPercentile(sorted, 0.80),
		sortedPercentile(sorted, 0.90),
	}
}

// finishCDF expects finishes sorted in ascending order.
func finishCDF(finishes []float64) []ProbabilityPoint {
	const points = 21
	if len(finishes) == 0 {
		return nil
	}
	curve := make([]ProbabilityPoint, 0, points)
	for i := 0; i < points; i++ {
		probability := float64(i) / float64(points-1)
		curve = append(curve, ProbabilityPoint{
			Day:         sortedPercentile(finishes, probability),
			Probability: probability,
		})
	}
	return curve
}

func tornadoDrivers(taskIDs []string, frequencies map[string]float64, durations map[string][3]float64) []TornadoDriver {
	const maxDrivers = 10

	drivers := make([]TornadoDriver, 0, len(taskIDs))
	for _, id := range taskIDs {
		duration := durations[id]
		spread := duration[2] - duration[0]
		frequency := frequencies[id]
		drivers = append(drivers, TornadoDriver{
			TaskID:            id,
			CriticalFrequency: frequency,
			P50Duration:       duration[0],
			P80Duration:       duration[1],
			P90Duration:       duration[2],
			DurationSpread:    spread,
			Score:             frequency * spread,
		})
	}
	sort.SliceStable(drivers, func(i, j int) bool {
		if drivers[i].Score != drivers[j].Score {
			return drivers[i].Score > drivers[j].Score
		}
		if drivers[i].CriticalFrequency != drivers[j].CriticalFrequency {
			return drivers[i].CriticalFrequency > drivers[j].CriticalFrequency
		}
		if drivers[i].DurationSpread != drivers[j].DurationSpread {
			return drivers[i].DurationSpread > drivers[j].DurationSpread
		}
		return drivers[i].TaskID < drivers[j].TaskID
	})
	if len(drivers) > maxDrivers {
		return drivers[:maxDrivers]
	}
	return drivers
}

func clamp(value, low, high float64) float64 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
