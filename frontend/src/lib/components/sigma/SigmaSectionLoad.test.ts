// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render } from '@testing-library/svelte';
import type { Component } from 'svelte';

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
});

const sections: { name: string; component: Component<{ projectID: string }>; get: string; stored: unknown; shows: string }[] = [
  {
    name: 'SIPOC', component: SigmaSIPOC, get: 'SigmaGetSIPOC', shows: 'Order fulfilment',
    stored: { project_id: 's1', process_name: 'Order fulfilment', process_scope: '', start_trigger: '', end_trigger: '', elements: [] },
  },
  {
    name: 'VoC', component: SigmaVoCCTQ, get: 'SigmaGetVoC', shows: 'Fast delivery',
    stored: { project_id: 's1', entries: [{ id: 'v1', customer_need: 'Fast delivery', ctq: '', lower_spec: 0, upper_spec: 0, measurement: '', data_collection: '', priority: 3, source: '' }] },
  },
  {
    name: 'solutions', component: SigmaSolutionMatrix, get: 'SigmaGetSolutions', shows: 'New fixture',
    stored: [{ id: 'sol-1', title: 'New fixture', description: '', impact: 8, effort: 3, risk: 2, cost: 0, selected: false, status: 'pilot' }],
  },
  {
    name: 'control plan', component: SigmaControlPlan, get: 'SigmaGetControlPlan', shows: 'Welding',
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
