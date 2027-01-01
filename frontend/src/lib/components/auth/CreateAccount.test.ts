// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';

import CreateAccount from './CreateAccount.svelte';
import { expectExactText } from '../__test_harness__/exact-text';
import { session } from '../../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

const account = {
  username: 'alice',
  display_name: 'alice',
  data_dir: '/tmp/gopmgr-test/alice',
  created_at: '',
  last_login: '',
  is_admin: true,
};

function installApp(overrides: Record<string, ReturnType<typeof vi.fn>> = {}) {
  const app = {
    AccountSetup: vi.fn(async () => ({ has_accounts: false, has_admin: false })),
    CreateAccount: vi.fn(async () => account),
    IssueRecoveryCodes: vi.fn(async () => ['AAAAAAAA-BBBBBBBB']),
    ...overrides,
  };
  desktopApiMock.current = app;
  return app;
}

async function fillForm(utils: ReturnType<typeof render>) {
  await fireEvent.input(utils.getByLabelText('Username'), { target: { value: 'alice' } });
  await fireEvent.input(utils.getByLabelText('Password'), { target: { value: 'correct horse battery' } });
  await fireEvent.input(utils.getByLabelText('Confirm password'), { target: { value: 'correct horse battery' } });
}

afterEach(() => {
  cleanup();
  session.user = null;
  session.view = 'login';
  vi.restoreAllMocks();
});

describe('CreateAccount', () => {
  it('tells the first user their account becomes the administrator, with no role choice to make', async () => {
    installApp();
    const utils = render(CreateAccount);

    expect(await utils.findByText(/This account will be the GoPMgr administrator/)).toBeInTheDocument();
    expect(utils.queryByRole('checkbox')).not.toBeInTheDocument();
  });

  // Both password boxes could be changed the same way and still match.
  it('keeps the username and both shown passwords exactly as typed', async () => {
    installApp();
    const utils = render(CreateAccount);
    for (const show of utils.getAllByRole('button', { name: 'Show password' })) await fireEvent.click(show);
    const password = utils.getByLabelText('Password');
    const confirm = utils.getByLabelText('Confirm password');
    expect(password).toHaveAttribute('type', 'text');
    expect(confirm).toHaveAttribute('type', 'text');

    expectExactText(utils.getByLabelText('Username'), password, confirm);
  });

  it('shows no first-user notice when accounts already exist or the check fails', async () => {
    for (const setup of [
      vi.fn(async () => ({ has_accounts: true, has_admin: true })),
      vi.fn(async () => { throw new Error('system database unavailable'); }),
    ]) {
      const app = installApp({ AccountSetup: setup });
      const utils = render(CreateAccount);
      await waitFor(() => expect(app.AccountSetup).toHaveBeenCalledOnce());
      expect(utils.queryByText(/This account will be the GoPMgr administrator/)).not.toBeInTheDocument();
      cleanup();
    }
  });

  it('leaves the role to the backend and signs the new account in', async () => {
    const app = installApp();
    const utils = render(CreateAccount);
    await fillForm(utils);
    await fireEvent.submit(utils.container.querySelector('form')!);

    await waitFor(() => expect(app.CreateAccount).toHaveBeenCalledOnce());
    expect(app.CreateAccount).toHaveBeenCalledWith('alice', 'alice', 'correct horse battery', false);
    expect(await utils.findByText('Save your recovery codes')).toBeInTheDocument();
    // Signed in on screen only then, so that no menu item can leave the codes.
    expect(session.user).toBeNull();
    await fireEvent.click(utils.getByLabelText('I have saved my recovery codes somewhere safe.'));
    await fireEvent.click(utils.getByRole('button', { name: 'CONTINUE TO GOPMGR' }));
    expect(session.user).toEqual(account);
  });

  it('points to App Settings when recovery codes could not be made', async () => {
    installApp({ IssueRecoveryCodes: vi.fn(async () => { throw new Error('entropy unavailable'); }) });
    const utils = render(CreateAccount);
    await fillForm(utils);
    await fireEvent.submit(utils.container.querySelector('form')!);

    expect(await utils.findByRole('alert')).toHaveTextContent(/Create your recovery codes in\s+App Settings, under Account/);
    expect(utils.getByRole('alert')).not.toHaveTextContent('Project Settings');
    await fireEvent.click(utils.getByRole('button', { name: 'CONTINUE TO GOPMGR' }));
    expect(session.user).toEqual(account);
  });

  // Leaving then would hide codes that are shown only once.
  it('cannot be left while the account and its codes are being made', async () => {
    installApp({ IssueRecoveryCodes: vi.fn(() => new Promise(() => {})) });
    const utils = render(CreateAccount);
    await fillForm(utils);
    await fireEvent.submit(utils.container.querySelector('form')!);
    expect(utils.getByRole('button', { name: 'Back to sign in' })).toBeDisabled();
  });

  it('explains a refused creation in plain language', async () => {
    installApp({
      AccountSetup: vi.fn(async () => ({ has_accounts: true, has_admin: true })),
      CreateAccount: vi.fn(async () => { throw new Error('account creation requires administrator privileges'); }),
    });
    const utils = render(CreateAccount);
    await fillForm(utils);
    await fireEvent.submit(utils.container.querySelector('form')!);

    expect(await utils.findByRole('alert')).toHaveTextContent(
      'This computer already has GoPMgr accounts. Ask your administrator to create yours.',
    );
    expect(session.user).toBeNull();
  });

  describe('saving the recovery codes', () => {
    async function reachCodes(app: ReturnType<typeof installApp>) {
      const utils = render(CreateAccount);
      await fillForm(utils);
      await fireEvent.submit(utils.container.querySelector('form')!);
      await utils.findByText('Save your recovery codes');
      return { app, utils, save: utils.getByRole('button', { name: 'Save as .txt…' }) };
    }

    it('saves the new account\'s codes under its username', async () => {
      const { app, utils, save } = await reachCodes(installApp({
        SaveRecoveryCodesFile: vi.fn(async () => '/Users/alice/gopmgr-recovery-codes-alice.txt'),
      }));
      await fireEvent.click(save);

      expect(app.SaveRecoveryCodesFile).toHaveBeenCalledWith('alice', ['AAAAAAAA-BBBBBBBB']);
      expect(await utils.findByText(
        'Saved to /Users/alice/gopmgr-recovery-codes-alice.txt. Keep a copy somewhere other than this computer.',
      )).toBeInTheDocument();
      expect(utils.queryByRole('alert')).not.toBeInTheDocument();
    });

  });
});
