// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package kernel

import "slices"

// collectOverallocations returns what DetectOverallocations reports as a
// list, or nil if it reports nothing.
func collectOverallocations(tasks map[string]*Task, plan ResourceCapacityPlan) []Overallocation {
	var out []Overallocation
	DetectOverallocations(tasks, plan, func(o Overallocation) {
		o.TaskIDs = slices.Clone(o.TaskIDs)
		out = append(out, o)
	})
	return out
}

// detectOverallocations is collectOverallocations with only capacities,
// where a missing entry means 1.
func detectOverallocations(tasks map[string]*Task, capacities map[string]float64) []Overallocation {
	return collectOverallocations(tasks, capacityPlanFromMap(capacities))
}

func capacityPlanFromMap(capacities map[string]float64) ResourceCapacityPlan {
	return ResourceCapacityPlan{DefaultCapacity: 1, Capacities: capacities}
}
