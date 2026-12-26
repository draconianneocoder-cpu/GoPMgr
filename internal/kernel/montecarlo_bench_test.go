// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package kernel

import (
	"context"
	"fmt"
	"testing"
)

// benchmarkMonteCarloSchedule builds a layered network of n tasks: each
// task after the first ten depends on two tasks from earlier layers, and
// every task has a three-point estimate, so every iteration samples and
// schedules the whole network.
func benchmarkMonteCarloSchedule(n int) map[string]*Task {
	tasks := make(map[string]*Task, n)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("T%06d", i)
		task := &Task{
			ID:       id,
			Duration: 5,
			DurationEstimate: DurationEstimate{
				Optimistic:   3,
				MostLikely:   5,
				Pessimistic:  float64(8 + i%7),
				Distribution: []DistributionName{MonteCarloTriangular, MonteCarloBetaPERT}[i%2],
			},
		}
		if i >= 10 {
			task.Precedents = []string{fmt.Sprintf("T%06d", i-10), fmt.Sprintf("T%06d", (i*7)%(i-9))}
		}
		tasks[id] = task
	}
	return tasks
}

func BenchmarkRunMonteCarlo(b *testing.B) {
	for _, size := range []struct{ tasks, iterations int }{{100, 1000}, {500, 1000}, {500, 10000}} {
		tasks := benchmarkMonteCarloSchedule(size.tasks)
		b.Run(fmt.Sprintf("tasks=%d/iterations=%d", size.tasks, size.iterations), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if r := RunMonteCarlo(context.Background(), tasks, size.iterations, 0); !r.Valid {
					b.Fatalf("simulation invalid: %s", r.Error)
				}
			}
		})
	}
}

// benchmarkFanOutSchedule is one task with n-1 successors (KRN-10): every
// successor becomes ready at once, which made the topological sort re-sort
// a list of up to n-1 IDs once per successor.
func benchmarkFanOutSchedule(n int) map[string]*Task {
	tasks := map[string]*Task{"T000000": {ID: "T000000", Duration: 1}}
	for i := 1; i < n; i++ {
		id := fmt.Sprintf("T%06d", i)
		tasks[id] = &Task{ID: id, Duration: 1, Precedents: []string{"T000000"}}
	}
	return tasks
}

// BenchmarkCalculateCPM measures one schedule pass, which every Gantt or
// CPM edit runs. Each pass recomputes every date from the same inputs,
// so every pass does the same work.
func BenchmarkCalculateCPM(b *testing.B) {
	for _, fixture := range []struct {
		name     string
		tasks    int
		schedule func(int) map[string]*Task
	}{
		{"tasks=500", 500, benchmarkMonteCarloSchedule},
		{"tasks=5000", 5000, benchmarkMonteCarloSchedule},
		{"fan_out/tasks=40000", 40_000, benchmarkFanOutSchedule},
	} {
		tasks := fixture.schedule(fixture.tasks)
		b.Run(fixture.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if !CalculateCPM(tasks) {
					b.Fatal("cycle")
				}
			}
		})
	}
}
