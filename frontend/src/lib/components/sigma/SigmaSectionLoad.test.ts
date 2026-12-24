// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';
import type { Component } from 'svelte';

import { autosave } from '../../autosave.svelte';
import { cancelNavigation, goto, navigation, saveAndContinueNavigation, session } from '../../session.svelte';
import SigmaControlPlan from './SigmaControlPlan.svelte';
import SigmaSIPOC from './SigmaSIPOC.svelte';
import SigmaSolutionMatrix from './SigmaSolutionMatrix.svelte';
import SigmaVoCCTQ from './SigmaVoCCTQ.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

let app: Record<string, ReturnType<typeof vi.fn>>;

beforeEach(() => {
  app = { GetProjectMeta: vi.fn(async () => ({ currency_code: 'EUR' })) };
  desktopApiMock.current = app;
  session.view = 'sigma_project';
});
afterEach(cancelNavigation);

const sections: { name: string; component: Component<{ projectID: string }>; get: string; save: string; stored: unknown; shows: string }[] = [
  {
    name: 'SIPOC', component: SigmaSIPOC, get: 'SigmaGetSIPOC', save: 'SigmaSaveSIPOC', shows: 'Order fulfilment',
    stored: { project_id: 's1', process_name: 'Order fulfilment', process_scope: '', start_trigger: '', end_trigger: '', elements: [] },
  },
  {
    name: 'VoC', component: SigmaVoCCTQ, get: 'SigmaGetVoC', save: 'SigmaSaveVoC', shows: 'Fast delivery',
    stored: { project_id: 's1', entries: [{ id: 'v1', customer_need: 'Fast delivery', ctq: '', lower_spec: 0, upper_spec: 0, measurement: '', data_collection: '', priority: 3, source: '' }] },
  },
  {
    name: 'solutions', component: SigmaSolutionMatrix, get: 'SigmaGetSolutions', save: 'SigmaSaveSolutions', shows: 'New fixture',
    stored: [{ id: 'sol-1', title: 'New fixture', description: '', impact: 8, effort: 3, risk: 2, cost: 0, selected: false, status: 'pilot' }],
  },
  {
    name: 'control plan', component: SigmaControlPlan, get: 'SigmaGetControlPlan', save: 'SigmaSaveControlPlan', shows: 'Welding',
    stored: [{ id: 'cp-1', process_step: 'Welding', metric: '', specification: '', measurement_method: '', frequency: '', owner: '', response_plan: '' }],
  },
];

// Each section saves everything it shows. A blank form after a failed load
// would replace what is stored.
describe.each(sections)('a $name section that could not be loaded', ({ component, get, stored, shows }) => {
  it('offers nothing to edit or save until a retry loads it', async () => {
    app[get] = vi.fn()
      .mockRejectedValueOnce(new Error('stored data is damaged'))
      .mockResolvedValueOnce(stored);
    const ui = render(component, { props: { projectID: 's1' } });

    expect(await ui.findByRole('alert')).toHaveTextContent('stored data is damaged');
    expect(ui.queryAllByRole('button').map((button) => button.textContent?.trim())).toEqual(['Retry']);
    expect(ui.queryAllByRole('textbox')).toEqual([]);

    await fireEvent.click(ui.getByRole('button', { name: 'Retry' }));
    expect(await ui.findByDisplayValue(shows)).toBeInTheDocument();
    expect(ui.getByRole('button', { name: 'Save' })).toBeInTheDocument();
    expect(ui.queryByRole('alert')).toBeNull();
  });

  it('cannot be saved while it is still loading', async () => {
    app[get] = vi.fn(() => new Promise(() => {}));
    const ui = render(component, { props: { projectID: 's1' } });

    expect(await ui.findByText('Loading...')).toBeInTheDocument();
    expect(ui.queryByRole('button', { name: 'Save' })).toBeNull();
  });
});

// Leaving the view dropped what was typed without asking.
describe.each(sections)('unsaved text in the $name section', ({ component, get, save, stored, shows }) => {
  const typed = 'typed but not saved';
  async function open() {
    app[get] = vi.fn(async () => structuredClone(stored));
    app[save] = vi.fn(async () => undefined);
    const ui = render(component, { props: { projectID: 's1' } });
    return { ui, field: await ui.findByDisplayValue(shows) };
  }

  it('is asked about when leaving, and stays until it is stored', async () => {
    const { ui, field } = await open();
    expect(autosave.hasDirty()).toBe(false);
    await fireEvent.input(field, { target: { value: typed } });

    goto('sigma_dashboard');
    expect(navigation.pending?.view).toBe('sigma_dashboard');
    app[save].mockRejectedValueOnce(new Error('disk is full'));
    await saveAndContinueNavigation();
    expect(navigation.error).toBe('disk is full');
    expect(session.view).toBe('sigma_project');
    expect(ui.getByDisplayValue(typed)).toBeInTheDocument();

    await saveAndContinueNavigation();
    expect(JSON.stringify(app[save].mock.calls.at(-1))).toContain(typed);
    expect(session.view).toBe('sigma_dashboard');
  });

  it('is asked about when it was typed while the section was being saved', async () => {
    const { ui, field } = await open();
    await fireEvent.input(field, { target: { value: 'first' } });
    let finish!: () => void;
    app[save].mockReturnValueOnce(new Promise<void>((resolve) => { finish = resolve; }));
    await fireEvent.click(ui.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(app[save]).toHaveBeenCalledTimes(1));
    await fireEvent.input(ui.getByDisplayValue('first'), { target: { value: typed } });
    finish();
    await autosave.settle();
    expect(JSON.stringify(app[save].mock.calls[0])).not.toContain(typed);
    expect(autosave.hasDirty()).toBe(true);

    await waitFor(() => expect(ui.getByRole('button', { name: 'Save' })).toBeEnabled());
    await fireEvent.click(ui.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(autosave.hasDirty()).toBe(false));
  });

  // The second save would wait for the first and then store what is typed by
  // then, even if the user has discarded it.
  it('is not stored by pressing Save twice before it was typed', async () => {
    const { ui, field } = await open();
    await fireEvent.input(field, { target: { value: 'first' } });
    let finish!: () => void;
    app[save].mockReturnValueOnce(new Promise<void>((resolve) => { finish = resolve; }));
    const button = ui.getByRole('button', { name: 'Save' });
    button.click();
    await waitFor(() => expect(app[save]).toHaveBeenCalledTimes(1));
    button.click();
    await fireEvent.input(ui.getByDisplayValue('first'), { target: { value: typed } });
    finish();
    await waitFor(() => expect(button).toBeEnabled());
    await new Promise((resolve) => setTimeout(resolve));
    expect(app[save]).toHaveBeenCalledTimes(1);
    expect(autosave.hasDirty()).toBe(true);
  });

  it('is not asked about once the section is closed, even if it was still loading', async () => {
    let finish!: (value: unknown) => void;
    app[get] = vi.fn(() => new Promise((resolve) => { finish = resolve; }));
    const register = vi.spyOn(autosave, 'register');
    render(component, { props: { projectID: 's1' } }).unmount();
    finish(structuredClone(stored));
    await new Promise((resolve) => setTimeout(resolve));
    expect(register).not.toHaveBeenCalled();
    register.mockRestore();
  });
});
