// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { beforeEach, describe, expect, it, vi } from 'vitest';

import { HeldSaveError, chartConflict, leaveChartConflict } from '../../chart-conflict.svelte';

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

beforeEach(() => leaveChartConflict());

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
    const read = (data: string) => ({ chart: () => editorChart, data: () => data });
    await Promise.all([writer.refresh(read('{"a":1}')), writer.refresh(read('{"a":2}'))]);
    expect(SaveChart.mock.calls.map(([c]) => c.version)).toEqual([1, 2]);
  });

  it('bases a save on the version of its own chart', async () => {
    const SaveChart = backend(8);
    const writer = createChartWriter();
    await writer.saveChart(() => chart(8, '{"a":1}'));
    backend(2);
    const other = { ...chart(2, '{"a":1}'), id: 'c2' };
    await writer.refresh({ chart: () => other, data: () => other.data });
    expect(SaveChart.mock.lastCall?.[0].version).toBe(8);
    expect(desktopApiMock.current.SaveChart.mock.calls.map(([c]) => [c.id, c.version])).toEqual([['c2', 2]]);
  });

  // A refused save stores nothing, so the writer does not advance past it.
  // It opens the reload-or-overwrite prompt, and until the user chooses, the
  // writer's saves of that chart do not reach the backend.
  it('holds saves of a refused chart until the user chooses', async () => {
    const SaveChart = backend(5);
    const writer = createChartWriter();
    await expect(writer.saveChart(() => chart(4, '{"a":1}'))).rejects.toThrow('changed in another window');
    expect(chartConflict.chartId).toBe('c1');
    await expect(writer.saveChart(() => chart(4, '{"a":2}'))).rejects.toBeInstanceOf(HeldSaveError);
    expect(SaveChart.mock.calls.map(([c]) => c.version)).toEqual([4]);
  });
});

// An edit can be made, taken back, saved or refreshed at any moment of a save
// or a layout. The real writer is given each of the 4,802 orders of six steps
// that begin with an edit and a refresh or a save.
describe('what the writer says is stored', () => {
  const steps = ['type 0', 'type 1', 'refresh', 'save', 'saved', 'refused', 'laid out'] as const;
  type Step = (typeof steps)[number];

  async function run(order: Step[]) {
    let disk = '0';
    let typed = '0';
    let drawn = '';
    let editorChart = chart(1, '0');
    // The backend stores a text before the page hears of it.
    let saving: { before: string; done: () => void; refuse: () => void } | null = null;
    const layouts: (() => void)[] = [];
    desktopApiMock.current = {
      SaveChart: vi.fn((next: ChartRecord) => new Promise((resolve, reject) => {
        saving = {
          before: disk,
          done: () => resolve({ ...next, version: next.version + 1 }),
          refuse: () => reject(new Error('disk is full')),
        };
        disk = next.data;
      })),
      LayoutChart: vi.fn(() => {
        const body = disk;
        return new Promise((resolve) => layouts.push(() => resolve({ body })));
      }),
    };
    const writer = createChartWriter();
    writer.opened(editorChart, '0');
    // As the editors do it.
    const refresh = async () => {
      const r = await writer.refresh({ chart: () => editorChart, data: () => typed });
      if (r.stored) editorChart = r.stored.chart;
      if (r.layout) drawn = r.layout.body as unknown as string;
    };
    const settle = () => new Promise((resolve) => setImmediate(resolve));
    const reply = (refuse = false) => {
      const now = saving;
      saving = null;
      if (refuse && now) disk = now.before;
      if (refuse) now?.refuse();
      else now?.done();
    };
    let refreshed = false;
    const check = (when: string) =>
      expect(writer.storedText() === typed, when).toBe(saving === null && disk === typed);
    for (const step of order) {
      const when = `${step} in ${order.join(', ')}`;
      if (step.startsWith('type')) {
        typed = step.slice(-1);
        refreshed = false;
      } else if (step === 'refresh') {
        void refresh();
        refreshed = true;
      } else if (step === 'save') {
        const data = typed;
        writer.saveChart(() => ({ ...editorChart, data })).catch(() => {});
      } else if (step === 'laid out') {
        layouts.shift()?.();
      } else {
        if (saving && step === 'refused') refreshed = false;
        reply(step === 'refused');
      }
      // The page has not heard a reply yet.
      if (step !== 'saved' && step !== 'refused') check(`at once after ${when}`);
      await settle();
      check(`after ${when}`);
    }
    while (saving || layouts.length > 0) {
      reply();
      layouts.shift()?.();
      await settle();
    }
    if (refreshed) expect({ disk, drawn }, order.join(', ')).toEqual({ disk: typed, drawn: typed });
  }

  it('is the text on disk, and the newest text is stored and drawn', async () => {
    const orders = (length: number): Step[][] =>
      length === 0 ? [[]] : orders(length - 1).flatMap((order) => steps.map((step) => [...order, step]));
    // Before an edit is refreshed or saved there is nothing to order.
    // 4,802 orders take a second or two, and passed 5 on a busy computer.
    for (const first of ['refresh', 'save'] as const) {
      for (const order of orders(4)) await run(['type 1', first, ...order]);
    }
  }, 30_000);
});
