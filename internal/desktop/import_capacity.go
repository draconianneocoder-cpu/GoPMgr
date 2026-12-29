// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math"
	randv2 "math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"strings"
	"sync"
	"time"

	"gopmgr/internal/crypto"
	"gopmgr/internal/db"
	"gopmgr/internal/export"
	"gopmgr/internal/privatefs"
	"gopmgr/internal/sysmem"
)

// The import-capacity measurement (owner decision 2026-12-01) imports
// synthetic schedules of a few sizes through the real import path into a
// throwaway encrypted database, measures the Go process's peak memory and
// the time each takes, and recommends task limits from the computer's
// memory. It measures importing only: opening and drawing a chart happens
// in the WebView's own process, and editing at these sizes is not
// qualified (ARC-05, DEC-HARDWARE).

// capacitySizes are the schedules measured, smallest first. Each is
// measured capacityRuns times and the higher reading of each is used: the
// heap peak of the same import varied by up to 1.8 times between runs.
var capacitySizes = []int{10_000, 20_000, 40_000}

const capacityRuns = 2

const (
	// capacityRecommendedShare and capacityUpperShare are the shares of
	// installed memory an import may use for the recommended and upper
	// limits; capacityRecommendedAvail and capacityUpperAvail cap them at
	// a share of the memory the system says is available, where known.
	capacityRecommendedShare = 0.25
	capacityUpperShare       = 0.40
	capacityRecommendedAvail = 0.50
	capacityUpperAvail       = 0.75
	// capacityExtrapolation is how far beyond the largest measured size a
	// limit may be recommended.
	capacityExtrapolation = 10
	// capacitySuperlinear is the rise in cost per task, from the smallest
	// to the largest size, above which costs are treated as growing faster
	// than the schedule and nothing beyond the measured size is offered.
	capacitySuperlinear = 1.20
	// capacityProbeShare is the most of the memory (available, else
	// installed) the next measured size may be projected to use; above it
	// the measurement stops rather than strain the computer.
	capacityProbeShare = 0.10
	// capacityProbeSeconds stops the measurement after a size this slow.
	capacityProbeSeconds = 10
	// capacitySlowSeconds marks a step whose estimated import is slow.
	capacitySlowSeconds = 300
)

// CapacitySampleWire is one measured import.
type CapacitySampleWire struct {
	Tasks     int     `json:"tasks"`
	PeakBytes uint64  `json:"peak_bytes"`
	Seconds   float64 `json:"seconds"`
}

// CapacityStepWire is one task limit the measurement offers.
type CapacityStepWire struct {
	Tasks int `json:"tasks"`
	// Band is "recommended" (within the recommended share of memory) or
	// "upper" (between that and the upper share; needs the warning).
	Band             string  `json:"band"`
	EstimatedSeconds float64 `json:"estimated_seconds"`
	EstimatedBytes   uint64  `json:"estimated_bytes"`
	Slow             bool    `json:"slow"`
}

// CapacityReportWire is the measurement and its recommendations.
type CapacityReportWire struct {
	MeasuredAt           string               `json:"measured_at"`
	OS                   string               `json:"os"`
	Arch                 string               `json:"arch"`
	CPUs                 int                  `json:"cpus"`
	TotalMemoryBytes     uint64               `json:"total_memory_bytes"`
	AvailableMemoryBytes uint64               `json:"available_memory_bytes"`
	AvailableKnown       bool                 `json:"available_known"`
	Samples              []CapacitySampleWire `json:"samples"`
	// StoppedEarly names why fewer sizes were measured: "memory" or "time".
	StoppedEarly     string  `json:"stopped_early"`
	BytesPerTask     uint64  `json:"bytes_per_task"`
	SecondsPerTask   float64 `json:"seconds_per_task"`
	Superlinear      bool    `json:"superlinear"`
	ExtrapolationCap int     `json:"extrapolation_cap"`
	RecommendedTasks int     `json:"recommended_tasks"`
	UpperTasks       int     `json:"upper_tasks"`
	// BelowDefault: the recommendation is under the default limit. The
	// default is not lowered.
	BelowDefault bool               `json:"below_default"`
	Steps        []CapacityStepWire `json:"steps"`
}

func floorStep(n float64) int {
	if n <= 0 || math.IsNaN(n) {
		return 0
	}
	step := export.MSPDITaskLimitStep
	if n >= float64(export.MaxMSPDITaskLimit) {
		return export.MaxMSPDITaskLimit
	}
	return int(n) / step * step
}

// recommendImportLimits turns measured samples and the computer's memory
// into limits. It uses the worst cost per task of any size, not a fitted
// slope, and offers nothing measured beyond capacityExtrapolation times the
// largest size, or beyond that size when costs grow faster than the
// schedule.
func recommendImportLimits(samples []CapacitySampleWire, mem sysmem.Info) CapacityReportWire {
	r := CapacityReportWire{
		TotalMemoryBytes: mem.Total, AvailableMemoryBytes: mem.Available, AvailableKnown: mem.AvailableKnown,
		Samples: samples,
	}
	// A reading of no memory or no time is not a measurement: recommend
	// nothing rather than a limit with no basis.
	usable := len(samples) > 0 && mem.Total > 0
	for _, s := range samples {
		if s.Tasks <= 0 || s.PeakBytes == 0 || s.Seconds <= 0 {
			usable = false
		}
	}
	if !usable {
		r.BelowDefault = true
		return r
	}
	sizes := worstBySize(samples)
	var worstMem, worstTime float64
	for _, w := range sizes {
		worstMem = math.Max(worstMem, w.mem)
		worstTime = math.Max(worstTime, w.time)
	}
	largest := sizes[len(sizes)-1].tasks
	first, last := sizes[0], sizes[len(sizes)-1]
	r.Superlinear = len(sizes) > 1 && (last.mem > capacitySuperlinear*first.mem || last.time > capacitySuperlinear*first.time)
	r.BytesPerTask = uint64(math.Ceil(worstMem))
	r.SecondsPerTask = worstTime
	r.ExtrapolationCap = floorStep(float64(capacityExtrapolation * largest))
	if r.Superlinear {
		r.ExtrapolationCap = floorStep(float64(largest))
	}

	budget := func(share, availShare float64) float64 {
		b := share * float64(mem.Total)
		if mem.AvailableKnown {
			b = math.Min(b, availShare*float64(mem.Available))
		}
		return b
	}
	limit := func(b float64) int {
		if worstMem <= 0 {
			return r.ExtrapolationCap
		}
		return min(floorStep(b/worstMem), r.ExtrapolationCap)
	}
	r.RecommendedTasks = limit(budget(capacityRecommendedShare, capacityRecommendedAvail))
	r.UpperTasks = max(limit(budget(capacityUpperShare, capacityUpperAvail)), r.RecommendedTasks)
	r.BelowDefault = r.RecommendedTasks < export.DefaultMSPDITaskLimit

	for n := export.DefaultMSPDITaskLimit + export.MSPDITaskLimitStep; n <= r.UpperTasks; n += export.MSPDITaskLimitStep {
		band := "upper"
		if n <= r.RecommendedTasks {
			band = "recommended"
		}
		secs := worstTime * float64(n)
		r.Steps = append(r.Steps, CapacityStepWire{
			Tasks: n, Band: band, EstimatedSeconds: secs,
			EstimatedBytes: uint64(worstMem * float64(n)), Slow: secs > capacitySlowSeconds,
		})
	}
	return r
}

// sizeCost is the worst memory and time per task of one size's runs.
type sizeCost struct {
	tasks     int
	mem, time float64
	seconds   float64
}

// worstBySize gives, smallest size first, the worst reading of each size.
func worstBySize(samples []CapacitySampleWire) []sizeCost {
	var out []sizeCost
	for _, s := range samples {
		mem, secs := float64(s.PeakBytes)/float64(s.Tasks), s.Seconds
		if n := len(out); n > 0 && out[n-1].tasks == s.Tasks {
			out[n-1].mem = math.Max(out[n-1].mem, mem)
			out[n-1].seconds = math.Max(out[n-1].seconds, secs)
			out[n-1].time = out[n-1].seconds / float64(s.Tasks)
			continue
		}
		out = append(out, sizeCost{tasks: s.Tasks, mem: mem, seconds: secs, time: secs / float64(s.Tasks)})
	}
	return out
}

// measureCapacity measures sizes in order with run, stopping before a size
// whose projected peak would use more than capacityProbeShare of the
// memory, or after a size slower than capacityProbeSeconds.
func measureCapacity(sizes []int, mem sysmem.Info, run func(tasks int) (CapacitySampleWire, error)) (CapacityReportWire, error) {
	room := float64(mem.Total)
	if mem.AvailableKnown {
		room = float64(mem.Available)
	}
	var samples []CapacitySampleWire
	stopped := ""
	for i, n := range sizes {
		if i > 0 {
			measured := worstBySize(samples)
			worst := 0.0
			for _, w := range measured {
				worst = math.Max(worst, w.mem)
			}
			if worst*float64(n) > capacityProbeShare*room {
				stopped = "memory"
				break
			}
			if measured[len(measured)-1].seconds > capacityProbeSeconds {
				stopped = "time"
				break
			}
		}
		for range capacityRuns {
			s, err := run(n)
			if err != nil {
				return CapacityReportWire{}, err
			}
			samples = append(samples, s)
		}
	}
	r := recommendImportLimits(samples, mem)
	r.StoppedEarly = stopped
	return r, nil
}

// heapObjectsMetric is the Go heap held by objects, live or garbage not
// yet collected. It is what an import makes the heap grow to, including the
// garbage the collector lets build up before it runs, so no extra headroom
// factor is applied on top. Memory the SQLCipher engine allocates in C is
// not in it.
const heapObjectsMetric = "/memory/classes/heap/objects:bytes"

func heapObjectsBytes(sample []metrics.Sample) uint64 {
	metrics.Read(sample)
	return sample[0].Value.Uint64()
}

// measurePeak runs fn and returns the highest Go heap seen above the level
// before it, sampled every millisecond after a collection, and how long fn
// took.
func measurePeak(fn func() error) (uint64, time.Duration, error) {
	sample := []metrics.Sample{{Name: heapObjectsMetric}}
	runtime.GC()
	base := heapObjectsBytes(sample)
	var (
		peak = base
		wg   sync.WaitGroup
	)
	done := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		local := []metrics.Sample{{Name: heapObjectsMetric}}
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for {
			if v := heapObjectsBytes(local); v > peak {
				peak = v
			}
			select {
			case <-done:
				return
			case <-tick.C:
			}
		}
	}()
	start := time.Now()
	err := fn()
	elapsed := time.Since(start)
	close(done)
	wg.Wait() // the sampler has stopped writing peak
	peak = max(peak, heapObjectsBytes(sample))
	return peak - base, elapsed, err
}

// capacityStartDate is the throwaway project's start, so levelling delays
// are applied and scheduled as in a real import.
const capacityStartDate = "2026-01-05"

// synthMSPDI builds a reproducible schedule of n tasks: a layered acyclic
// network with two links to earlier tasks, two resource assignments per
// task, one resource per ten tasks, and a levelling delay on every tenth
// task, so the import takes its most expensive path.
func synthMSPDI(n int) []byte {
	// A fixed seed makes the test schedule reproducible; nothing secret.
	rng := randv2.New(randv2.NewPCG(2026, 12)) // #nosec G404 -- reproducible test data, not security
	resources := max(1, n/10)
	var b strings.Builder
	b.Grow(n * 420)
	fmt.Fprintf(&b, "<Project><Title>Capacity measurement</Title><StartDate>%sT08:00:00</StartDate><Tasks>", capacityStartDate)
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "<Task><UID>%d</UID><Name>Activity %d</Name><Duration>PT%dH0M0S</Duration>", i, i, 8*(1+rng.IntN(5)))
		if i%10 == 0 {
			b.WriteString("<LevelingDelay>4800</LevelingDelay><LevelingDelayFormat>7</LevelingDelayFormat>")
		}
		for k := 0; k < 2 && i > 1; k++ {
			lo := max(1, i-50)
			fmt.Fprintf(&b, "<PredecessorLink><PredecessorUID>%d</PredecessorUID><Type>1</Type></PredecessorLink>", lo+rng.IntN(i-lo))
		}
		b.WriteString("</Task>")
	}
	b.WriteString("</Tasks><Resources>")
	for r := 1; r <= resources; r++ {
		fmt.Fprintf(&b, "<Resource><UID>%d</UID><Name>Crew %d</Name></Resource>", r, r)
	}
	b.WriteString("</Resources><Assignments>")
	for i := 1; i <= n; i++ {
		for k := 0; k < 2; k++ {
			fmt.Fprintf(&b, "<Assignment><TaskUID>%d</TaskUID><ResourceUID>%d</ResourceUID><Units>0.5</Units></Assignment>", i, 1+rng.IntN(resources))
		}
	}
	b.WriteString("</Assignments></Project>")
	return []byte(b.String())
}

var capacityImportOptions = export.MSPDIImportOptions{
	IncludeDependencies: true, IncludeProgress: true, IncludeAssignments: true,
	IncludeConstraints: true, IncludeLevelingDelay: true,
}

// runCapacitySample imports a synthetic schedule of n tasks into a new
// encrypted database in a temporary folder, removed afterwards, and
// measures it. The file is built before measuring, so only the import
// counts.
func runCapacitySample(n int) (CapacitySampleWire, error) {
	dir, err := privatefs.MkdirTemp("", "gopmgr-capacity-")
	if err != nil {
		return CapacitySampleWire{}, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	key := make([]byte, crypto.DEKSize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return CapacitySampleWire{}, err
	}
	d, err := db.InitEncryptedDB(filepath.Join(dir, "measure.gopmgr"), key)
	if err != nil {
		return CapacitySampleWire{}, err
	}
	defer func() { _ = d.Close() }()
	if _, err := d.UpsertProject(db.Project{ID: "capacity", Name: "Capacity measurement", StartDate: capacityStartDate}); err != nil {
		return CapacitySampleWire{}, err
	}
	data := synthMSPDI(n)
	peak, elapsed, err := measurePeak(func() error {
		_, err := importMSPDIInto(d, data, capacityImportOptions, export.MSPDILimits{Tasks: export.MaxMSPDITaskLimit})
		return err
	})
	if err != nil {
		return CapacitySampleWire{}, fmt.Errorf("measuring %d tasks: %w", n, err)
	}
	return CapacitySampleWire{Tasks: n, PeakBytes: peak, Seconds: elapsed.Seconds()}, nil
}

// capacityRun, capacityMemory and capacitySupported are the measurement's
// seams for tests. Simulations read memory through capacityMemory too.
var (
	capacityRun       = runCapacitySample
	capacityMemory    = sysmem.Read
	capacitySupported = sysmem.Supported
)

// MeasureImportCapacity measures how large an MSPDI import this computer
// can take and recommends task limits. One runs at a time; the result is
// kept for this session only, as the basis for SetImportTaskLimit's
// "measured" source.
func (a *App) MeasureImportCapacity() (CapacityReportWire, error) {
	s := a.currentSession()
	if s.user == nil {
		return CapacityReportWire{}, errors.New("not signed in")
	}
	if !capacitySupported {
		return CapacityReportWire{}, errors.New("GoPMgr cannot read this computer's memory on this system, so it cannot measure it; set the limit by hand")
	}
	if !a.mspdiActivity.TryLock() {
		return CapacityReportWire{}, errors.New("an MSPDI import or capacity measurement is already running or waiting to run; wait for it to finish and retry the measurement")
	}
	defer a.mspdiActivity.Unlock()
	task, err := a.startHeavy(heavyMeasurement, heavyScope{epoch: s.epoch}, nil)
	if err != nil {
		return CapacityReportWire{}, err
	}
	defer task.leave()

	mem, err := capacityMemory()
	if err != nil {
		return CapacityReportWire{}, fmt.Errorf("this computer's memory could not be read: %w", err)
	}
	r, err := measureCapacity(capacitySizes, mem, capacityRun)
	if err != nil {
		return CapacityReportWire{}, err
	}
	r.MeasuredAt = time.Now().UTC().Format(time.RFC3339)
	r.OS, r.Arch, r.CPUs = runtime.GOOS, runtime.GOARCH, runtime.NumCPU()

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.epoch != s.epoch {
		return CapacityReportWire{}, errSessionChanged
	}
	stored := r
	a.importCapacity = &stored
	return r, nil
}

// sessionCapacity returns this session's measurement, if any.
func (a *App) sessionCapacity() *CapacityReportWire {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.importCapacity
}
