// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { SERIES_PALETTE, type StatsLayout, type StatsSeries } from './_stats_types';

// A generated histogram with more resources than this draws only the chosen
// ones. It is a display choice, not a memory limit: the user can choose more.
export const DRAWN_WHOLE = 20;
// How many are drawn before the user chooses: one for each colour.
const AT_FIRST = SERIES_PALETTE.dark.length;

const CAPACITY = ' capacity';

export interface HistogramResource {
  name: string;
  // The positions of its series: its demand, then its capacity line.
  series: number[];
  // The furthest that a day's demand is above capacity, or 0.
  over: number;
}

// histogramResources finds the resources in the series that
// App.GenerateResourceHistogram writes. A resource can itself be called
// "Crane capacity", so a capacity line is known by its type as well as its
// name. A line whose demand was removed or renamed stands on its own.
export function histogramResources(series: StatsSeries[]): HistogramResource[] {
  const isLine = (s: StatsSeries) => s.type === 'line' && s.name.endsWith(CAPACITY);
  const demands = new Set(series.filter((s) => !isLine(s)).map((s) => s.name));
  const byName = new Map<string, number[]>();
  series.forEach((s, i) => {
    const owner = isLine(s) ? s.name.slice(0, -CAPACITY.length) : s.name;
    const name = demands.has(owner) ? owner : s.name;
    byName.set(name, [...(byName.get(name) ?? []), i]);
  });
  return Array.from(byName, ([name, indexes]) => {
    const demand = series[indexes[0]].values;
    const line = indexes.find((i) => isLine(series[i]));
    let over = 0;
    if (line !== undefined && line !== indexes[0]) {
      const capacity = series[line].values;
      demand.forEach((d, day) => {
        const c = capacity[day] ?? null;
        // Added-up shares of a day can differ in their last digits.
        if (d !== null && c !== null && d - c > 1e-9) over = Math.max(over, d - c);
      });
    }
    return { name, series: indexes, over };
  });
}

// The chosen resources by name, each with its colour slot. A resource keeps its
// slot while others come and go.
export type ResourceChoice = ReadonlyMap<string, number>;

// startingChoice is the resources drawn before the user chooses: those
// furthest above capacity, then the others in their order.
export function startingChoice(resources: HistogramResource[]): ResourceChoice {
  const first = new Set([...resources].sort((a, b) => b.over - a.over).slice(0, AT_FIRST));
  return new Map(resources.filter((r) => first.has(r)).map((r, slot) => [r.name, slot]));
}

// withResource adds a resource in the lowest free slot. Slots past the last
// colour repeat the colours.
export function withResource(choice: ResourceChoice, name: string): ResourceChoice {
  const used = new Set(choice.values());
  let slot = 0;
  while (used.has(slot)) slot++;
  return new Map([...choice, [name, slot]]);
}

export function withoutResource(choice: ResourceChoice, name: string): ResourceChoice {
  return new Map([...choice].filter(([n]) => n !== name));
}

// onlyChosen is the layout with only the chosen resources.
export function onlyChosen(layout: StatsLayout, resources: HistogramResource[], choice: ResourceChoice): StatsLayout {
  const slots = new Map<number, number>();
  for (const r of resources) {
    const slot = choice.get(r.name);
    if (slot !== undefined) for (const i of r.series) slots.set(i, slot);
  }
  return { ...layout, series: (layout.series ?? []).flatMap((s, i) => (slots.has(i) ? { ...s, slot: slots.get(i) } : [])) };
}
