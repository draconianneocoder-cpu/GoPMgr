// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';

import ImportLimitsSection from './ImportLimitsSection.svelte';
import { heavyWork } from '../heavy-work.svelte';
import { t } from '../i18n/i18n.svelte';

const desktopApiMock = vi.hoisted(() => ({ current: {} as Record<string, ReturnType<typeof vi.fn>> }));
vi.mock('../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

function wire(taskLimit: number, source = 'default', setAt = '') {
  return {
    task_limit: taskLimit, assignment_limit: taskLimit * 2, resource_limit: taskLimit, link_limit: taskLimit * 4,
    source, set_at: setAt, default_task_limit: 100_000, min_task_limit: 50_000, max_task_limit: 2_500_000, step: 50_000,
    measurement_supported: true,
    measurement: null as unknown,
  };
}

// A measurement recommending up to 200,000 tasks.
function report(overrides: Record<string, unknown> = {}) {
  const step = (tasks: number, secs: number) => ({ tasks, estimated_seconds: secs, estimated_bytes: tasks * 5000, slow: secs > 300 });
  return {
    measured_at: '2026-12-02T08:00:00Z', os: 'darwin', arch: 'arm64', cpus: 10,
    total_memory_bytes: 16_000_000_000, available_memory_bytes: 0, available_known: false,
    samples: [], stopped_early: '', bytes_per_task: 5000, seconds_per_task: 0.0001, superlinear: false,
    extrapolation_cap: 400_000, recommended_tasks: 200_000, below_default: false,
    steps: [step(150_000, 15), step(200_000, 400)],
    ...overrides,
  };
}

function install(current = wire(100_000)) {
  const api = {
    GetImportLimits: vi.fn(async () => current),
    SetImportTaskLimit: vi.fn(async (n: number) => wire(n, 'manual', '2026-12-01T12:00:00Z')),
    ResetImportLimits: vi.fn(async () => wire(100_000)),
    MeasureImportCapacity: vi.fn(async () => report()),
  };
  desktopApiMock.current = api;
  return api;
}

async function openEditor() {
  const api = install();
  const utils = render(ImportLimitsSection);
  await fireEvent.click(await utils.findByRole('button', { name: t('importLimits.change') }));
  const select = utils.getByRole('combobox', { name: t('importLimits.taskLimit') }) as HTMLSelectElement;
  const apply = utils.getByRole('button', { name: t('importLimits.apply') }) as HTMLButtonElement;
  return { api, utils, select, apply };
}

describe('ImportLimitsSection', () => {
  it('states the limits for each element', async () => {
    install();
    const { findByText } = render(ImportLimitsSection);
    expect(await findByText(/up to 100,000 tasks, 200,000 assignments, 100,000 resources and 400,000 links/)).toBeInTheDocument();
    expect(await findByText(/This is the default limit\./)).toBeInTheDocument();
  });

  it('offers every step from 50,000 to 2,500,000, marking the default', async () => {
    const { select } = await openEditor();
    expect(select.options).toHaveLength(50);
    expect(select.options[0].textContent?.trim()).toBe('50,000');
    expect(select.options[1].textContent?.trim()).toBe('100,000 (default)');
    expect(select.options[49].textContent?.trim()).toBe('2,500,000');
  });

  it('shows the warning when raising, and applies only once it is confirmed', async () => {
    const { api, utils, select, apply } = await openEditor();
    expect(utils.queryByRole('note')).toBeNull();

    await fireEvent.change(select, { target: { value: '150000' } });
    expect(utils.getByRole('note')).toHaveTextContent(t('importLimits.warningTitle'));
    expect(apply.disabled).toBe(true);
    await fireEvent.click(apply);
    expect(api.SetImportTaskLimit).not.toHaveBeenCalled();

    await fireEvent.click(utils.getByRole('checkbox', { name: t('importLimits.acknowledge') }));
    expect(apply.disabled).toBe(false);
    await fireEvent.click(apply);
    await waitFor(() => expect(api.SetImportTaskLimit).toHaveBeenCalledWith(150_000, 'manual', true));
    expect(await utils.findByRole('status')).toHaveTextContent('Import limit set to 150,000 tasks.');
    expect(await utils.findByText(/up to 150,000 tasks, 300,000 assignments/)).toBeInTheDocument();
  });

  it('asks again after a different value is chosen', async () => {
    const { utils, select, apply } = await openEditor();
    await fireEvent.change(select, { target: { value: '150000' } });
    await fireEvent.click(utils.getByRole('checkbox', { name: t('importLimits.acknowledge') }));
    await fireEvent.change(select, { target: { value: '500000' } });
    expect((utils.getByRole('checkbox', { name: t('importLimits.acknowledge') }) as HTMLInputElement).checked).toBe(false);
    expect(apply.disabled).toBe(true);
  });

  it('lowers the limit without the warning', async () => {
    const { api, utils, select, apply } = await openEditor();
    await fireEvent.change(select, { target: { value: '50000' } });
    expect(utils.queryByRole('note')).toBeNull();
    await fireEvent.click(apply);
    await waitFor(() => expect(api.SetImportTaskLimit).toHaveBeenCalledWith(50_000, 'manual', false));
  });

  it('resets a limit the user set', async () => {
    const api = install(wire(300_000, 'manual', '2026-12-01T12:00:00Z'));
    const { findByRole, findByText } = render(ImportLimitsSection);
    await fireEvent.click(await findByRole('button', { name: 'Reset to 100,000' }));
    await waitFor(() => expect(api.ResetImportLimits).toHaveBeenCalled());
    expect(await findByText('Import limit reset to 100,000 tasks.')).toBeInTheDocument();
  });

  it('shows a refusal from the app', async () => {
    const { api, utils, select, apply } = await openEditor();
    api.SetImportTaskLimit.mockRejectedValueOnce(new Error('disk full'));
    await fireEvent.change(select, { target: { value: '50000' } });
    await fireEvent.click(apply);
    expect(await utils.findByRole('alert')).toHaveTextContent('Could not change the import limit: disk full');
  });
});

describe('ImportLimitsSection measurement', () => {
  // The measurement can wait for another large task, also for one in another
  // open copy of GoPMgr. It must not claim to be at work before its turn.
  it('says that it waits, and says that it measures only once it does', async () => {
    const api = install();
    api.MeasureImportCapacity.mockImplementationOnce(() => new Promise(() => {}));
    const utils = render(ImportLimitsSection);
    await fireEvent.click(await utils.findByRole('button', { name: t('importLimits.measure') }));
    try {
      heavyWork.receive({ revision: 1, running: '', waiting: ['import_measurement'] });
      await waitFor(() => expect(utils.getByRole('status')).toHaveTextContent('Waiting for another task to finish…'));
      expect(utils.queryByText(/Measuring this computer/)).toBeNull();
      heavyWork.receive({ revision: 2, running: 'import_measurement', waiting: ['report'] });
      await waitFor(() => expect(utils.getByRole('status')).toHaveTextContent(/^Measuring this computer/));
    } finally {
      heavyWork.reset();
    }
  });

  async function measured(r = report()) {
    const api = install();
    let finish!: (v: unknown) => void;
    api.MeasureImportCapacity.mockImplementationOnce(() => new Promise((resolve) => (finish = resolve)));
    const utils = render(ImportLimitsSection);
    const button = (await utils.findByRole('button', { name: t('importLimits.measure') })) as HTMLButtonElement;
    await fireEvent.click(button);
    expect(button.disabled).toBe(true);
    expect(utils.getByRole('status')).toHaveTextContent(t('importLimits.measuring'));
    finish(r);
    await waitFor(() => expect(button.disabled).toBe(false));
    return { api, utils };
  }

  it('says what it measures and reports the computer and the cost per task', async () => {
    const { utils } = await measured();
    expect(utils.getByText(t('importLimits.scope'))).toBeInTheDocument();
    expect(utils.getByText(/Total memory: 16 GB\./)).toBeInTheDocument();
    expect(utils.getByText(/How much memory is available is not known here/)).toBeInTheDocument();
    expect(utils.getByText(/Processors: 10\./)).toBeInTheDocument();
    expect(utils.getByText(/used up to 5 kB of memory and 0\.1 ms per task/)).toBeInTheDocument();
    expect(utils.getByRole('status')).toHaveTextContent('Recommended: up to 200,000 tasks.');
  });

  it('requires confirmation even within the recommendation', async () => {
    const { api, utils } = await measured();
    const select = utils.getByRole('combobox', { name: t('importLimits.measuredChoice') }) as HTMLSelectElement;
    expect(Array.from(select.options, (o) => o.textContent?.trim())).toEqual([
      '150,000 tasks, about 15 sec', '200,000 tasks, about 7 min, slow',
    ]);
    await fireEvent.change(select, { target: { value: '200000' } });
    const use = utils.getByRole('button', { name: t('importLimits.applyMeasured') }) as HTMLButtonElement;
    expect(utils.getByRole('note')).toHaveTextContent(t('importLimits.warningTitle'));
    expect(use.disabled).toBe(true);
    await fireEvent.click(use);
    expect(api.SetImportTaskLimit).not.toHaveBeenCalled();
    await fireEvent.click(utils.getByRole('checkbox', { name: t('importLimits.acknowledge') }));
    expect(use.disabled).toBe(false);
    await fireEvent.click(use);
    await waitFor(() => expect(api.SetImportTaskLimit).toHaveBeenCalledWith(200_000, 'measured', true));
  });

  it('clears confirmation when the choice changes or the computer is measured again', async () => {
    const { api, utils } = await measured();
    const select = utils.getByRole('combobox', { name: t('importLimits.measuredChoice') });
    const use = utils.getByRole('button', { name: t('importLimits.applyMeasured') }) as HTMLButtonElement;
    const checkbox = utils.getByRole('checkbox', { name: t('importLimits.acknowledge') });
    await fireEvent.click(checkbox);
    expect(use.disabled).toBe(false);
    await fireEvent.change(select, { target: { value: '200000' } });
    expect(checkbox).not.toBeChecked();
    expect(use.disabled).toBe(true);

    await fireEvent.change(select, { target: { value: '150000' } });
    await fireEvent.click(checkbox);
    expect(use.disabled).toBe(false);
    await fireEvent.click(utils.getByRole('button', { name: t('importLimits.measure') }));
    await waitFor(() => expect(utils.getByRole('status')).toHaveTextContent('Recommended: up to 200,000 tasks.'));
    expect(select).toHaveValue('150000');
    expect(checkbox).not.toBeChecked();
    expect(use.disabled).toBe(true);
    expect(api.SetImportTaskLimit).not.toHaveBeenCalled();
  });

  it('offers no measured limit when the measurement does not support one', async () => {
    const { utils } = await measured(report({ superlinear: true, stopped_early: 'time', below_default: true, recommended_tasks: 0, steps: [] }));
    expect(utils.getByText(t('importLimits.reportSuperlinear'))).toBeInTheDocument();
    expect(utils.getByText(t('importLimits.reportStoppedTime'))).toBeInTheDocument();
    expect(utils.getAllByText(/does not support a limit above the default of 100,000 tasks/)).toHaveLength(1);
    expect(utils.getByRole('status')).toHaveTextContent(t('importLimits.measured'));
    expect(utils.queryByRole('combobox', { name: t('importLimits.measuredChoice') })).toBeNull();
    // The manual setting is still there.
    expect(utils.getByRole('button', { name: t('importLimits.change') })).toBeInTheDocument();
  });

  it('shows a failed measurement', async () => {
    const api = install();
    api.MeasureImportCapacity.mockRejectedValueOnce(new Error('a measurement is already running'));
    const utils = render(ImportLimitsSection);
    await fireEvent.click(await utils.findByRole('button', { name: t('importLimits.measure') }));
    expect(await utils.findByRole('alert')).toHaveTextContent('The measurement did not finish: a measurement is already running');
  });
});

describe('ImportLimitsSection where measuring is unavailable', () => {
  it('disables Measure, says why, and keeps the manual setting', async () => {
    const api = install({ ...wire(100_000), measurement_supported: false });
    const utils = render(ImportLimitsSection);
    const button = (await utils.findByRole('button', { name: t('importLimits.measure') })) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    expect(utils.getByText(t('importLimits.measureUnavailable'))).toBeInTheDocument();
    expect(utils.queryByText(t('importLimits.scope'))).toBeNull();
    await fireEvent.click(button);
    expect(api.MeasureImportCapacity).not.toHaveBeenCalled();
    expect(utils.getByRole('button', { name: t('importLimits.change') })).toBeInTheDocument();
  });
});
