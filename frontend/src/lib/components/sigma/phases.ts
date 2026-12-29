// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// The phases of a Six Sigma project, in order.
export const sigmaPhases = [
  { id: 'define', label: 'Define' },
  { id: 'measure', label: 'Measure' },
  { id: 'analyze', label: 'Analyze' },
  { id: 'improve', label: 'Improve' },
  { id: 'control', label: 'Control' },
];

export function phaseIndex(id: string): number {
  return sigmaPhases.findIndex((phase) => phase.id === id);
}

export function phaseLabel(id: string): string {
  return sigmaPhases[phaseIndex(id)]?.label ?? id;
}
