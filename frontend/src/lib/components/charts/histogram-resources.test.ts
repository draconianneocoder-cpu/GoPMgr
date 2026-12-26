// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { expect, it } from 'vitest';
import { histogramResources } from './histogram-resources';

it('pairs each demand with its own capacity line, also when a resource is called "… capacity"', () => {
  const series = [
    { name: 'Crane', values: [1, 5], type: 'bar' as const },
    { name: 'Crane capacity', values: [2, null], type: 'bar' as const },
    { name: 'Crane capacity', values: [2, 3], type: 'line' as const },
    { name: 'Crane capacity capacity', values: [4, 4], type: 'line' as const },
    // Its demand was removed in the editor.
    { name: 'Pump capacity', values: [1, 1], type: 'line' as const },
  ];
  expect(histogramResources(series)).toEqual([
    { name: 'Crane', series: [0, 2], over: 2 },
    { name: 'Crane capacity', series: [1, 3], over: 0 },
    { name: 'Pump capacity', series: [4], over: 0 },
  ]);
});
