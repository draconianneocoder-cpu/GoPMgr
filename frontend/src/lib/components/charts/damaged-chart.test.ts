// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render } from '@testing-library/svelte';
import type { Component } from 'svelte';

import { autosave } from '../../autosave.svelte';
import { session } from '../../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

// Every chart editor, so that a new one is covered without being listed.
const editors = Object.entries(
  import.meta.glob<{ default: Component }>('./*Editor.svelte', { eager: true }),
).map(([path, module]) => ({ name: path.slice(2, -'.svelte'.length), editor: module.default }));

beforeEach(() => {
  vi.useFakeTimers();
  session.editingId = 'chart-1';
});
afterEach(() => {
  vi.useRealTimers();
  session.editingId = null;
});

// A chart always stores a JSON object. Editors showed anything else as a
// blank chart, and the next save, timed or typed, replaced what was left.
describe.each(editors)('$name with damaged stored data', ({ editor }) => {
  it.each(['{broken', '[]', 'null', ''])('shows an error and saves nothing (%j)', async (data) => {
    const app = {
      GetChart: vi.fn(async () => ({
        id: 'chart-1', project_id: 'p1', kind: 'k', title: 'Plan', data, config: '{}',
        template_id: '', created_at: '', updated_at: '', version: 1,
      })),
      SaveChart: vi.fn(async (chart: ChartRecord) => chart),
      LayoutChart: vi.fn(async () => ({ body: null })),
    };
    desktopApiMock.current = app;
    const ui = render(editor);
    await vi.advanceTimersByTimeAsync(0);

    expect(ui.getByRole('alert')).toHaveTextContent('stored data is damaged');
    expect(ui.getAllByRole('button').map((button) => button.textContent?.trim())).toEqual(['Back to dashboard']);
    await fireEvent.keyDown(window, { key: 's', ctrlKey: true });
    await vi.advanceTimersByTimeAsync(1000); // past every editor's delayed save
    expect(app.SaveChart).not.toHaveBeenCalled();
    expect(autosave.hasDirty()).toBe(false);
  });
});
