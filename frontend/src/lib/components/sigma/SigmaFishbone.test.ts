// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { autosave } from '../../autosave.svelte';
import SigmaFishbone from './SigmaFishbone.svelte';

// Only saving calls the backend. Other calls must fail.
const saveFishbone = vi.hoisted(() => vi.fn<(id: string, data: FishboneData, base: FishboneData) => Promise<FishboneData>>(async (_id, data) => data));
vi.mock('../../desktop-api', () => ({ desktopApi: { SigmaSaveFishbone: saveFishbone } }));

afterEach(() => {
  saveFishbone.mockClear();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe('SigmaFishbone', () => {
  it('assigns distinct cause IDs when additions share a clock tick', async () => {
    const data: FishboneData = {
      problem_statement: '',
      branches: [{ category: 'Man', causes: [] }],
    };
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-07-21T00:00:00Z'));
    const { getByRole, getByLabelText } = render(SigmaFishbone, { props: { data, stored: data } });

    const addCause = getByRole('button', { name: '+ Add Cause' });
    for (const description of ['First cause', 'Second cause']) {
      await fireEvent.click(addCause);
      await fireEvent.input(getByLabelText('Cause description'), { target: { value: description } });
      await fireEvent.click(getByRole('button', { name: 'Add' }));
    }

    expect(data.branches[0].causes.map((cause) => cause.id)).toEqual(['cause-1', 'cause-2']);
  });
});

// The 5 Whys drill-down is a modal dialog: named by its heading, it takes
// keyboard focus, closes on Escape and returns focus to the cause that
// opened it (modalFocus; 2026-11-24 dialog focus audit).
describe('SigmaFishbone 5 Whys dialog', () => {
  it('takes focus, closes on Escape and returns focus to the cause', async () => {
    const data: FishboneData = {
      problem_statement: '',
      branches: [{ category: 'Man', causes: [{ id: 'c1', description: 'Late delivery', is_root_cause: false, five_whys: [], evidence: '' }] }],
    };
    const ui = render(SigmaFishbone, { props: { data, stored: data } });
    const cause = ui.getByRole('button', { name: 'Late delivery' });
    cause.focus();
    await fireEvent.keyDown(cause, { key: 'Enter' });
    const dialog = ui.getByRole('dialog', { name: '5 Whys Drill-Down' });
    await waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true));

    await fireEvent.keyDown(dialog, { key: 'Escape' });
    expect(ui.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(cause);
  });

  // Analyze needs three whys for one cause. They were split only at "→",
  // which keyboards do not offer, so typed lines counted as one why.
  it('keeps one why per line and shows stored whys the same way', async () => {
    const cause: FishboneCause = { id: 'c1', description: 'Late delivery', is_root_cause: false, five_whys: ['No van'], evidence: '' };
    const ui = render(SigmaFishbone, { props: { data: { problem_statement: '', branches: [{ category: 'Man', causes: [cause] }] } } });
    const open = async () => {
      await fireEvent.keyDown(ui.getByRole('button', { name: 'Late delivery' }), { key: 'Enter' });
      return ui.getByRole('textbox', { name: 'Five whys for this cause' });
    };
    const drill = async (typed: string) => {
      await fireEvent.input(await open(), { target: { value: typed } });
      await fireEvent.click(ui.getByRole('button', { name: 'Save Drill-Down' }));
    };

    await drill('No van\n\n No driver \nNo budget');
    expect(cause.five_whys).toEqual(['No van', 'No driver', 'No budget']);
    await drill('Rain → Flood\nNo dam');
    expect(cause.five_whys).toEqual(['Rain', 'Flood', 'No dam']);
    expect(await open()).toHaveValue('Rain\nFlood\nNo dam');
  });

  // The report prints both; no screen could enter them (REL-87).
  it('marks a root cause with its evidence, and can take the mark back', async () => {
    const cause: FishboneCause = { id: 'c1', description: 'Late delivery', is_root_cause: false, five_whys: [], evidence: '' };
    const props = { data: { problem_statement: '', branches: [{ category: 'Man', causes: [cause] }] } };
    let ui = render(SigmaFishbone, { props });
    await fireEvent.keyDown(ui.getByRole('button', { name: 'Late delivery' }), { key: 'Enter' });
    await fireEvent.click(ui.getByRole('checkbox', { name: 'This is a root cause' }));
    await fireEvent.input(ui.getByRole('textbox', { name: 'Evidence' }), { target: { value: 'Van log\nof March' } });
    await fireEvent.click(ui.getByRole('button', { name: 'Save Drill-Down' }));
    expect(cause).toMatchObject({ is_root_cause: true, evidence: 'Van log\nof March' });

    // Opened again, the diagram shows the mark in red, so its name says it too.
    ui.unmount();
    ui = render(SigmaFishbone, { props });
    await fireEvent.keyDown(ui.getByRole('button', { name: 'Late delivery (root cause)' }), { key: 'Enter' });
    expect(ui.getByRole('checkbox', { name: 'This is a root cause' })).toBeChecked();
    expect(ui.getByRole('textbox', { name: 'Evidence' })).toHaveValue('Van log\nof March');
    await fireEvent.click(ui.getByRole('checkbox', { name: 'This is a root cause' }));
    await fireEvent.click(ui.getByRole('button', { name: 'Save Drill-Down' }));
    expect(cause.is_root_cause).toBe(false);
  });
});

// window.prompt() returns null at once in the macOS app: Wails v3.2.0's
// WKUIDelegate does not implement runJavaScriptTextInputPanel, so the old
// prompt-based "+ Add Cause" silently added nothing. The cause is now
// entered in an in-app dialog.
describe('SigmaFishbone add cause dialog', () => {
  it('adds the typed cause from a named, focused dialog without window.prompt', async () => {
    const promptSpy = vi.fn(() => null);
    vi.stubGlobal('prompt', promptSpy);
    const data: FishboneData = { problem_statement: '', branches: [{ category: 'Machine', causes: [] }] };
    const ui = render(SigmaFishbone, { props: { data, stored: data } });

    await fireEvent.click(ui.getByRole('button', { name: '+ Add Cause' }));
    const dialog = ui.getByRole('dialog', { name: 'Add cause' });
    const field = ui.getByLabelText('Cause description');
    await waitFor(() => expect(document.activeElement).toBe(field));
    expect(ui.getByRole('button', { name: 'Add' })).toBeDisabled();

    await fireEvent.input(field, { target: { value: '  Worn bearing  ' } });
    await fireEvent.submit(dialog.querySelector('form')!);
    expect(data.branches[0].causes.map((c) => c.description)).toEqual(['Worn bearing']);
    expect(ui.queryByRole('dialog')).toBeNull();
    expect(promptSpy).not.toHaveBeenCalled();
  });

  it('adds nothing when cancelled with Escape', async () => {
    const data: FishboneData = { problem_statement: '', branches: [{ category: 'Machine', causes: [] }] };
    const ui = render(SigmaFishbone, { props: { data, stored: data } });
    await fireEvent.click(ui.getByRole('button', { name: '+ Add Cause' }));
    await fireEvent.input(ui.getByLabelText('Cause description'), { target: { value: 'Draft' } });
    await fireEvent.keyDown(ui.getByRole('dialog', { name: 'Add cause' }), { key: 'Escape' });
    expect(ui.queryByRole('dialog')).toBeNull();
    expect(data.branches[0].causes).toEqual([]);
  });
});

// The whole diagram is unsaved text for the leave prompt, with what is still
// being typed in a dialog: closing the window dropped it without asking.
describe('SigmaFishbone unsaved text', () => {
  const stored = (): FishboneData => ({
    problem_statement: 'Late orders',
    branches: [{ category: 'Man', causes: [{ id: 'cause-1', description: 'Late delivery', is_root_cause: false, five_whys: ['No van'], evidence: '' }] }],
  });

  it('is nothing in a new diagram, though the usual categories were filled in', async () => {
    const data: FishboneData = { problem_statement: '', branches: [] };
    const ui = render(SigmaFishbone, { props: { projectId: 's1', data, stored: data } });
    await waitFor(() => expect(data.branches).toHaveLength(6));
    expect(autosave.hasDirty()).toBe(false);
    ui.unmount();
    expect(autosave.hasDirty()).toBe(false);
  });

  it('is saved from the diagram, and stays unsaved with the reason if that fails', async () => {
    const ui = render(SigmaFishbone, { props: { projectId: 's1', data: stored(), stored: stored() } });
    await fireEvent.input(ui.getByDisplayValue('Late orders'), { target: { value: 'Late returns' } });
    expect(autosave.hasDirty()).toBe(true);
    saveFishbone.mockRejectedValueOnce(new Error('disk is full'));
    expect(await autosave.saveAll()).toBe(false);
    expect(autosave.lastError).toBe('disk is full');

    await fireEvent.click(ui.getByRole('button', { name: /save/i }));
    await waitFor(() => expect(autosave.hasDirty()).toBe(false));
    expect(saveFishbone.mock.calls.at(-1)).toMatchObject(['s1', { problem_statement: 'Late returns' }, stored()]);
  });

  it('includes the whys being typed, unless they are cancelled', async () => {
    const ui = render(SigmaFishbone, { props: { projectId: 's1', data: stored(), stored: stored() } });
    await fireEvent.keyDown(ui.getByRole('button', { name: 'Late delivery' }), { key: 'Enter' });
    expect(autosave.hasDirty()).toBe(false);
    await fireEvent.input(ui.getByRole('textbox', { name: 'Five whys for this cause' }), { target: { value: 'No van\nNo budget' } });
    expect(autosave.hasDirty()).toBe(true);
    expect(await autosave.saveAll()).toBe(true);
    expect(saveFishbone.mock.calls[0][1].branches[0].causes[0].five_whys).toEqual(['No van', 'No budget']);

    // Stored, but no longer wanted: the diagram without them is unsaved.
    await fireEvent.click(ui.getByRole('button', { name: 'Cancel' }));
    expect(autosave.hasDirty()).toBe(true);
  });

  it('includes the mark and evidence being entered, unless they are cancelled', async () => {
    const ui = render(SigmaFishbone, { props: { projectId: 's1', data: stored(), stored: stored() } });
    const open = () => fireEvent.keyDown(ui.getByRole('button', { name: 'Late delivery' }), { key: 'Enter' });
    await open();
    await fireEvent.click(ui.getByRole('checkbox', { name: 'This is a root cause' }));
    await fireEvent.input(ui.getByRole('textbox', { name: 'Evidence' }), { target: { value: 'Van log' } });
    expect(autosave.hasDirty()).toBe(true);
    await fireEvent.click(ui.getByRole('button', { name: 'Cancel' }));
    expect(autosave.hasDirty()).toBe(false);

    await open();
    expect(ui.getByRole('checkbox', { name: 'This is a root cause' })).not.toBeChecked();
    await fireEvent.click(ui.getByRole('checkbox', { name: 'This is a root cause' }));
    await fireEvent.input(ui.getByRole('textbox', { name: 'Evidence' }), { target: { value: 'Van log' } });
    expect(await autosave.saveAll()).toBe(true);
    expect(saveFishbone.mock.calls[0][1].branches[0].causes[0]).toMatchObject({ is_root_cause: true, evidence: 'Van log', five_whys: ['No van'] });
  });

  it('includes the cause being typed', async () => {
    const ui = render(SigmaFishbone, { props: { projectId: 's1', data: stored(), stored: stored() } });
    await fireEvent.click(ui.getByRole('button', { name: '+ Add Cause' }));
    expect(autosave.hasDirty()).toBe(false);
    await fireEvent.input(ui.getByLabelText('Cause description'), { target: { value: ' No driver ' } });
    expect(await autosave.saveAll()).toBe(true);
    expect(saveFishbone.mock.calls[0][1].branches[0].causes.map((cause) => [cause.id, cause.description]))
      .toEqual([['cause-1', 'Late delivery'], ['cause-2', 'No driver']]);
  });
});
