// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, expect, it, vi } from 'vitest';

import { createChartWriter } from './chart-document';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

function chart(version: number, data = '{}'): ChartRecord {
  return {
    id: 'c1', project_id: 'p1', kind: 'swot', title: 'SWOT', data, config: '{}',
    template_id: '', created_at: '', updated_at: '', version,
  };
}

// The backend stores versions as SaveChart does: a save based on any other
// version than the stored one is refused (REL-04).
function backend(storedVersion: number) {
  let stored = storedVersion;
  const SaveChart = vi.fn(async (next: ChartRecord) => {
    if (next.version !== stored) throw new Error('this chart was changed in another window');
    stored += 1;
    return { ...next, version: stored };
  });
  desktopApiMock.current = { SaveChart, LayoutChart: vi.fn(async () => ({ body: {} })) };
  return SaveChart;
}

describe('chart writer versions', () => {
  // The editor applies a save's result after the writer has already started
  // the next queued save, so the next save reads the old version from the
  // editor; the writer sends it based on the version it stored.
  it('bases a queued save on the version the previous save stored', async () => {
    const SaveChart = backend(1);
    const writer = createChartWriter();
    let editorChart = chart(1);
    const first = writer.saveChart(() => ({ ...editorChart, data: '{"a":1}' }));
    const second = writer.saveChart(() => ({ ...editorChart, data: '{"a":2}' }));
    const firstSaved = await first;
    const secondSaved = await second;
    editorChart = secondSaved;
    expect(firstSaved.version).toBe(2);
    expect(secondSaved.version).toBe(3);
    expect(SaveChart.mock.calls.map(([c]) => c.version)).toEqual([1, 2]);
  });

  it('does the same for refreshes', async () => {
    const SaveChart = backend(1);
    const writer = createChartWriter();
    const editorChart = chart(1);
    const read = (data: string) => ({ chart: () => editorChart, data: () => data, clean: () => '{}' });
    await Promise.all([writer.refresh(read('{"a":1}')), writer.refresh(read('{"a":2}'))]);
    expect(SaveChart.mock.calls.map(([c]) => c.version)).toEqual([1, 2]);
  });

  // A failed save stores nothing, so the writer does not advance past it,
  // and a save from another window is still refused.
  it('does not carry a version past a refused save', async () => {
    const SaveChart = backend(5);
    const writer = createChartWriter();
    await expect(writer.saveChart(() => chart(4, '{"a":1}'))).rejects.toThrow('changed in another window');
    await expect(writer.saveChart(() => chart(4, '{"a":2}'))).rejects.toThrow('changed in another window');
    // Reloaded: the editor's newer version is used.
    const saved = await writer.saveChart(() => chart(5, '{"a":3}'));
    expect(saved.version).toBe(6);
    expect(SaveChart.mock.calls.map(([c]) => c.version)).toEqual([4, 4, 5]);
  });
});
