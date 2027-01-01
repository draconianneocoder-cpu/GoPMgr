// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, waitFor, within } from '@testing-library/svelte';

import AdminPanel from './AdminPanel.svelte';
import { expectExactText } from '../__test_harness__/exact-text';
import { session } from '../../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

function account(username: string, extra: Partial<Account> = {}): Account {
  return {
    username,
    display_name: username,
    data_dir: `/tmp/gopmgr/${username}`,
    created_at: '',
    last_login: '',
    is_admin: false,
    disabled: false,
    ...extra,
  };
}

let app: Record<string, ReturnType<typeof vi.fn>>;

beforeEach(() => {
  app = {
    AdminListUsers: vi.fn(async () => [account('alice', { is_admin: true }), account('bob')]),
    AdminListAccountEvents: vi.fn(async () => []),
    AdminSetUserDisabled: vi.fn(async () => undefined),
    AdminPurgeUser: vi.fn(async () => undefined),
    AdminRoles: vi.fn(async () => ({ super: 'alice' })),
  };
  desktopApiMock.current = app;
  session.user = account('alice', { is_admin: true });
});

afterEach(() => {
  cleanup();
  session.user = null;
  vi.restoreAllMocks();
});

// The row holding bob's actions: the username and display-name cells both
// read "bob", so find it from the cell with the font-mono username.
function bobRow(utils: ReturnType<typeof render>) {
  return utils.getAllByText('bob', { selector: 'td.font-mono' })[0].closest('tr') as HTMLElement;
}

describe('AdminPanel account removal', () => {
  it('offers Disable and Delete permanently for other accounts, and nothing for your own', async () => {
    const utils = render(AdminPanel);
    await waitFor(() => expect(utils.getByRole('button', { name: 'Disable account bob' })).toBeInTheDocument());

    expect(utils.getByRole('button', { name: 'Delete account bob permanently' })).toBeInTheDocument();
    expect(utils.queryByRole('button', { name: 'Disable account alice' })).not.toBeInTheDocument();
    expect(utils.queryByRole('button', { name: 'Delete account alice permanently' })).not.toBeInTheDocument();
  });

  it('disables an account only after confirmation and says its projects are kept', async () => {
    const utils = render(AdminPanel);
    await fireEvent.click(await utils.findByRole('button', { name: 'Disable account bob' }));

    expect(app.AdminSetUserDisabled).not.toHaveBeenCalled();
    expect(within(bobRow(utils)).getByText('Disable? Projects are kept.')).toBeInTheDocument();

    await fireEvent.click(within(bobRow(utils)).getByRole('button', { name: 'Confirm' }));
    await waitFor(() => expect(app.AdminSetUserDisabled).toHaveBeenCalledWith('bob', true));
    await waitFor(() => expect(app.AdminListUsers).toHaveBeenCalledTimes(2));
  });

  it('shows a disabled account and lets an administrator enable it', async () => {
    app.AdminListUsers.mockResolvedValue([account('alice', { is_admin: true }), account('bob', { disabled: true })]);
    const utils = render(AdminPanel);

    await fireEvent.click(await utils.findByRole('button', { name: 'Enable account bob' }));
    expect(within(bobRow(utils)).getByText('Disabled')).toBeInTheDocument();
    await fireEvent.click(within(bobRow(utils)).getByRole('button', { name: 'Confirm' }));
    await waitFor(() => expect(app.AdminSetUserDisabled).toHaveBeenCalledWith('bob', false));
  });

  it('deletes permanently only after the exact username is typed, and lists what is lost', async () => {
    const utils = render(AdminPanel);
    await fireEvent.click(await utils.findByRole('button', { name: 'Delete account bob permanently' }));

    const panel = utils.getByRole('group', { name: 'Permanently delete bob' });
    expect(panel).toHaveTextContent(/projects \(including encrypted ones\), certificates, exports, and recovery codes/);
    expect(panel).toHaveTextContent(/can't be\s+undone/);
    const input = within(panel).getByLabelText(/Type\s+bob\s+to confirm/);
    expectExactText(input);
    const confirm = within(panel).getByRole('button', { name: 'Delete permanently' });
    expect(confirm).toBeDisabled();

    for (const typed of ['Bob', 'bob ', 'bo']) {
      await fireEvent.input(input, { target: { value: typed } });
      expect(confirm).toBeDisabled();
    }
    await fireEvent.click(confirm);
    expect(app.AdminPurgeUser).not.toHaveBeenCalled();

    await fireEvent.input(input, { target: { value: 'bob' } });
    expect(confirm).toBeEnabled();
    await fireEvent.click(confirm);
    await waitFor(() => expect(app.AdminPurgeUser).toHaveBeenCalledWith('bob', 'bob'));
    expect(app.AdminPurgeUser).toHaveBeenCalledOnce();
  });

  it('reports an incomplete deletion as a deletion, not as a failure', async () => {
    const toasts = await import('../../toast.svelte');
    const toastSpy = vi.spyOn(toasts, 'showToast');
    app.AdminPurgeUser.mockRejectedValue(new Error(
      'the account was deleted, but part of its folder could not be removed; remove it by hand (/tmp/gopmgr/bob: permission denied)',
    ));
    const utils = render(AdminPanel);
    await fireEvent.click(await utils.findByRole('button', { name: 'Delete account bob permanently' }));
    const panel = utils.getByRole('group', { name: 'Permanently delete bob' });
    await fireEvent.input(within(panel).getByLabelText(/Type\s+bob\s+to confirm/), { target: { value: 'bob' } });
    await fireEvent.click(within(panel).getByRole('button', { name: 'Delete permanently' }));

    await waitFor(() => expect(toastSpy).toHaveBeenCalled());
    const [message] = toastSpy.mock.calls.at(-1)!;
    expect(message).toMatch(/^The account was deleted, but part of its folder could not be removed/);
    expect(message).toContain('/tmp/gopmgr/bob');
    expect(message).not.toMatch(/Delete failed/);
    expect(utils.queryByRole('group', { name: 'Permanently delete bob' })).not.toBeInTheDocument();
  });

  it('cancels a permanent deletion without calling the backend', async () => {
    const utils = render(AdminPanel);
    await fireEvent.click(await utils.findByRole('button', { name: 'Delete account bob permanently' }));
    const panel = utils.getByRole('group', { name: 'Permanently delete bob' });
    await fireEvent.input(within(panel).getByLabelText(/Type\s+bob\s+to confirm/), { target: { value: 'bob' } });
    await fireEvent.click(within(panel).getByRole('button', { name: 'Cancel' }));

    expect(utils.queryByRole('group', { name: 'Permanently delete bob' })).not.toBeInTheDocument();
    expect(app.AdminPurgeUser).not.toHaveBeenCalled();
  });
});

describe('AdminPanel last sign-in', () => {
  // Go sends a time that was never set as year 1.
  it('says Never for an account that has not signed in, and shows the date otherwise', async () => {
    app.AdminListUsers.mockResolvedValue([
      account('alice', { is_admin: true, last_login: '2026-06-15T12:00:00Z' }),
      account('bob', { last_login: '0001-01-01T00:00:00Z' }),
    ]);
    const utils = render(AdminPanel);
    await utils.findByRole('button', { name: 'Disable account bob' });

    expect(within(bobRow(utils)).getByText('Never')).toBeInTheDocument();
    expect(utils.getByText(new Date(2026, 5, 15).toLocaleDateString())).toBeInTheDocument();
    expect(utils.getAllByText('Never')).toHaveLength(1);
  });
});

describe('AdminPanel account history', () => {
  it('describes creations and role changes, and falls back for an unknown action', async () => {
    app.AdminListAccountEvents.mockResolvedValue([
      { id: 7, occurred_at: '2026-09-28T10:06:00Z', actor: 'alice', username: 'bob', action: 'renamed', detail: '' },
      { id: 6, occurred_at: '2026-09-28T10:05:00Z', actor: 'alice', username: 'bob', action: 'demoted', detail: '' },
      { id: 5, occurred_at: '2026-09-28T10:04:00Z', actor: 'alice', username: 'bob', action: 'promoted', detail: '' },
      { id: 4, occurred_at: '2026-09-28T10:03:00Z', actor: 'dave', username: 'dave', action: 'promoted', detail: 'claimed with no administrator on the machine' },
      { id: 3, occurred_at: '2026-09-28T10:02:00Z', actor: 'alice', username: 'bob', action: 'created', detail: 'standard' },
      { id: 1, occurred_at: '2026-09-28T10:00:00Z', actor: 'alice', username: 'alice', action: 'created', detail: 'administrator' },
    ]);
    const utils = render(AdminPanel);
    const history = await utils.findByRole('region', { name: 'Account history' });
    await waitFor(() => expect(within(history).getAllByRole('listitem')).toHaveLength(6));
    const items = within(history).getAllByRole('listitem').map((li) => li.textContent?.replace(/\s+/g, ' ').trim());
    expect(items[0]).toContain('alice renamed bob');
    expect(items[1]).toContain("alice removed bob's administrator role");
    expect(items[2]).toContain('alice made bob an administrator');
    expect(items[3]).toContain('dave claimed the administrator role');
    expect(items[3]).not.toContain('claimed with no administrator on the machine');
    expect(items[4]).toContain('alice created bob (standard)');
    expect(items[5]).toContain('alice created the first account (administrator)');
  });

  it('lists disable, enable, delete, and incomplete-deletion events', async () => {
    app.AdminListAccountEvents.mockResolvedValue([
      { id: 4, occurred_at: '2026-09-24T10:03:00Z', actor: 'alice', username: 'carol', action: 'folder_not_removed', detail: '/tmp/gopmgr/carol: permission denied' },
      { id: 3, occurred_at: '2026-09-24T10:02:00Z', actor: 'alice', username: 'carol', action: 'purged', detail: '' },
      { id: 2, occurred_at: '2026-09-24T10:01:00Z', actor: 'alice', username: 'bob', action: 'enabled', detail: '' },
      { id: 1, occurred_at: '2026-09-24T10:00:00Z', actor: 'alice', username: 'bob', action: 'disabled', detail: '' },
    ]);
    const utils = render(AdminPanel);
    const history = await utils.findByRole('region', { name: 'Account history' });

    await waitFor(() => expect(within(history).getAllByRole('listitem')).toHaveLength(4));
    const items = within(history).getAllByRole('listitem').map((li) => li.textContent?.replace(/\s+/g, ' '));
    expect(items[0]).toContain('alice could not fully remove the folder of carol');
    expect(items[0]).toContain('permission denied');
    expect(items[1]).toContain('alice permanently deleted carol');
    expect(items[2]).toContain('alice enabled bob');
    expect(items[3]).toContain('alice disabled bob');
  });

  it('lists administrator key events in plain words', async () => {
    app.AdminListAccountEvents.mockResolvedValue([
      { id: 6, occurred_at: '2026-10-02T10:05:00Z', actor: 'alice', username: 'bob', action: 'escrow_rotated', detail: '' },
      { id: 5, occurred_at: '2026-10-02T10:04:00Z', actor: 'alice', username: 'bob', action: 'admin_access', detail: '' },
      { id: 4, occurred_at: '2026-10-02T10:03:00Z', actor: 'alice', username: 'dave', action: 'personal_key_trusted', detail: '' },
      { id: 3, occurred_at: '2026-10-02T10:02:00Z', actor: 'carol', username: 'carol', action: 'personal_key_repaired', detail: 'the stored key could not be opened, so a new one was made' },
      { id: 2, occurred_at: '2026-10-02T10:01:00Z', actor: 'bob', username: 'bob', action: 'escrow_reenrolled', detail: '' },
      { id: 1, occurred_at: '2026-10-02T10:00:00Z', actor: 'bob', username: 'bob', action: 'escrow_key_mismatch', detail: 'the administrator key in system.db is not the one this account trusts, so nothing was sealed' },
    ]);
    const utils = render(AdminPanel);
    const history = await utils.findByRole('region', { name: 'Account history' });

    await waitFor(() => expect(within(history).getAllByRole('listitem')).toHaveLength(6));
    const items = within(history).getAllByRole('listitem').map((li) => li.textContent?.replace(/\s+/g, ' '));
    expect(items[0]).toContain('alice replaced the administrator key');
    expect(items[1]).toContain("alice opened bob's data as an administrator");
    expect(items[2]).toContain("alice accepted dave's account key without an earlier check");
    expect(items[3]).toContain("carol's account key was changed outside GoPMgr and was repaired at sign-in");
    expect(items[3]).toContain('a new one was made');
    expect(items[4]).toContain("bob's key records were made again at sign-in, trusting the current administrator key");
    expect(items[5]).toContain('A key check failed for bob');
    expect(items[5]).toContain('nothing was sealed');
    for (const item of items) expect(item).not.toMatch(/escrow|_/);
  });

  it('says when a user read their sign-in notice, and what it held', async () => {
    app.AdminListAccountEvents.mockResolvedValue([
      { id: 2, occurred_at: '2026-10-09T10:00:00Z', actor: 'bob', username: 'bob', action: 'access_notice_read', detail: '1 new administrator key' },
      { id: 1, occurred_at: '2026-10-02T10:00:00Z', actor: 'bob', username: 'bob', action: 'access_notice_read', detail: '2 accesses' },
    ]);
    const utils = render(AdminPanel);
    const history = await utils.findByRole('region', { name: 'Account history' });
    await waitFor(() => expect(within(history).getAllByRole('listitem')).toHaveLength(2));
    const items = within(history).getAllByRole('listitem').map((li) => li.textContent);
    expect(items[0]).toContain('bob read their sign-in notice (1 new administrator key)');
    expect(items[1]).toContain('bob read their sign-in notice (2 accesses)');
  });

  it('says when there is no history, and reports a failed load', async () => {
    const utils = render(AdminPanel);
    expect(await utils.findByText('No account changes yet.')).toBeInTheDocument();
    cleanup();

    app.AdminListAccountEvents.mockRejectedValue(new Error('system database unavailable'));
    const failed = render(AdminPanel);
    expect(await failed.findByText(/Could not load account history/)).toBeInTheDocument();
  });
});

// The user of an account an administrator creates chooses their own
// password and makes their own recovery codes at their first sign-in, so
// the administrator is never shown codes for it.
describe('AdminPanel new accounts', () => {
  beforeEach(() => {
    app.CreateAccount = vi.fn(async () => account('carol'));
  });

  it('makes no recovery codes and says the user chooses their own password', async () => {
    const toasts = await import('../../toast.svelte');
    const toastSpy = vi.spyOn(toasts, 'showToast');
    const utils = render(AdminPanel);
    await fireEvent.click(await utils.findByRole('button', { name: 'Create user' }));
    expectExactText(utils.getByPlaceholderText('username'));
    await fireEvent.input(utils.getByPlaceholderText('username'), { target: { value: 'carol' } });
    await fireEvent.input(utils.getByLabelText(/Initial password/), { target: { value: 'correct horse battery' } });
    expect(utils.getByText(/replaces it with their own at their first sign-in/)).toBeInTheDocument();
    await fireEvent.submit(utils.container.querySelector('form')!);

    await waitFor(() => expect(toastSpy).toHaveBeenCalled());
    expect(app.CreateAccount).toHaveBeenCalledWith('carol', 'carol', 'correct horse battery', false);
    // The mock has no code-issuing method, so a call to one would fail
    // and be reported as an error.
    expect(toastSpy.mock.calls).toEqual([
      ['Account "carol" created. carol chooses their own password when they first sign in.', 'success'],
    ]);
    expect(utils.queryByText(/Recovery codes for/)).not.toBeInTheDocument();
  });
});

// ADR-005: one super administrator; other administrators are subordinates
// who manage standard accounts only.
describe('AdminPanel super administrator', () => {
  const superNote = "You're the super administrator, so no one can change your account. To step down, make another administrator who has signed in the super administrator.";

  it('marks the super administrator and tells them how to step down', async () => {
    app.AdminListUsers.mockResolvedValue([account('alice', { is_admin: true }), account('bob', { is_admin: true })]);
    const utils = render(AdminPanel);
    await utils.findByRole('button', { name: 'Make bob super administrator' });
    const own = utils.getByText('(you)').closest('tr') as HTMLElement;
    expect(within(own).getByText('Super administrator')).toBeInTheDocument();
    expect(within(own).getByText(superNote)).toBeInTheDocument();
    expect(within(bobRow(utils)).getByText('Admin')).toBeInTheDocument();
    expect(within(bobRow(utils)).queryByText(superNote)).not.toBeInTheDocument();
  });

  it('lets a subordinate manage standard accounts only', async () => {
    session.user = account('bob', { is_admin: true });
    app.AdminListUsers.mockResolvedValue([
      account('alice', { is_admin: true }),
      account('bob', { is_admin: true }),
      account('carol'),
    ]);
    const utils = render(AdminPanel);
    await utils.findByRole('button', { name: 'Disable account carol' });
    expect(utils.getByText(/Only the super administrator, alice, changes administrators and can open users' data\./)).toBeInTheDocument();
    // alice's row: nothing to do; carol's row: standard-account actions only.
    expect(utils.queryByRole('button', { name: 'Disable account alice' })).not.toBeInTheDocument();
    expect(utils.getByText('Only the super administrator can change administrators.')).toBeInTheDocument();
    expect(utils.getByRole('button', { name: 'Delete account carol permanently' })).toBeInTheDocument();
    for (const name of [/Grant admin/, /Remove admin/, /^Open .*'s data$/, /super administrator$/]) {
      expect(utils.queryByRole('button', { name })).not.toBeInTheDocument();
    }
    expect((utils.getByText('(you)').closest('tr') as HTMLElement).textContent).toContain('Only the super administrator can change your account.');
    await fireEvent.click(utils.getByRole('button', { name: 'Create user' }));
    expect(utils.queryByLabelText('Administrator account')).not.toBeInTheDocument();
  });

  it('hands the role over only after confirmation, then reloads', async () => {
    app.AdminListUsers.mockResolvedValue([account('alice', { is_admin: true }), account('bob', { is_admin: true })]);
    app.AdminHandOverSuper = vi.fn(async () => ({ key_passed: true }));
    const utils = render(AdminPanel);
    await fireEvent.click(await utils.findByRole('button', { name: 'Make bob super administrator' }));
    expect(app.AdminHandOverSuper).not.toHaveBeenCalled();
    expect(within(bobRow(utils)).getByText(/You'll become a subordinate administrator/)).toBeInTheDocument();
    app.AdminRoles.mockResolvedValue({ super: 'bob' });
    await fireEvent.click(within(bobRow(utils)).getByRole('button', { name: 'Confirm' }));
    expect(app.AdminHandOverSuper).toHaveBeenCalledWith('bob');
    await waitFor(() => expect(within(bobRow(utils)).getByText('Super administrator')).toBeInTheDocument());
  });

  it('says that the roles could not be read, and reads them again on request', async () => {
    app.AdminRoles.mockRejectedValueOnce(new Error('system database unavailable'));
    const utils = render(AdminPanel);
    expect(await utils.findByRole('alert')).toHaveTextContent('system database unavailable');

    await fireEvent.click(utils.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(utils.queryByRole('alert')).not.toBeInTheDocument());
    expect(utils.getByText('Super administrator')).toBeInTheDocument();
  });

  it('offers the hand-over only for enabled administrators', async () => {
    app.AdminListUsers.mockResolvedValue([
      account('alice', { is_admin: true }),
      account('bob', { is_admin: true, disabled: true }),
      account('carol'),
    ]);
    const utils = render(AdminPanel);
    await utils.findByRole('button', { name: 'Enable account bob' });
    expect(utils.queryByRole('button', { name: /super administrator$/ })).not.toBeInTheDocument();
  });

  it('describes role assignments and hand-overs in the history', async () => {
    app.AdminListAccountEvents.mockResolvedValue([
      { id: 2, occurred_at: '2026-10-05T10:01:00Z', actor: 'alice', username: 'bob', action: 'super_admin_handed_over', detail: 'administrator key passed' },
      { id: 1, occurred_at: '2026-10-05T10:00:00Z', actor: 'alice', username: 'alice', action: 'super_admin_assigned', detail: 'the earliest administrator' },
    ]);
    const utils = render(AdminPanel);
    const history = await utils.findByRole('region', { name: 'Account history' });
    await waitFor(() => expect(within(history).getAllByRole('listitem')).toHaveLength(2));
    const items = within(history).getAllByRole('listitem').map((li) => li.textContent?.replace(/\s+/g, ' '));
    expect(items[0]).toContain('alice handed the super administrator role to bob');
    expect(items[1]).toContain('alice became the super administrator (the earliest administrator)');
  });
});

describe('AdminPanel recorded access to user data', () => {
  beforeEach(() => {
    app.AdminOpenUserData = vi.fn(async () => undefined);
    app.AdminListUserProjects = vi.fn(async () => []);
    app.AdminStopUserData = vi.fn(async () => undefined);
  });

  it('opens another account only with a reason, then shows the read-only viewer', async () => {
    const utils = render(AdminPanel);
    await fireEvent.click(await utils.findByRole('button', { name: "Open bob's data" }));
    expect(utils.queryByRole('button', { name: "Open alice's data" })).not.toBeInTheDocument();

    const form = utils.getByRole('group', { name: "Open bob's data" });
    const open = within(form).getByRole('button', { name: 'Open data' });
    expect(open).toBeDisabled();
    await fireEvent.input(within(form).getByLabelText('Reason (required)'), { target: { value: '   ' } });
    expect(open).toBeDisabled();
    expect(within(form).getByText(/recorded in the account history with your reason/)).toBeInTheDocument();

    await fireEvent.input(within(form).getByLabelText('Reason (required)'), { target: { value: 'Support ticket 42' } });
    await fireEvent.click(open);
    expect(app.AdminOpenUserData).toHaveBeenCalledWith('bob', 'Support ticket 42');
    expect(await utils.findByRole('region', { name: "Viewing bob's data" })).toBeInTheDocument();
    // One account at a time: no other account can be opened while viewing.
    expect(utils.queryByRole('button', { name: /^Open .*'s data$/ })).not.toBeInTheDocument();

    await fireEvent.click(utils.getByRole('button', { name: 'Stop viewing' }));
    expect(app.AdminStopUserData).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(utils.queryByRole('region', { name: "Viewing bob's data" })).not.toBeInTheDocument());
  });

  it("refuses in the handler too, if the disabled button is forced", async () => {
    const utils = render(AdminPanel);
    await fireEvent.click(await utils.findByRole('button', { name: "Open bob's data" }));
    const form = utils.getByRole('group', { name: "Open bob's data" });
    await fireEvent.input(within(form).getByLabelText('Reason (required)'), { target: { value: '  ' } });
    const open = within(form).getByRole('button', { name: 'Open data' });
    open.removeAttribute('disabled');
    await fireEvent.click(open);
    expect(app.AdminOpenUserData).not.toHaveBeenCalled();
  });

  it('shows no viewer when opening is refused', async () => {
    app.AdminOpenUserData = vi.fn(async () => {
      throw new Error("bob hasn't signed in since the current administrator key was made, so their data can't be opened yet");
    });
    const utils = render(AdminPanel);
    await fireEvent.click(await utils.findByRole('button', { name: "Open bob's data" }));
    const form = utils.getByRole('group', { name: "Open bob's data" });
    await fireEvent.input(within(form).getByLabelText('Reason (required)'), { target: { value: 'Checking' } });
    await fireEvent.click(within(form).getByRole('button', { name: 'Open data' }));
    await waitFor(() => expect(app.AdminOpenUserData).toHaveBeenCalled());
    expect(utils.queryByRole('region', { name: "Viewing bob's data" })).not.toBeInTheDocument();
  });

  it('stops an access that opens after the panel was left', async () => {
    let opened!: () => void;
    app.AdminOpenUserData = vi.fn(() => new Promise<void>((resolve) => { opened = resolve; }));
    const utils = render(AdminPanel);
    await fireEvent.click(await utils.findByRole('button', { name: "Open bob's data" }));
    const form = utils.getByRole('group', { name: "Open bob's data" });
    await fireEvent.input(within(form).getByLabelText('Reason (required)'), { target: { value: 'Support' } });
    await fireEvent.click(within(form).getByRole('button', { name: 'Open data' }));
    utils.unmount();
    expect(app.AdminStopUserData).not.toHaveBeenCalled(); // nothing is open yet
    opened();
    await waitFor(() => expect(app.AdminStopUserData).toHaveBeenCalledOnce());
  });

  it('shows the reason for each recorded access in the account history', async () => {
    app.AdminListAccountEvents.mockResolvedValue([
      { id: 1, occurred_at: '2026-10-02T10:00:00Z', actor: 'alice', username: 'bob', action: 'admin_access', detail: 'Support ticket 42' },
    ]);
    const utils = render(AdminPanel);
    const history = await utils.findByRole('region', { name: 'Account history' });
    await waitFor(() => expect(within(history).getAllByRole('listitem')).toHaveLength(1));
    const item = within(history).getAllByRole('listitem')[0].textContent?.replace(/\s+/g, ' ');
    expect(item).toContain("alice opened bob's data as an administrator");
    expect(item).toContain('Reason: Support ticket 42');
  });

});

describe('AdminPanel succession', () => {
  function roles(extra: Record<string, unknown> = {}) {
    return {
      super: 'alice',
      standby: '',
      standby_holds_key: false,
      takeover_days: 30,
      super_inactive_days: 0,
      standby_inactive_days: 0,
      can_take_over: false,
      takeover_reasons: [
        { code: 'vacation', label: 'Vacation', days: 30 },
        { code: 'medical_leave', label: 'Medical or convalescence leave', days: 90 },
        { code: 'other', label: 'Other', days: 30 },
      ],
      protections: [],
      ...extra,
    };
  }

  // Template text wraps across lines; compare it as rendered.
  const text = (el: HTMLElement) => el.textContent?.replace(/\s+/g, ' ') ?? '';

  beforeEach(() => {
    app.AdminListUsers.mockResolvedValue([
      account('alice', { is_admin: true }),
      account('bob', { is_admin: true }),
      account('carol'),
      account('dave', { is_admin: true, disabled: true }),
    ]);
    app.AdminSetStandby = vi.fn(async () => ({ key_passed: true }));
    app.AdminTakeOverSuper = vi.fn(async () => ({ key_held: true }));
  });

  it('lets the super administrator name an enabled administrator as standby', async () => {
    app.AdminRoles.mockResolvedValue(roles());
    const utils = render(AdminPanel);
    const section = await utils.findByRole('region', { name: 'Succession' });
    expect(text(section)).toContain("any administrator can become the super administrator, but they won't hold the administrator key");

    const picker = within(section).getByLabelText('Standby successor') as HTMLSelectElement;
    expect([...picker.options].map((o) => o.value)).toEqual(['', 'bob']);
    const days = within(section).getByLabelText('Days without signing in') as HTMLInputElement;
    expect([days.min, days.max, days.value]).toEqual(['7', '365', '30']);

    await fireEvent.change(picker, { target: { value: 'bob' } });
    await fireEvent.input(days, { target: { value: '45' } });
    app.AdminRoles.mockResolvedValue(roles({ standby: 'bob', standby_holds_key: true, takeover_days: 45 }));
    await fireEvent.click(within(section).getByRole('button', { name: 'Save' }));
    expect(app.AdminSetStandby).toHaveBeenCalledWith('bob', 45);
    await waitFor(() => expect(within(bobRow(utils)).getByText('Standby')).toBeInTheDocument());
    const after = utils.getByRole('region', { name: 'Succession' });
    expect(text(after)).toContain("If you don't sign in for 45 days, bob, your standby successor, can become the super administrator.");
  });

  it.each([['', 'bob'], ['bob', '']])('keeps an unsaved change of the standby from "%s" to "%s", and of the period, when another change reloads the page', async (stored, chosen) => {
    app.AdminRoles.mockResolvedValue(roles({ standby: stored, standby_holds_key: true, takeover_days: 45 }));
    const utils = render(AdminPanel);
    await waitFor(() => expect(utils.getByLabelText('Days without signing in')).toHaveValue(45));
    expect(utils.getByLabelText('Standby successor')).toHaveValue(stored);
    await fireEvent.change(utils.getByLabelText('Standby successor'), { target: { value: chosen } });
    await fireEvent.input(utils.getByLabelText('Days without signing in'), { target: { value: '60' } });
    await fireEvent.click(utils.getByRole('button', { name: 'Disable account carol' }));
    await fireEvent.click(utils.getByRole('button', { name: 'Confirm' }));
    await waitFor(() => expect(app.AdminListAccountEvents).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(utils.getByLabelText('Standby successor')).toHaveValue(chosen));
    expect(utils.getByLabelText('Days without signing in')).toHaveValue(60);
  });

  it('refuses a period outside 7 to 365 days without calling the backend', async () => {
    app.AdminRoles.mockResolvedValue(roles());
    const utils = render(AdminPanel);
    const section = await utils.findByRole('region', { name: 'Succession' });
    for (const value of ['6', '366', '']) {
      await fireEvent.input(within(section).getByLabelText('Days without signing in'), { target: { value } });
      await fireEvent.click(within(section).getByRole('button', { name: 'Save' }));
    }
    expect(app.AdminSetStandby).not.toHaveBeenCalled();
  });

  it('alerts the super administrator when the standby lacks the key, and passes it on request', async () => {
    app.AdminRoles.mockResolvedValue(roles({ standby: 'bob', standby_holds_key: false, takeover_days: 45 }));
    const utils = render(AdminPanel);
    const alert = await utils.findByRole('alert');
    expect(text(alert)).toContain("bob, your standby successor, doesn't hold the administrator key");
    app.AdminRoles.mockResolvedValue(roles({ standby: 'bob', standby_holds_key: true, takeover_days: 45 }));
    await fireEvent.click(within(alert).getByRole('button', { name: 'Pass the key to bob' }));
    expect(app.AdminSetStandby).toHaveBeenCalledWith('bob', 45);
    await waitFor(() => expect(utils.queryByRole('alert')).not.toBeInTheDocument());
  });

  it('does not show the standby key alert to a subordinate', async () => {
    session.user = account('bob', { is_admin: true });
    app.AdminRoles.mockResolvedValue(roles({ standby: 'bob', standby_holds_key: false }));
    const utils = render(AdminPanel);
    await utils.findByRole('region', { name: 'Succession' });
    expect(utils.queryByRole('button', { name: /^Pass the key/ })).not.toBeInTheDocument();
  });

  it('replaces the administrator key after confirmation, keeping the standby unless unchecked', async () => {
    app.AdminReplaceEscrowKey = vi.fn(async () => ({ resealed: 4, reenroll: 0 }));
    app.AdminRoles.mockResolvedValue(roles({ standby: 'bob', standby_holds_key: true, super_holds_key: true }));
    const utils = render(AdminPanel);
    const group = await utils.findByRole('group', { name: 'Administrator key' });
    await fireEvent.click(within(group).getByRole('button', { name: 'Replace administrator key' }));
    expect(app.AdminReplaceEscrowKey).not.toHaveBeenCalled();
    expect(text(group)).toContain('Every account is moved to a new key and nobody has to do anything.');
    const keep = within(group).getByLabelText('bob, your standby successor, keeps the new key') as HTMLInputElement;
    expect(keep.checked).toBe(true);
    await fireEvent.click(within(group).getByRole('button', { name: 'Replace key' }));
    expect(app.AdminReplaceEscrowKey).toHaveBeenCalledWith('bob');

    await waitFor(() =>
      expect(within(utils.getByRole('group', { name: 'Administrator key' })).getByRole('button', { name: 'Replace administrator key' })).toBeInTheDocument()
    );
    const again = utils.getByRole('group', { name: 'Administrator key' });
    await fireEvent.click(within(again).getByRole('button', { name: 'Replace administrator key' }));
    await fireEvent.click(within(again).getByLabelText('bob, your standby successor, keeps the new key'));
    await fireEvent.click(within(again).getByRole('button', { name: 'Replace key' }));
    expect(app.AdminReplaceEscrowKey).toHaveBeenLastCalledWith('');
  });

  it('says who replaces a pending key, and offers no replacement without a key', async () => {
    app.AdminRoles.mockResolvedValue(
      roles({ standby: 'bob', standby_holds_key: true, super_holds_key: false, rotation_pending: true })
    );
    const utils = render(AdminPanel);
    const group = await utils.findByRole('group', { name: 'Administrator key' });
    await waitFor(() => expect(text(group)).toContain("You don't hold it, so bob replaces it at their next sign-in."));
    expect(within(group).queryByRole('button', { name: 'Replace administrator key' })).not.toBeInTheDocument();
    cleanup();

    app.AdminRoles.mockResolvedValue(roles({ super_holds_key: false, rotation_pending: true }));
    const nobody = render(AdminPanel);
    await waitFor(() =>
      expect(text(nobody.getByRole('group', { name: 'Administrator key' }))).toContain('nobody holds it. Make a new key below.')
    );
    cleanup();

    app.AdminRoles.mockResolvedValue(roles({ super_holds_key: true, rotation_pending: true }));
    const mine = render(AdminPanel);
    await waitFor(() =>
      expect(text(mine.getByRole('group', { name: 'Administrator key' }))).toContain("It's replaced the next time you sign in, or now.")
    );
  });

  it('tells a subordinate who can take over, and offers nothing before the period', async () => {
    session.user = account('bob', { is_admin: true });
    app.AdminRoles.mockResolvedValue(roles({ standby: 'bob', standby_holds_key: true }));
    const utils = render(AdminPanel);
    const section = await utils.findByRole('region', { name: 'Succession' });
    await waitFor(() => expect(text(section)).toContain("You're the standby successor. If alice doesn't sign in for 30 days"));
    expect(text(section)).not.toContain('either');
    expect(within(section).queryByRole('button', { name: 'Save' })).not.toBeInTheDocument();
    expect(utils.queryByRole('button', { name: 'Become super administrator' })).not.toBeInTheDocument();
  });

  it('lets the standby take over only after choosing a reason', async () => {
    session.user = account('bob', { is_admin: true });
    app.AdminRoles.mockResolvedValue(roles({ standby: 'bob', standby_holds_key: true, super_inactive_days: 31, can_take_over: true }));
    const utils = render(AdminPanel);
    const banner = await utils.findByRole('region', { name: "The super administrator hasn't signed in" });
    expect(text(banner)).toContain("alice hasn't signed in for at least 31 days; the takeover period is 30 days.");
    expect(text(banner)).not.toContain("You won't hold the administrator key");
    expect(text(banner)).not.toContain("hasn't signed in for at least 0 days either");

    await fireEvent.click(within(banner).getByRole('button', { name: 'Become super administrator' }));
    expect(app.AdminTakeOverSuper).not.toHaveBeenCalled();
    const form = within(banner).getByRole('group', { name: 'Take over the super administrator role' });
    const confirm = within(form).getByRole('button', { name: 'Become super administrator' });
    expect(confirm).toBeDisabled();
    expect(text(form)).toContain("Every administrator can see the reason and note in the account history. Don't include medical or personal details.");

    await fireEvent.change(within(form).getByLabelText('Reason (required)'), { target: { value: 'vacation' } });
    expect(text(form)).toContain("For 30 days, alice can't be disabled, deleted, or removed as an administrator.");
    app.AdminRoles.mockResolvedValue(roles({ super: 'bob' }));
    await fireEvent.click(confirm);
    expect(app.AdminTakeOverSuper).toHaveBeenCalledWith('vacation', '');
    await waitFor(() =>
      expect(utils.queryByRole('region', { name: "The super administrator hasn't signed in" })).not.toBeInTheDocument()
    );
  });

  it('needs a note for Other, within 500 characters, and refuses in the handler too', async () => {
    session.user = account('dave', { is_admin: true });
    app.AdminRoles.mockResolvedValue(roles({ super_inactive_days: 40, can_take_over: true }));
    const utils = render(AdminPanel);
    const banner = await utils.findByRole('region', { name: "The super administrator hasn't signed in" });
    await fireEvent.click(within(banner).getByRole('button', { name: 'Become super administrator' }));
    const form = within(banner).getByRole('group', { name: 'Take over the super administrator role' });
    const confirm = within(form).getByRole('button', { name: 'Become super administrator' });

    await fireEvent.change(within(form).getByLabelText('Reason (required)'), { target: { value: 'other' } });
    const note = within(form).getByLabelText('Note (required)');
    await fireEvent.input(note, { target: { value: '   ' } });
    expect(confirm).toBeDisabled();
    confirm.removeAttribute('disabled');
    await fireEvent.click(confirm);
    expect(app.AdminTakeOverSuper).not.toHaveBeenCalled();

    await fireEvent.input(note, { target: { value: 'é'.repeat(501) } });
    expect(confirm).toBeDisabled();
    expect(text(form)).toContain('501/500');

    await fireEvent.input(note, { target: { value: '  covering the audit  ' } });
    expect(confirm).toBeEnabled();
    await fireEvent.click(confirm);
    expect(app.AdminTakeOverSuper).toHaveBeenCalledWith('other', 'covering the audit');
  });

  it('explains a takeover offered because the standby is also away', async () => {
    session.user = account('dave', { is_admin: true });
    app.AdminRoles.mockResolvedValue(
      roles({ standby: 'bob', standby_holds_key: true, super_inactive_days: 40, standby_inactive_days: 35, can_take_over: true })
    );
    const utils = render(AdminPanel);
    const banner = await utils.findByRole('region', { name: "The super administrator hasn't signed in" });
    expect(text(banner)).toContain("bob, the standby successor, hasn't signed in for at least 35 days either.");
    expect(text(banner)).toContain("You won't hold the administrator key");
  });

  it('shows a protected former super administrator and offers nothing that would remove them', async () => {
    app.AdminRoles.mockResolvedValue(
      roles({ protections: [{ username: 'bob', reason: 'Vacation', until: '2026-11-06T12:00:00Z' }] })
    );
    const utils = render(AdminPanel);
    await utils.findByRole('button', { name: 'Make bob super administrator' });
    const row = bobRow(utils);
    expect(within(row).getByText('Protected')).toBeInTheDocument();
    expect(text(row)).toContain(
      `Protected until ${new Date('2026-11-06T12:00:00Z').toLocaleDateString()} after the takeover (Vacation)`
    );
    for (const name of ['Disable account bob', 'Delete account bob permanently', 'Remove administrator']) {
      expect(within(row).queryByRole('button', { name })).not.toBeInTheDocument();
    }
    expect(within(row).getByRole('button', { name: "Open bob's data" })).toBeInTheDocument();
  });

  it('warns an administrator taking over with no standby that they get no key', async () => {
    session.user = account('bob', { is_admin: true });
    app.AdminRoles.mockResolvedValue(roles({ super_inactive_days: 40, can_take_over: true }));
    const utils = render(AdminPanel);
    const banner = await utils.findByRole('region', { name: "The super administrator hasn't signed in" });
    expect(text(banner)).toContain("You won't hold the administrator key");
  });

  it('describes standby and takeover changes in the history', async () => {
    app.AdminListAccountEvents.mockResolvedValue([
      { id: 4, occurred_at: '2026-10-05T10:03:00Z', actor: 'bob', username: 'alice', action: 'super_admin_taken_over', detail: 'no sign-in for at least 31 days; administrator key held' },
      { id: 3, occurred_at: '2026-10-05T10:02:00Z', actor: 'bob', username: 'bob', action: 'super_standby_removed', detail: 'became the super administrator' },
      { id: 2, occurred_at: '2026-10-05T10:01:00Z', actor: 'alice', username: 'alice', action: 'super_takeover_period_changed', detail: '45 days' },
      { id: 1, occurred_at: '2026-10-05T10:00:00Z', actor: 'alice', username: 'bob', action: 'super_standby_named', detail: 'administrator key passed' },
      { id: 0, occurred_at: '2026-10-05T09:00:00Z', actor: 'alice', username: 'alice', action: 'escrow_rotated', detail: 'replaced by the super administrator; 4 accounts sealed to the new key' },
    ]);
    const utils = render(AdminPanel);
    const history = await utils.findByRole('region', { name: 'Account history' });
    await waitFor(() => expect(within(history).getAllByRole('listitem')).toHaveLength(5));
    const items = within(history).getAllByRole('listitem').map((li) => li.textContent?.replace(/\s+/g, ' '));
    expect(items[0]).toContain('bob became the super administrator in place of alice (no sign-in for at least 31 days; administrator key held)');
    expect(items[1]).toContain('bob is no longer the standby successor (became the super administrator)');
    expect(items[2]).toContain('alice set the takeover period to 45 days');
    expect(items[3]).toContain('alice named bob standby successor (administrator key passed)');
    expect(items[4]).toContain('alice replaced the administrator key (replaced by the super administrator; 4 accounts sealed to the new key)');
  });
});

describe('AdminPanel recovery code', () => {
  const code = 'ABCDEFGH-IJKLMNOP-QRSTUVWX-YZ234567';
  const text = (el: HTMLElement) => el.textContent?.replace(/\s+/g, ' ') ?? '';
  function roles(extra: Record<string, unknown> = {}) {
    return {
      super: 'alice', standby: '', standby_holds_key: false, takeover_days: 30, super_inactive_days: 0,
      standby_inactive_days: 0, can_take_over: false, super_holds_key: true, rotation_pending: false,
      recovery_code_exists: false, recovery_code_confirmed: false, takeover_reasons: [], protections: [],
      ...extra,
    };
  }

  beforeEach(() => {
    app.AdminCreateEscrowRecoveryCode = vi.fn(async () => code);
    app.AdminConfirmEscrowRecoveryCode = vi.fn(async () => undefined);
    app.AdminRecoverEscrowKey = vi.fn(async () => undefined);
    app.AdminPrintEscrowRecoveryCode = vi.fn(async () => undefined);
    app.AdminPrinters = vi.fn(async () => [
      { name: 'Desk', connection: 'local', default: true },
      { name: 'Office', connection: 'network', default: false },
    ]);
  });

  it('reminds the super administrator, shows the code once, prints it, and confirms it when typed back', async () => {
    app.AdminRoles.mockResolvedValue(roles());
    const utils = render(AdminPanel);
    const reminder = await utils.findByRole('alert');
    expect(text(reminder)).toContain("There's no recovery code for the administrator key.");
    await fireEvent.click(within(reminder).getByRole('button', { name: 'Make a recovery code' }));
    expect(app.AdminCreateEscrowRecoveryCode).toHaveBeenCalledTimes(1);

    const card = await utils.findByRole('region', { name: 'Administrator key recovery code' });
    expect(text(card)).toContain(code);
    expect(text(card)).toContain("It's shown only now.");
    const printer = within(card).getByLabelText('Printer') as HTMLSelectElement;
    expect([...printer.options].map((o) => o.textContent?.trim())).toEqual([
      'Desk (connected to this computer)',
      'Office (on the network)',
    ]);
    await fireEvent.click(within(card).getByRole('button', { name: 'Print' }));
    expect(app.AdminPrintEscrowRecoveryCode).toHaveBeenCalledWith(code, 'Desk');
    expect(app.AdminConfirmEscrowRecoveryCode).not.toHaveBeenCalled();

    const confirm = within(card).getByRole('button', { name: 'Confirm' });
    expect(confirm).toBeDisabled();
    confirm.removeAttribute('disabled');
    await fireEvent.click(confirm);
    expect(app.AdminConfirmEscrowRecoveryCode).not.toHaveBeenCalled();
    expectExactText(within(card).getByLabelText('Type the code to confirm you kept it'));
    await fireEvent.input(within(card).getByLabelText('Type the code to confirm you kept it'), { target: { value: code.toLowerCase() } });
    app.AdminRoles.mockResolvedValue(roles({ recovery_code_exists: true, recovery_code_confirmed: true }));
    await fireEvent.click(within(card).getByRole('button', { name: 'Confirm' }));
    expect(app.AdminConfirmEscrowRecoveryCode).toHaveBeenCalledWith(code.toLowerCase());
    await waitFor(() => expect(utils.queryByRole('region', { name: 'Administrator key recovery code' })).not.toBeInTheDocument());
    expect(utils.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('says to write the code down when no printer prints on paper', async () => {
    app.AdminPrinters = vi.fn(async () => []);
    app.AdminRoles.mockResolvedValue(roles());
    const utils = render(AdminPanel);
    await fireEvent.click(within(await utils.findByRole('alert')).getByRole('button', { name: 'Make a recovery code' }));
    const card = await utils.findByRole('region', { name: 'Administrator key recovery code' });
    expect(text(card)).toContain('No printer that prints on paper was found, so write the code down.');
    expect(within(card).queryByRole('button', { name: 'Print' })).not.toBeInTheDocument();
  });

  it('keeps reminding while the code is not confirmed', async () => {
    app.AdminRoles.mockResolvedValue(roles({ recovery_code_exists: true }));
    const utils = render(AdminPanel);
    const reminder = await utils.findByRole('alert');
    expect(text(reminder)).toContain("The administrator key's recovery code wasn't confirmed");
    expect(within(reminder).getByRole('button', { name: 'Make a new recovery code' })).toBeInTheDocument();
  });

  it('replaces a confirmed code only after confirmation', async () => {
    app.AdminRoles.mockResolvedValue(roles({ recovery_code_exists: true, recovery_code_confirmed: true }));
    const utils = render(AdminPanel);
    const group = await utils.findByRole('group', { name: 'Administrator key' });
    await fireEvent.click(within(group).getByRole('button', { name: 'Replace recovery code' }));
    expect(app.AdminCreateEscrowRecoveryCode).not.toHaveBeenCalled();
    expect(text(group)).toContain('The old one stops working, so destroy the old paper.');
    await fireEvent.click(within(group).getByRole('button', { name: 'Make new code' }));
    expect(app.AdminCreateEscrowRecoveryCode).toHaveBeenCalledTimes(1);
  });

  it('lets a super administrator without the key restore it with the code', async () => {
    app.AdminRoles.mockResolvedValue(roles({ super_holds_key: false, recovery_code_exists: true, recovery_code_confirmed: true }));
    const utils = render(AdminPanel);
    const form = await utils.findByRole('group', { name: 'Restore the administrator key' });
    const restore = within(form).getByRole('button', { name: 'Restore key' });
    expect(restore).toBeDisabled();
    expectExactText(within(form).getByLabelText(/Enter its recovery code to restore it/));
    await fireEvent.input(within(form).getByLabelText(/Enter its recovery code to restore it/), { target: { value: code } });
    await fireEvent.click(restore);
    expect(app.AdminRecoverEscrowKey).toHaveBeenCalledWith(code);
    expect(utils.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('describes recovery codes in the history', async () => {
    app.AdminRoles.mockResolvedValue(roles({ recovery_code_exists: true, recovery_code_confirmed: true }));
    app.AdminListAccountEvents.mockResolvedValue([
      { id: 3, occurred_at: '2026-10-07T10:02:00Z', actor: 'alice', username: 'alice', action: 'escrow_key_recovered', detail: '' },
      { id: 2, occurred_at: '2026-10-07T10:01:00Z', actor: 'alice', username: 'alice', action: 'escrow_recovery_code_created', detail: 'replaces the earlier one' },
      { id: 1, occurred_at: '2026-10-07T10:00:00Z', actor: 'alice', username: 'alice', action: 'escrow_recovery_code_created', detail: '' },
    ]);
    const utils = render(AdminPanel);
    const history = await utils.findByRole('region', { name: 'Account history' });
    await waitFor(() => expect(within(history).getAllByRole('listitem')).toHaveLength(3));
    const items = within(history).getAllByRole('listitem').map((li) => text(li));
    expect(items[0]).toContain('alice restored the administrator key with its recovery code');
    expect(items[1]).toContain('alice made a new recovery code for the administrator key (replaces the earlier one)');
    expect(items[2]).toContain('alice made a recovery code for the administrator key');
  });
});

describe('AdminPanel new administrator key', () => {
  const text = (el: HTMLElement) => el.textContent?.replace(/\s+/g, ' ') ?? '';
  function roles(extra: Record<string, unknown> = {}) {
    return {
      super: 'alice', standby: '', standby_holds_key: false, takeover_days: 30, super_inactive_days: 0,
      standby_inactive_days: 0, can_take_over: false, super_holds_key: false, rotation_pending: false,
      recovery_code_exists: false, recovery_code_confirmed: false, takeover_reasons: [], protections: [],
      ...extra,
    };
  }

  beforeEach(() => {
    app.AdminCreateNewEscrowKey = vi.fn(async () => 3);
    app.AdminRecoverEscrowKey = vi.fn(async () => undefined);
  });

  it('makes a new key only with a reason and after saying what happens', async () => {
    app.AdminRoles.mockResolvedValue(roles({ rotation_pending: true }));
    const utils = render(AdminPanel);
    const group = await utils.findByRole('group', { name: 'Administrator key' });
    expect(text(group)).toContain('nobody holds it. Make a new key below.');
    expect(text(group)).toContain("You don't hold the administrator key and it has no recovery code");
    await fireEvent.click(within(group).getByRole('button', { name: 'Make a new administrator key' }));
    expect(app.AdminCreateNewEscrowKey).not.toHaveBeenCalled();

    const form = within(group).getByRole('group', { name: 'Make a new administrator key' });
    expect(text(form)).toContain('Nobody can open a user\'s data until they next sign in');
    expect(text(form)).toContain('a disabled account moves only once it\'s enabled and signs in');
    expect(text(form)).toContain("Don't include medical or personal details.");
    const make = within(form).getByRole('button', { name: 'Make new key' });
    expect(make).toBeDisabled();
    const reason = within(form).getByLabelText('Why is a new key needed?');
    await fireEvent.input(reason, { target: { value: '   ' } });
    expect(make).toBeDisabled();
    await fireEvent.input(reason, { target: { value: 'x'.repeat(501) } });
    expect(make).toBeDisabled();
    expect(text(form)).toContain('501/500');
    await fireEvent.input(reason, { target: { value: '  The recovery code is lost  ' } });
    await fireEvent.click(make);
    expect(app.AdminCreateNewEscrowKey).toHaveBeenCalledWith('The recovery code is lost');
    await waitFor(() => expect(app.AdminRoles).toHaveBeenCalledTimes(2));
  });

  it('offers the recovery code first, and a new key if the code is lost', async () => {
    app.AdminRoles.mockResolvedValue(roles({ recovery_code_exists: true, recovery_code_confirmed: true, rotation_pending: true }));
    const utils = render(AdminPanel);
    const group = await utils.findByRole('group', { name: 'Administrator key' });
    expect(text(group)).toContain('nobody holds it. Restore it with its recovery code below.');
    expect(within(group).getByRole('group', { name: 'Restore the administrator key' })).toBeInTheDocument();
    await fireEvent.click(within(group).getByRole('button', { name: 'Lost the recovery code? Make a new key' }));
    expect(within(group).getByRole('group', { name: 'Make a new administrator key' })).toBeInTheDocument();
  });

  it('sends the super administrator to remove the standby who still holds the key', async () => {
    app.AdminRoles.mockResolvedValue(roles({ standby: 'dave', standby_holds_key: true }));
    const utils = render(AdminPanel);
    const group = await utils.findByRole('group', { name: 'Administrator key' });
    expect(text(group)).toContain('first remove dave as standby, which removes their key');
    expect(within(group).queryByRole('button', { name: /new.*key/i })).not.toBeInTheDocument();
  });

  it('offers no new key to a super administrator who holds the key', async () => {
    app.AdminRoles.mockResolvedValue(roles({ super_holds_key: true }));
    const utils = render(AdminPanel);
    const group = await utils.findByRole('group', { name: 'Administrator key' });
    expect(within(group).queryByRole('button', { name: /new administrator key|Make a new key/ })).not.toBeInTheDocument();
  });

  it('describes a new key in the history', async () => {
    app.AdminRoles.mockResolvedValue(roles({ super_holds_key: true, recovery_code_exists: true, recovery_code_confirmed: true }));
    app.AdminListAccountEvents.mockResolvedValue([
      { id: 2, occurred_at: '2026-10-09T10:00:00Z', actor: 'alice', username: 'alice', action: 'escrow_key_new', detail: 'lost; 1 account sealed to it at its next sign-in' },
      { id: 1, occurred_at: '2026-10-09T10:00:00Z', actor: 'alice', username: 'bob', action: 'escrow_key_new', detail: 'lost' },
    ]);
    const utils = render(AdminPanel);
    const history = await utils.findByRole('region', { name: 'Account history' });
    await waitFor(() => expect(within(history).getAllByRole('listitem')).toHaveLength(2));
    const items = within(history).getAllByRole('listitem').map((li) => text(li));
    expect(items[0]).toContain('alice made a new administrator key because nobody held the old one (lost; 1 account sealed');
    expect(items[1]).toContain("alice made a new administrator key; bob's data moves to it at their next sign-in (lost)");
  });
});
