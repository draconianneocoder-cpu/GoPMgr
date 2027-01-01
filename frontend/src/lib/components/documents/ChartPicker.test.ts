// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi } from 'vitest';
import { render } from '@testing-library/svelte';

import ChartPicker from './ChartPicker.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

const chart = (id: string, title: string, kind: string) => ({ id, title, kind });

describe('ChartPicker', () => {
  it('loads the charts once and offers those of its kinds', async () => {
    const ListChartSummaries = vi.fn(async () => [
      chart('c1', 'Release plan', 'gantt'), chart('c2', 'Who does what', 'raci'), chart('c3', 'Critical path', 'cpm'),
    ]);
    desktopApiMock.current = { ListChartSummaries };
    const ui = render(ChartPicker, { chartKinds: ['cpm', 'gantt'] });
    expect(await ui.findByRole('option', { name: 'Release plan · gantt' })).toBeInTheDocument();
    expect(ui.getAllByRole('option').map((o) => o.textContent)).toEqual(['(none)', 'Release plan · gantt', 'Critical path · cpm']);
    expect(ListChartSummaries).toHaveBeenCalledExactlyOnceWith('');
  });

  it('offers every chart without a kind', async () => {
    desktopApiMock.current = { ListChartSummaries: vi.fn(async () => [chart('c1', 'Release plan', 'gantt'), chart('c2', 'Who does what', 'raci')]) };
    const ui = render(ChartPicker);
    await ui.findByRole('option', { name: 'Release plan · gantt' });
    expect(ui.getByRole('option', { name: 'Who does what · raci' })).toBeInTheDocument();
  });

  it('says so when the project has no chart of its kinds', async () => {
    desktopApiMock.current = { ListChartSummaries: vi.fn(async () => [chart('c2', 'Who does what', 'raci')]) };
    const ui = render(ChartPicker, { chartKinds: ['cpm', 'gantt'] });
    expect(await ui.findByText('This project has no chart that fits here yet. Create one from the dashboard.')).toBeInTheDocument();
  });

  // The stored link stays, and the list says that its chart is not there.
  it('keeps a link to a chart that is gone', async () => {
    desktopApiMock.current = { ListChartSummaries: vi.fn(async () => [chart('c1', 'Release plan', 'gantt')]) };
    const ui = render(ChartPicker, { chartKinds: ['gantt'], value: 'deleted' });
    expect(await ui.findByText('Linked: (unknown)')).toBeInTheDocument();
  });
});
