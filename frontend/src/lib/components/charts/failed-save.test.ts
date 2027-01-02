// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Component } from 'svelte';

import { autosave } from '../../autosave.svelte';
import { t } from '../../i18n/i18n.svelte';
import { cancelNavigation, navigation, requestNavigation, saveAndContinueNavigation, session } from '../../session.svelte';
import ActivityEditor from './ActivityEditor.svelte';
import CauseEffectEditor from './CauseEffectEditor.svelte';
import CPMEditor from './CPMEditor.svelte';
import FishboneEditor from './FishboneEditor.svelte';
import GanttEditor from './GanttEditor.svelte';
import MatrixEditor from './MatrixEditor.svelte';
import NetworkEditor from './NetworkEditor.svelte';
import ParetoEditor from './ParetoEditor.svelte';
import PERTEditor from './PERTEditor.svelte';
import RACIEditor from './RACIEditor.svelte';
import RiskMatrixEditor from './RiskMatrixEditor.svelte';
import StakeholderEditor from './StakeholderEditor.svelte';
import SWOTEditor from './SWOTEditor.svelte';
import WBSEditor from './WBSEditor.svelte';
import WorkflowEditor from './WorkflowEditor.svelte';

const backend = vi.hoisted(() => ({ current: {} as Record<string, unknown> }));
vi.mock('../../desktop-api', () => ({ get desktopApi() { return backend.current; } }));

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  autosave.discardAll();
  session.editingId = null;
});

const layered = { nodes: [], edges: [] };
const tree = { id: 'r', title: 'Site', label: 'Root', children: [] };

// Editors reported a failed save as a failed layout, or in the style of a
// success, and after a later save the diagram still did not show the change.
describe('an edit whose save fails', () => {
  it.each([
    ['network', NetworkEditor, layered, '+ Node'],
    ['pert', PERTEditor, layered, '+ Node'],
    ['cpm', CPMEditor, layered, '+ Node'],
    ['gantt', GanttEditor, layered, '+ Task'],
    ['workflow', WorkflowEditor, layered, 'Subprocess'],
    ['activity', ActivityEditor, { swimlanes: [], ...layered }, '+ Swimlane'],
    ['stakeholder', StakeholderEditor, { stakeholders: [] }, '+ Stakeholder'],
    ['wbs', WBSEditor, { root: tree }, '+ Child'],
    ['cause and effect', CauseEffectEditor, { effect: '', root: tree }, '+ Child cause'],
    ['fishbone', FishboneEditor, { effect: '', categories: [] }, '+ Category'],
    ['swot', SWOTEditor, { title: 'S', strengths: [], weaknesses: [], opportunities: [], threats: [] }, '+ Add'],
    ['risk matrix', RiskMatrixEditor, { items: [] }, '+ Item'],
    ['raci', RACIEditor, { roles: [], tasks: [], assignments: {} }, '+ Task'],
    ['matrix', MatrixEditor, { title: 'M', rows: [], cols: [], cells: [] }, '+ Row'],
    ['pareto', ParetoEditor, { title: 'P', y_label: 'Count', items: [] }, '+ Item'],
  ] as [string, Component, unknown, string][])('is reported as such, and drawn once saved: %s', async (kind, Editor, doc, add) => {
    const stored = { id: 'c', project_id: 'p', kind: 'k', title: 'Chart', data: JSON.stringify(doc), config: '{}', version: 1 };
    const opened = stored.data;
    let failing = true;
    let laidOut = '';
    const quadrants = kind === 'swot' ? [{ key: 'S', title: 'Strengths', items: [], tone: 'green', row: 0, col: 0 }] : [];
    const empty = { nodes: [], edges: [], rows: [], deps: [], swimlanes: [], roles: [], tasks: [], points: [], quadrants, critical_path: [], horizon: 0, anchored: false, width: 1, height: 1, validation: { error_count: 0 } };
    backend.current = new Proxy({
      GetChart: async () => ({ ...stored }),
      SaveChart: async (next: typeof stored) => {
        if (failing) throw new Error('disk is full');
        return { ...Object.assign(stored, next, { version: stored.version + 1 }) };
      },
      LayoutChart: async () => {
        laidOut = stored.data;
        return { body: { ...empty, layout: empty } };
      },
    } as Record<string, unknown>, { get: (target, name: string) => target[name] ?? vi.fn(async () => []) });
    session.editingId = 'c';
    const register = vi.spyOn(autosave, 'register');
    const ui = render(Editor);
    await waitFor(() => expect(register).toHaveBeenCalled());
    if (kind !== 'matrix') await waitFor(() => expect(laidOut).not.toBe('')); // SWOT shows its lists once laid out
    // Two editors add a named item.
    const name = kind === 'raci' ? ui.getByPlaceholderText(t('raci.newTask.example')) : ui.queryByLabelText('New row');
    if (name) await fireEvent.input(name, { target: { value: 'Dig' } });
    await fireEvent.click(ui.getAllByText(add, { selector: 'button' })[0]);

    const alert = await ui.findByRole('alert');
    expect(alert).toHaveTextContent(/^Save failed: .*disk is full/);
    expect(ui.queryAllByRole('status').map((s) => s.textContent).join()).not.toMatch(/fail|full/i);
    expect(stored.data).toBe(opened);

    failing = false;
    await fireEvent.click(ui.getAllByText('Save', { selector: 'button', exact: true })[0]);
    await waitFor(() => expect(stored.data).not.toBe(opened));
    if (kind !== 'matrix') await waitFor(() => expect(laidOut).toBe(stored.data)); // a matrix is drawn from its document
    await waitFor(() => expect(ui.queryByRole('alert')).toBeNull());
  });
});

it('keeps CPM edits and size guidance when Save and Continue fails', async () => {
  const chart = { id: 'c', project_id: 'p', kind: 'cpm', title: 'Plan', data: JSON.stringify(layered), config: '{}', version: 1 };
  const save = vi.fn(async (next: typeof chart) => ({ ...next, version: 2 }));
  const refusal = new Error('Invalid runtime call: assembled body too large');
  save.mockRejectedValueOnce(refusal).mockRejectedValueOnce(refusal);
  backend.current = {
    GetChart: async () => chart,
    SaveChart: save,
    LayoutChart: async () => ({ body: { nodes: [], edges: [], critical_path: [], width: 1, height: 1 } }),
  };
  session.editingId = chart.id;
  const register = vi.spyOn(autosave, 'register');
  const ui = render(CPMEditor);
  await waitFor(() => expect(register).toHaveBeenCalled());
  await fireEvent.click(ui.getByRole('button', { name: '+ Node' }));
  expect(await ui.findByRole('alert')).toHaveTextContent('too large to save');

  requestNavigation('dashboard');
  try {
    await saveAndContinueNavigation();
    expect(navigation.pending?.view).toBe('dashboard');
    expect(navigation.error).toBe(t('chartConflict.tooLarge'));
  } finally {
    cancelNavigation();
  }
  expect(autosave.hasDirty()).toBe(true);
  expect(await autosave.saveAll()).toBe(true);
  expect(JSON.parse(save.mock.calls[2][0].data).nodes).toHaveLength(1);
  expect(autosave.hasDirty()).toBe(false);
});
