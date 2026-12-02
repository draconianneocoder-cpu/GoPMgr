// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';

import ImportLimitsSection from './ImportLimitsSection.svelte';
import { t } from '../i18n/i18n.svelte';

const desktopApiMock = vi.hoisted(() => ({ current: {} as Record<string, ReturnType<typeof vi.fn>> }));
vi.mock('../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

function wire(taskLimit: number, source = 'default', setAt = '') {
  return {
    task_limit: taskLimit, assignment_limit: taskLimit * 2, resource_limit: taskLimit, link_limit: taskLimit * 4,
    source, set_at: setAt, default_task_limit: 100_000, min_task_limit: 50_000, max_task_limit: 2_500_000, step: 50_000,
  };
}

function install(current = wire(100_000)) {
  const api = {
    GetImportLimits: vi.fn(async () => current),
    SetImportTaskLimit: vi.fn(async (n: number) => wire(n, 'manual', '2026-12-01T12:00:00Z')),
    ResetImportLimits: vi.fn(async () => wire(100_000)),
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
