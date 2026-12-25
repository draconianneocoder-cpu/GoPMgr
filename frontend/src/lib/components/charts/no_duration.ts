// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

/**
 * The empty boxes that make up a task's duration in a chart that calculates
 * with it: none in a Network Diagram, where a duration is only a label, and
 * none for a CPM milestone. A Gantt row brings its own mark. The backend counts an empty box as 0, so the chart
 * marks the task (owner decision 2026-12-24). An entered 0 is not empty.
 */
export function emptyDurationBoxes(chartKind: string, task: Record<string, unknown>): string[] {
  const boxes = chartKind === 'pert' ? ['o', 'm', 'p'] : chartKind === 'cpm' && !task.milestone ? ['duration'] : [];
  return boxes.filter((box) => typeof task[box] !== 'number');
}
