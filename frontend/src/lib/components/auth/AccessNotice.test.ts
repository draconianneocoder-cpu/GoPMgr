// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';

import AccessNotice from './AccessNotice.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

let app: Record<string, ReturnType<typeof vi.fn>>;

function access(id: number, reason: string): AccountEvent {
  return { id, occurred_at: '2026-10-02T10:00:00Z', actor: 'alice', username: 'bob', action: 'admin_access', detail: reason };
}

beforeEach(() => {
  app = {
    MyDataAccessNotices: vi.fn(async () => [access(7, 'Ticket 7'), access(4, 'Ticket 4')]),
    AcknowledgeDataAccessNotices: vi.fn(async () => undefined),
  };
  desktopApiMock.current = app;
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe('AccessNotice', () => {
  it('lists who opened your data, when, and why', async () => {
    const utils = render(AccessNotice);
    const region = await utils.findByRole('region', { name: 'Administrators opened your data' });
    expect(region.textContent).toContain('Reason: Ticket 7');
    expect(region.textContent).toContain('Reason: Ticket 4');
    expect(region.textContent).toContain('alice opened your data on');
    expect(region.textContent).toContain('read only');
  });

  // The sentence is one catalog message; only the {actor} part is bold, so
  // a translation can put the name anywhere and it stays emphasized.
  it('bolds the administrator’s name inside the sentence', async () => {
    const utils = render(AccessNotice);
    const region = await utils.findByRole('region', { name: 'Administrators opened your data' });
    const names = [...region.querySelectorAll('li > span.font-semibold')].map((s) => s.textContent);
    expect(names).toEqual(['alice', 'alice']);
    expect(region.querySelector('li')?.textContent).toMatch(/^\s*alice opened your data on .+\.\s*Reason: Ticket 7\s*$/s);
  });

  it('acknowledges only what it showed, then disappears', async () => {
    app.MyDataAccessNotices.mockResolvedValueOnce([access(7, 'Ticket 7'), access(4, 'Ticket 4')]).mockResolvedValueOnce([]);
    const utils = render(AccessNotice);
    await fireEvent.click(await utils.findByRole('button', { name: "I've read this" }));
    expect(app.AcknowledgeDataAccessNotices).toHaveBeenCalledWith(7);
    await waitFor(() => expect(utils.queryByRole('region')).not.toBeInTheDocument());
  });

  it('keeps showing an access recorded while the notice was open', async () => {
    app.MyDataAccessNotices.mockResolvedValueOnce([access(4, 'Ticket 4')]).mockResolvedValueOnce([access(9, 'Ticket 9')]);
    const utils = render(AccessNotice);
    await fireEvent.click(await utils.findByRole('button', { name: "I've read this" }));
    expect(app.AcknowledgeDataAccessNotices).toHaveBeenCalledWith(4);
    expect((await utils.findByRole('region', { name: 'An administrator opened your data' })).textContent).toContain('Ticket 9');
  });

  it('says so, with a retry, when it cannot check', async () => {
    app.MyDataAccessNotices.mockRejectedValueOnce(new Error('system database unavailable')).mockResolvedValueOnce([access(4, 'Ticket 4')]);
    const utils = render(AccessNotice);
    expect((await utils.findByRole('alert')).textContent).toContain("couldn't check whether an administrator opened your data");
    await fireEvent.click(utils.getByRole('button', { name: 'Try again' }));
    expect(await utils.findByText('Reason: Ticket 4')).toBeInTheDocument();
  });

  it('stays when saving the acknowledgement fails', async () => {
    app.AcknowledgeDataAccessNotices.mockRejectedValueOnce(new Error('disk full'));
    const utils = render(AccessNotice);
    await fireEvent.click(await utils.findByRole('button', { name: "I've read this" }));
    expect((await utils.findByRole('alert')).textContent).toContain('disk full');
    expect(utils.getByRole('region', { name: 'Administrators opened your data' })).toBeInTheDocument();
  });

  it('says who made a new administrator key, when, and why', async () => {
    const newKey: AccountEvent = {
      id: 9, occurred_at: '2026-10-09T10:00:00Z', actor: 'alice', username: 'bob', action: 'escrow_key_new', detail: 'The recovery code is lost',
    };
    app.MyDataAccessNotices.mockResolvedValueOnce([newKey]).mockResolvedValueOnce([newKey, access(4, 'Ticket 4')]);
    const utils = render(AccessNotice);
    const region = await utils.findByRole('region', { name: 'A new administrator key was made' });
    expect(region.textContent).toContain('alice made a new administrator key on');
    expect(region.textContent).toContain('Reason: The recovery code is lost');
    expect(region.textContent).not.toContain('read only');
    utils.unmount();

    const both = render(AccessNotice);
    const mixed = await both.findByRole('region', { name: 'Administrator access to your data' });
    expect(mixed.textContent).toContain('alice opened your data on');
    expect(mixed.textContent).toContain('alice made a new administrator key on');
    await fireEvent.click(both.getByRole('button', { name: "I've read this" }));
    expect(app.AcknowledgeDataAccessNotices).toHaveBeenCalledWith(9);
  });

  it('shows nothing when no one opened your data', async () => {
    app.MyDataAccessNotices.mockResolvedValue([]);
    const utils = render(AccessNotice);
    await waitFor(() => expect(app.MyDataAccessNotices).toHaveBeenCalled());
    expect(utils.queryByRole('region')).not.toBeInTheDocument();
  });
});

// An account an administrator created before first sign-in replaced its
// key is told once to make new recovery codes. It is not an access.
describe('AccessNotice recovery codes', () => {
  const codesNotice: AccountEvent = {
    id: 9, occurred_at: '2026-11-30T10:00:00Z', actor: 'alice', username: 'bob',
    action: 'admin_recovery_codes_notice', detail: 'an administrator created this account and could have made its recovery codes',
  };

  it('has its own heading and is not counted as an access', async () => {
    app.MyDataAccessNotices.mockResolvedValue([codesNotice]);
    const utils = render(AccessNotice);
    const region = await utils.findByRole('region', { name: 'Make new recovery codes' });
    expect(region.textContent).toContain('alice created your account.');
    expect(region.textContent).toContain('App Settings, under Account');
    expect(region.textContent).not.toContain('opened your data');
    await fireEvent.click(utils.getByRole('button', { name: "I've read this" }));
    expect(app.AcknowledgeDataAccessNotices).toHaveBeenCalledWith(9);
  });

  it('uses the general heading alongside an access', async () => {
    app.MyDataAccessNotices.mockResolvedValue([codesNotice, access(4, 'Ticket 4')]);
    const utils = render(AccessNotice);
    const region = await utils.findByRole('region', { name: 'Administrator access to your data' });
    expect(region.textContent).toContain('alice opened your data on');
    expect(region.textContent).toContain('alice created your account.');
  });
});
