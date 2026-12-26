// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { fireEvent, render, waitFor, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import ProcurementCatalog from './ProcurementCatalog.svelte';
import { expectExactText } from '../__test_harness__/exact-text';
import { autosave } from '../../autosave.svelte';
import {
  cancelNavigation,
  navigation,
  requestNavigation,
  saveAndContinueNavigation,
  session as navSession,
} from '../../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

function installApp() {
  const app = {
    ListCatalogVendors: vi.fn(async () => [{ id: 'vendor-1', version: 1, name: 'Acme Supply', address: '10 Main St', phone: '555', fax: '556', email: 'orders@example.test', primary_contact: 'Dana', notes: '', archived: false, created_at: '', updated_at: '' }]),
    ListCatalogItems: vi.fn(async () => [{ id: 'item-1', version: 1, name: 'Concrete mix', sku: 'CM-42', kind: 'material', default_unit: 'bag', description: '', archived: false, created_at: '', updated_at: '' }]),
    SaveCatalogVendor: vi.fn(async (vendor) => ({ ...vendor, id: vendor.id || 'vendor-2', version: 1 })),
    SaveCatalogItem: vi.fn(async (item) => ({ ...item, id: item.id || 'item-2', version: 1 })),
  };
  desktopApiMock.current = app;
  return app;
}

describe('ProcurementCatalog', () => {
  it('keeps SKUs, units and the search as typed', async () => {
    installApp();
    const ui = render(ProcurementCatalog);
    await fireEvent.click(await ui.findByRole('button', { name: 'New item' }));

    expectExactText(
      ui.getByLabelText('SKU'),
      ui.getByLabelText('Default unit'),
      ui.getByLabelText('Search suppliers, contacts, items, or SKU'),
    );
  });

  it('searches the reusable supplier and item library and saves all supplier contact fields', async () => {
    const app = installApp();
    const ui = render(ProcurementCatalog);
    expect(await ui.findByText('Acme Supply')).toBeInTheDocument();
    expect(await ui.findByText('Concrete mix')).toBeInTheDocument();
    await fireEvent.click(ui.getByRole('button', { name: 'New supplier' }));
    const dialog = ui.getByRole('dialog');
    const fields = dialog.querySelectorAll('input');
    await fireEvent.input(fields[0], { target: { value: 'Northwind' } });
    await fireEvent.input(fields[1], { target: { value: 'Morgan' } });
    await fireEvent.input(fields[2], { target: { value: '555-0100' } });
    await fireEvent.input(fields[3], { target: { value: '555-0101' } });
    await fireEvent.input(fields[4], { target: { value: 'orders@northwind.test' } });
    await fireEvent.click(ui.getByRole('button', { name: 'Save supplier' }));
    await waitFor(() => expect(app.SaveCatalogVendor).toHaveBeenCalledTimes(1));
    expect(app.SaveCatalogVendor.mock.calls[0][0]).toMatchObject({ name: 'Northwind', primary_contact: 'Morgan', phone: '555-0100', fax: '555-0101', email: 'orders@northwind.test' });
  });
});


// Owner decision 2026-11-24 ("All five forms"): an open supplier or item
// dialog asks before it is discarded by leaving the view.
describe('ProcurementCatalog unsaved dialog', () => {
  afterEach(() => {
    autosave.discardAll();
    cancelNavigation();
    navigation.saving = false;
    navigation.error = '';
  });

  it('asks before leaving with a typed supplier, then saves it', async () => {
    const app = installApp();
    const ui = render(ProcurementCatalog);
    await fireEvent.click(await ui.findByRole('button', { name: 'New supplier' }));
    requestNavigation('project_settings');
    expect(navigation.pending).toBeNull(); // an empty dialog holds nothing
    await waitFor(() => expect(navSession.view).toBe('project_settings'));

    navSession.view = 'procurement_catalog' as typeof navSession.view;
    await fireEvent.input(ui.getByLabelText('Name'), { target: { value: 'Bolt Co' } });
    requestNavigation('project_settings');
    expect(navigation.pending?.view).toBe('project_settings');

    await saveAndContinueNavigation();
    expect(app.SaveCatalogVendor).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: '', name: 'Bolt Co' }));
    expect(navSession.view).toBe('project_settings');
    expect(ui.queryByRole('dialog')).toBeNull();
  });

  // A save closes the dialog, so text typed meanwhile, or a dialog opened
  // meanwhile, would be lost. jsdom does not enforce `inert`, so this checks
  // the property.
  it.each([
    ['supplier', 'SaveCatalogVendor'],
    ['item', 'SaveCatalogItem'],
  ] as const)('locks the %s dialog while it is saved, and gives it the focus back if that fails', async (kind, save) => {
    const app = installApp();
    let fail!: () => void;
    app[save].mockImplementationOnce(() => new Promise((_, reject) => { fail = () => reject(new Error('disk is full')); }));
    const ui = render(ProcurementCatalog);
    await fireEvent.click(await ui.findByRole('button', { name: `New ${kind}` }));
    await fireEvent.input(ui.getByLabelText('Name'), { target: { value: 'Bolt' } });
    const dialog = ui.getByRole('dialog');
    const form = dialog.querySelector('form') as HTMLFormElement;
    await fireEvent.submit(form);
    expect(form.inert).toBe(true);
    requestNavigation('portfolio');
    await saveAndContinueNavigation();
    expect(navigation.error).toMatch(/still being saved/i);
    cancelNavigation();
    expect(app[save]).toHaveBeenCalledOnce();
    await fireEvent.keyDown(dialog, { key: 'Escape' });
    await fireEvent.click(ui.getByRole('button', { name: kind === 'item' ? 'New supplier' : 'New item' }));
    expect(ui.getByRole('dialog')).toBe(dialog);

    (document.activeElement as HTMLElement).blur(); // as a browser does for an inert field
    fail();
    await waitFor(() => expect(form.inert).toBe(false));
    expect(ui.getByLabelText('Name')).toHaveValue('Bolt');
    await waitFor(() => expect(document.activeElement).toBe(dialog));
    await fireEvent.keyDown(dialog, { key: 'Escape' });
    expect(ui.queryByRole('dialog')).toBeNull();
  });

  it('keeps the next dialog locked when the list refresh of the save before it ends', async () => {
    const app = installApp();
    const ui = render(ProcurementCatalog);
    await fireEvent.click(await ui.findByRole('button', { name: 'New supplier' }));
    await fireEvent.input(ui.getByLabelText('Name'), { target: { value: 'Bolt Co' } });
    let refreshed!: () => void;
    app.ListCatalogVendors.mockImplementationOnce(() => new Promise((resolve) => { refreshed = () => resolve([]); }));
    await fireEvent.click(ui.getByRole('button', { name: 'Save supplier' }));
    await waitFor(() => expect(ui.queryByRole('dialog')).toBeNull());

    await fireEvent.click(ui.getByRole('button', { name: 'New item' }));
    await fireEvent.input(ui.getByLabelText('Name'), { target: { value: 'Bolt' } });
    let stored!: () => void;
    app.SaveCatalogItem.mockImplementationOnce((item) => new Promise((resolve) => { stored = () => resolve(item); }));
    const form = ui.getByRole('dialog').querySelector('form') as HTMLFormElement;
    await fireEvent.submit(form);
    refreshed();
    await new Promise((resolve) => setTimeout(resolve));
    expect(form.inert).toBe(true);
    await fireEvent.submit(form);
    expect(app.SaveCatalogItem).toHaveBeenCalledTimes(1);
    stored();
    await waitFor(() => expect(ui.queryByRole('dialog')).toBeNull());
  });
});

// Keyboard focus moves into the dialog when it opens and returns to the
// control that opened it when it closes (modalFocus, owned by
// modal-focus.test.ts; 2026-11-24 dialog focus audit).
describe('ProcurementCatalog dialog focus', () => {
  it.each([
    ['supplier', 'New supplier', 'Save supplier', 'SaveCatalogVendor'],
    ['item', 'New item', 'Save item', 'SaveCatalogItem'],
  ] as const)('shows a failed %s save in the dialog, not on the page behind it, and forgets it when the dialog closes', async (_kind, open, save, method) => {
    const app = installApp();
    app[method].mockRejectedValueOnce(new Error('database is locked'));
    const ui = render(ProcurementCatalog);
    await fireEvent.click(await ui.findByRole('button', { name: open }));
    const dialog = ui.getByRole('dialog');
    await fireEvent.input(within(dialog).getByLabelText('Name'), { target: { value: 'Northwind' } });
    await fireEvent.click(within(dialog).getByRole('button', { name: save }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('Save failed: Error: database is locked');
    expect(ui.getAllByRole('alert')).toHaveLength(1);

    await fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    expect(ui.queryByRole('dialog')).toBeNull();
    expect(ui.queryByRole('alert')).toBeNull();
  });

  it('names the dialog, takes focus, closes on Escape and returns focus to New supplier', async () => {
    installApp();
    const ui = render(ProcurementCatalog);
    const opener = await ui.findByRole('button', { name: 'New supplier' });
    opener.focus();
    await fireEvent.click(opener);
    const dialog = ui.getByRole('dialog', { name: 'New supplier' });
    await waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true));

    await fireEvent.keyDown(dialog, { key: 'Escape' });
    expect(ui.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(opener);
  });
});

describe('ProcurementCatalog overlapping searches', () => {
  const supplier = (name: string) => [{ id: name, version: 1, name, address: '', phone: '', fax: '', email: '', primary_contact: '', notes: '', archived: false, created_at: '', updated_at: '' }];

  it('keeps the results of the newest search when an older one answers last', async () => {
    const app = installApp();
    const ui = render(ProcurementCatalog);
    await ui.findByText('Acme Supply');
    const replies = new Map<string, { resolve: (value: unknown) => void; reject: (reason: Error) => void }>();
    app.ListCatalogVendors.mockImplementation(((query: string) =>
      new Promise((resolve, reject) => { replies.set(query, { resolve, reject }); })) as never);
    const box = ui.getByLabelText(/^Search suppliers/);
    for (const query of ['b', 'bo', 'bol', 'bolt']) {
      await fireEvent.input(box, { target: { value: query } });
      await fireEvent.keyDown(box, { key: 'Enter' });
    }

    replies.get('bo')!.resolve(supplier('Bookends Ltd'));
    await new Promise((resolve) => setTimeout(resolve));
    expect(ui.getByText('Loading reusable catalog…')).toBeInTheDocument();
    replies.get('bolt')!.resolve(supplier('Bolt Co'));
    await ui.findByText('Bolt Co');
    replies.get('b')!.resolve(supplier('Bakery Ltd'));
    replies.get('bol')!.reject(new Error('late failure'));
    await new Promise((resolve) => setTimeout(resolve));
    expect(ui.getByText('Bolt Co')).toBeInTheDocument();
    expect(ui.queryByRole('alert')).toBeNull();
  });
});
