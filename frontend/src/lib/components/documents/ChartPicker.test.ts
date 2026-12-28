// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi } from 'vitest';
import { render, waitFor } from '@testing-library/svelte';

import ChartPicker from './ChartPicker.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

const chart = (id: string, title: string, kind: string) => ({ id, title, kind });

describe('ChartPicker', () => {
  it('loads the charts of its kind once and offers them', async () => {
    const ListChartSummaries = vi.fn(async () => [chart('c1', 'Release plan', 'gantt')]);
    desktopApiMock.current = { ListChartSummaries };
    const ui = render(ChartPicker, { chartKind: 'gantt' });
    expect(await ui.findByRole('option', { name: 'Release plan · gantt' })).toBeInTheDocument();
    expect(ListChartSummaries).toHaveBeenCalledExactlyOnceWith('gantt');
  });

  it('keeps the charts of the newest kind when older replies arrive late', async () => {
    const replies = new Map<string, { resolve: (value: unknown) => void; reject: (reason: Error) => void }>();
    desktopApiMock.current = {
      ListChartSummaries: vi.fn((kind: string) => new Promise((resolve, reject) => { replies.set(kind, { resolve, reject }); })),
    };
    const ui = render(ChartPicker, { chartKind: 'gantt' });
    for (const chartKind of ['cpm', 'raci', 'swot']) {
      await ui.rerender({ chartKind });
      await waitFor(() => expect(replies.has(chartKind)).toBe(true));
    }

    replies.get('gantt')!.resolve([chart('c1', 'Late first', 'gantt')]);
    await new Promise((resolve) => setTimeout(resolve));
    expect(ui.getByText('Loading charts…')).toBeInTheDocument();
    replies.get('swot')!.resolve([chart('c4', 'Newest', 'swot')]);
    await ui.findByRole('option', { name: 'Newest · swot' });
    replies.get('cpm')!.resolve([chart('c2', 'Late second', 'cpm')]);
    replies.get('raci')!.reject(new Error('late failure'));
    await new Promise((resolve) => setTimeout(resolve));
    expect(ui.getByRole('option', { name: 'Newest · swot' })).toBeInTheDocument();
    expect(ui.queryByText(/late failure/)).toBeNull();
  });
});
