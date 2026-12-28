// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import {
  CHART_CHANGED_TEXT,
  StaleEditorError,
  chartConflict,
  currentEpoch,
  isChartChanged,
  leaveChartConflict,
  overwriteConflictedChart,
  reloadConflictedChart,
  saveVersionedChart,
} from './chart-conflict.svelte';
import { autosave } from './autosave.svelte';
import { t } from './i18n/i18n.svelte';

const desktopApiMock = vi.hoisted(() => ({ current: {} as Record<string, ReturnType<typeof vi.fn>> }));
vi.mock('./desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

// App.SaveChart's message for a refused save (errChartChanged in
// internal/desktop/app_charts.go; TestSaveChartReportsAChangeMadeElsewhere).
const REFUSED = 'this chart was changed in another window since you opened it, so your changes were not saved; reopen the chart to see the other changes';
// Levelling's message when its own read was overtaken (chartUpdateResult).
const OVERTAKEN = 'this chart was saved while it was being updated, so nothing was changed; try again';

function chart(version: number, data = '{}'): ChartRecord {
  return {
    id: 'c1', project_id: 'p1', kind: 'swot', title: 'SWOT', data, config: '{}',
    template_id: '', created_at: '', updated_at: '', version,
  };
}

// backend stores versions as App.SaveChart does and can be changed "from
// another window" by the test.
function backend(version: number, data = '{"other":true}') {
  const stored = { ...chart(version, data) };
  const SaveChart = vi.fn(async (next: ChartRecord) => {
    if (next.version !== stored.version) throw new Error(REFUSED);
    Object.assign(stored, next, { version: stored.version + 1 });
    return { ...stored };
  });
  const GetChart = vi.fn(async () => ({ ...stored }));
  desktopApiMock.current = { SaveChart, GetChart };
  return { stored, SaveChart, GetChart };
}

let unregister: (() => void) | null = null;
beforeEach(() => leaveChartConflict());
afterEach(() => {
  unregister?.();
  unregister = null;
});

// editor registers an editor whose content is `content` and whose save is
// based on the version it opened, as every chart editor's save is.
function editor(opened: number, content: { data: string }) {
  const epoch = currentEpoch();
  let base = chart(opened);
  const save = vi.fn(async () => {
    base = await saveVersionedChart({ ...base, data: content.data }, epoch);
    return true;
  });
  // Opened blank, then edited to `content`.
  const edited = content.data;
  content.data = '{}';
  unregister = autosave.register(() => content.data, save, false);
  content.data = edited;
  return { save, epoch };
}

describe('the matched message', () => {
  it('matches the refusal and nothing else', () => {
    expect(REFUSED).toContain(CHART_CHANGED_TEXT);
    expect(isChartChanged(new Error(REFUSED))).toBe(true);
    expect(isChartChanged(REFUSED)).toBe(true);
    expect(isChartChanged(new Error(OVERTAKEN))).toBe(false);
    expect(isChartChanged(new Error('disk full'))).toBe(false);
  });
});

describe('saveVersionedChart', () => {
  it.each([
    'Invalid runtime call: assembled body too large\n',
    'runtime request body exceeds 64 MiB\n',
  ])('keeps edits pending after %s and retries the latest content', async (message) => {
    const { SaveChart, stored } = backend(4);
    const content = { data: '{"edit":1}' };
    editor(4, content);
    SaveChart.mockRejectedValueOnce(new Error(message));

    expect(await autosave.saveAll()).toBe(false);
    expect(autosave.lastError).toContain('too large to save');
    expect(autosave.hasDirty()).toBe(true);
    expect(chartConflict.chartId).toBeNull();

    content.data = '{"edit":2}';
    expect(await autosave.saveAll()).toBe(true);
    expect(stored.data).toBe('{"edit":2}');
    expect(autosave.hasDirty()).toBe(false);
  });

  it('opens the prompt on a refusal and then holds that chart\'s saves', async () => {
    const { SaveChart } = backend(5);
    const epoch = currentEpoch();
    await expect(saveVersionedChart(chart(4, '{"a":1}'), epoch)).rejects.toThrow(REFUSED);
    expect(chartConflict.chartId).toBe('c1');
    await expect(saveVersionedChart(chart(4, '{"a":2}'), epoch)).rejects.toThrow(t('chartConflict.held'));
    expect(SaveChart).toHaveBeenCalledTimes(1);
  });

  it('leaves other failures to the editor', async () => {
    desktopApiMock.current = { SaveChart: vi.fn(async () => { throw new Error('disk full'); }) };
    await expect(saveVersionedChart(chart(1), currentEpoch())).rejects.toThrow('disk full');
    expect(chartConflict.chartId).toBeNull();
  });

  // App.SaveChart reports a chart deleted since the editor opened it as not
  // found; the prompt says so and the editor's saves stop.
  it('opens the prompt as deleted when the chart is gone', async () => {
    const SaveChart = vi.fn(async () => { throw new Error('db: chart not found'); });
    desktopApiMock.current = { SaveChart };
    const epoch = currentEpoch();
    await expect(saveVersionedChart(chart(4), epoch)).rejects.toThrow('chart not found');
    expect(chartConflict.chartId).toBe('c1');
    expect(chartConflict.deleted).toBe(true);
    await expect(saveVersionedChart(chart(4), epoch)).rejects.toThrow(t('chartConflict.heldDeleted'));
    expect(SaveChart).toHaveBeenCalledTimes(1);
  });

  // Other errors share the words; only db.ErrNoChart's exact text means the
  // chart itself is gone (the deleted form only offers to leave).
  it('does not treat a similar not-found error as a deleted chart', async () => {
    desktopApiMock.current = { SaveChart: vi.fn(async () => { throw new Error('db: scenario chart not found'); }) };
    await expect(saveVersionedChart(chart(4), currentEpoch())).rejects.toThrow('scenario chart not found');
    expect(chartConflict.chartId).toBeNull();
    expect(chartConflict.deleted).toBe(false);
  });

  // A save the replaced editor still had queued must neither reach the
  // backend nor reopen the prompt over the editor that replaced it.
  it('drops a save from an editor that was replaced', async () => {
    const { SaveChart } = backend(5);
    const epoch = currentEpoch();
    leaveChartConflict();
    await expect(saveVersionedChart(chart(4), epoch)).rejects.toBeInstanceOf(StaleEditorError);
    expect(SaveChart).not.toHaveBeenCalled();
    expect(chartConflict.chartId).toBeNull();
  });
});

describe('overwrite', () => {
  it('saves the editor\'s content over the version stored now', async () => {
    const { stored, SaveChart } = backend(5);
    const content = { data: '{"mine":1}' };
    editor(4, content);
    await autosave.saveAll(); // refused: opened at 4, stored 5
    expect(chartConflict.chartId).toBe('c1');

    await overwriteConflictedChart();
    expect(chartConflict.chartId).toBeNull();
    expect(chartConflict.error).toBe('');
    expect(SaveChart.mock.calls.at(-1)![0].version).toBe(5);
    expect(stored.data).toBe('{"mine":1}');
    expect(stored.version).toBe(6);
  });

  it('keeps the prompt when the chart is saved again during the overwrite', async () => {
    const { stored, GetChart } = backend(5);
    const content = { data: '{"mine":1}' };
    editor(4, content);
    await autosave.saveAll();
    // Another window saves after Overwrite read version 5.
    GetChart.mockImplementationOnce(async () => {
      const read = { ...stored };
      stored.version = 6;
      stored.data = '{"other":2}';
      return read;
    });

    await overwriteConflictedChart();
    expect(chartConflict.chartId).toBe('c1');
    expect(chartConflict.error).toBe(t('chartConflict.again'));
    expect(stored.data).toBe('{"other":2}');

    // Choosing Overwrite again reads the newer version and succeeds.
    await overwriteConflictedChart();
    expect(chartConflict.chartId).toBeNull();
    expect(stored.data).toBe('{"mine":1}');
  });

  // Overwrite promises to store this window's content, even when the user
  // undid their edits before choosing.
  it('stores the editor\'s content even when it was reverted', async () => {
    const { stored } = backend(5);
    const content = { data: '{"mine":1}' };
    editor(4, content);
    await autosave.saveAll();
    content.data = '{}'; // back to what auto-save recorded

    await overwriteConflictedChart();
    expect(chartConflict.chartId).toBeNull();
    expect(stored.data).toBe('{}');
  });

  it('says so when the chart was deleted elsewhere', async () => {
    const { SaveChart, GetChart } = backend(5);
    editor(4, { data: '{"mine":1}' });
    await autosave.saveAll();
    GetChart.mockRejectedValueOnce(new Error('db: chart not found'));

    await overwriteConflictedChart();
    expect(chartConflict.deleted).toBe(true);
    expect(SaveChart).toHaveBeenCalledTimes(1);
  });
});

describe('reload', () => {
  it('drops the edits here, clears the prompt and opens the editor again', async () => {
    const { SaveChart } = backend(5);
    const { epoch } = editor(4, { data: '{"mine":1}' });
    await autosave.saveAll();
    const reloads = chartConflict.reloads;

    reloadConflictedChart();
    expect(chartConflict.chartId).toBeNull();
    expect(chartConflict.reloads).toBe(reloads + 1);
    expect(autosave.hasDirty()).toBe(false);
    expect(currentEpoch()).not.toBe(epoch);
    expect(SaveChart).toHaveBeenCalledTimes(1);
  });
});
