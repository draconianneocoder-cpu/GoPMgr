// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';

import Login from './Login.svelte';
import { expectExactText } from '../__test_harness__/exact-text';
import { session } from '../../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

const account = {
  username: 'alice',
  display_name: 'Alice',
  data_dir: '/tmp/gopmgr-test/alice',
  created_at: '',
  last_login: '',
  is_admin: false,
};

function deferred<T>() {
  let resolve: (value: T) => void;
  let reject: (reason?: unknown) => void;
  const promise = new Promise<T>((done, fail) => { resolve = done; reject = fail; });
  return { promise, resolve: resolve!, reject: reject! };
}

function installApp(overrides: Record<string, ReturnType<typeof vi.fn>> = {}) {
  const app = {
    AccountSetup: vi.fn(async () => ({ has_accounts: true, has_admin: true })),
    Login: vi.fn(async () => account),
    ...overrides,
  };
  desktopApiMock.current = app;
  return app;
}

async function fillCredentials(utils: ReturnType<typeof render>) {
  await fireEvent.input(utils.getByLabelText('Username'), { target: { value: 'alice' } });
  await fireEvent.input(utils.getByLabelText('Password'), { target: { value: 'correct horse battery staple' } });
}

afterEach(() => {
  cleanup();
  session.user = null;
  session.view = 'login';
  session.signInUsername = null;
  vi.restoreAllMocks();
});

describe('Login', () => {
  it('fills in the username from a recovery reset once, with the cursor in the password field', async () => {
    installApp();
    session.signInUsername = 'alice';
    const first = render(Login);

    expect(first.getByLabelText('Username')).toHaveValue('alice');
    await waitFor(() => expect(first.getByLabelText('Password')).toHaveFocus());
    expect(session.signInUsername).toBeNull();

    // Signing out later, or any other visit, starts blank.
    cleanup();
    const second = render(Login);
    expect(second.getByLabelText('Username')).toHaveValue('');
    await waitFor(() => expect(second.getByLabelText('Username')).toHaveFocus());
  });

  it('keeps the username and a shown password exactly as typed', async () => {
    installApp();
    const utils = render(Login);
    await fireEvent.click(utils.getByRole('button', { name: 'Show password' }));
    expect(utils.getByLabelText('Password')).toHaveAttribute('type', 'text');

    expectExactText(utils.getByLabelText('Username'), utils.getByLabelText('Password'));
  });

  it('submits the exact credentials once, stores the returned account, and opens the portfolio', async () => {
    const app = installApp();
    const utils = render(Login);
    await fillCredentials(utils);

    await fireEvent.submit(utils.container.querySelector('form')!);

    await waitFor(() => expect(app.Login).toHaveBeenCalledWith('alice', 'correct horse battery staple'));
    expect(app.Login).toHaveBeenCalledTimes(1);
    expect(session.user).toEqual(account);
    expect(session.view).toBe('portfolio');
  });

  it('accepts only one submission while authentication is pending', async () => {
    const pendingLogin = deferred<typeof account>();
    const app = installApp({ Login: vi.fn(() => pendingLogin.promise) });
    const utils = render(Login);
    await fillCredentials(utils);
    const form = utils.container.querySelector('form')!;

    await fireEvent.submit(form);
    await fireEvent.submit(form);

    expect(app.Login).toHaveBeenCalledTimes(1);
    expect(utils.getByRole('button', { name: 'Signing in…' })).toBeDisabled();

    pendingLogin.resolve(account);
    await waitFor(() => expect(session.view).toBe('portfolio'));
    expect(session.user).toEqual(account);
  });

  it('keeps the session on Login and exposes no backend details after authentication fails', async () => {
    const app = installApp({ Login: vi.fn(async () => { throw new Error('database password verification failed'); }) });
    const utils = render(Login);
    await fillCredentials(utils);

    await fireEvent.submit(utils.container.querySelector('form')!);

    expect(await utils.findByRole('alert')).toHaveTextContent('Invalid username or password.');
    expect(utils.queryByText('database password verification failed')).not.toBeInTheDocument();
    expect(session.user).toBeNull();
    expect(session.view).toBe('login');
    expect(utils.getByRole('button', { name: 'SIGN IN' })).toBeEnabled();
    expect(app.Login).toHaveBeenCalledTimes(1);
  });

  it('tells a disabled account why it cannot sign in, and keeps every other failure generic', async () => {
    const app = installApp({
      Login: vi.fn()
        .mockRejectedValueOnce(new Error('this account is disabled; ask your administrator to enable it'))
        .mockRejectedValueOnce(new Error('users: update last_login: database is locked')),
    });
    const utils = render(Login);
    await fillCredentials(utils);
    await fireEvent.submit(utils.container.querySelector('form')!);
    expect(await utils.findByRole('alert')).toHaveTextContent('This account is disabled. Ask your administrator to enable it.');

    await fireEvent.submit(utils.container.querySelector('form')!);
    await waitFor(() => expect(app.Login).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(utils.getByRole('alert')).toHaveTextContent('Invalid username or password.'));
    expect(session.user).toBeNull();
  });

  it('says that capitals count, in the same words whatever name was typed, but not to a disabled account', async () => {
    const app = installApp({ Login: vi.fn(async () => { throw new Error('invalid credentials'); }) });
    const utils = render(Login);
    await fillCredentials(utils);
    const messages: (string | null)[] = [];
    for (const name of ['alice', 'Alice', 'nobody']) {
      await fireEvent.input(utils.getByLabelText('Username'), { target: { value: name } });
      await fireEvent.submit(utils.container.querySelector('form')!);
      await waitFor(() => expect(app.Login).toHaveBeenLastCalledWith(name, 'correct horse battery staple'));
      messages.push((await utils.findByRole('alert')).textContent);
    }
    expect(messages).toEqual(Array(3).fill(
      'Invalid username or password. Capital letters count in a username: “alice” is not “Alice”. '
      + 'A username made on a Mac may start with a capital letter you did not type.',
    ));

    app.Login.mockRejectedValue(new Error('this account is disabled; ask your administrator to enable it'));
    await fireEvent.submit(utils.container.querySelector('form')!);
    await waitFor(() => expect(utils.getByRole('alert')).toHaveTextContent(/^This account is disabled\. Ask your administrator to enable it\.$/));
  });

  it('fails open to account creation only after the setup check fails', async () => {
    const setupCheck = deferred<{ has_accounts: boolean; has_admin: boolean }>();
    const app = installApp({ AccountSetup: vi.fn(() => setupCheck.promise) });
    const utils = render(Login);

    await waitFor(() => expect(app.AccountSetup).toHaveBeenCalledOnce());
    expect(utils.queryByRole('button', { name: 'Create a new account' })).not.toBeInTheDocument();
    expect(utils.queryByText(/contact your administrator/i)).not.toBeInTheDocument();

    setupCheck.reject(new Error('system database unavailable'));

    expect(await utils.findByRole('button', { name: 'Create a new account' })).toBeInTheDocument();
    expect(utils.queryByText(/contact your administrator/i)).not.toBeInTheDocument();
  });

  it('offers account creation on a machine with no accounts and says the first becomes administrator', async () => {
    installApp({ AccountSetup: vi.fn(async () => ({ has_accounts: false, has_admin: false })) });
    const utils = render(Login);

    expect(await utils.findByRole('button', { name: 'Create a new account' })).toBeInTheDocument();
    expect(utils.getByText(/first account you create becomes this computer's GoPMgr administrator/i)).toBeInTheDocument();
    expect(utils.queryByText(/contact your administrator/i)).not.toBeInTheDocument();
  });

  it('withholds account creation when accounts exist but none is an administrator', async () => {
    installApp({ AccountSetup: vi.fn(async () => ({ has_accounts: true, has_admin: false })) });
    const utils = render(Login);

    expect(await utils.findByText(/Sign in, then use Become administrator in App Settings/)).toBeInTheDocument();
    expect(utils.queryByRole('button', { name: 'Create a new account' })).not.toBeInTheDocument();
    expect(utils.queryByText(/contact your administrator/i)).not.toBeInTheDocument();
  });

  it('points to the administrator once one exists', async () => {
    installApp();
    const utils = render(Login);

    expect(await utils.findByText(/contact your administrator/i)).toBeInTheDocument();
    expect(utils.queryByRole('button', { name: 'Create a new account' })).not.toBeInTheDocument();
    expect(utils.queryByText(/No accounts yet|No administrator is configured/)).not.toBeInTheDocument();
  });
});

// An account an administrator created signs in only after its user
// chooses their own password; the account then makes its recovery codes.
describe('Login first sign-in', () => {
  const temporary = 'correct horse battery staple';
  const mustSet = new Error('Set your own password to finish signing in for the first time.');

  async function reachSetPassword(app: ReturnType<typeof installApp>) {
    const utils = render(Login);
    await fillCredentials(utils);
    await fireEvent.submit(utils.container.querySelector('form')!);
    await utils.findByRole('heading', { name: 'Choose your own password' });
    expect(app.Login).toHaveBeenCalledWith('alice', temporary);
    return utils;
  }

  async function choose(utils: ReturnType<typeof render>, password: string, confirm = password) {
    await fireEvent.input(utils.getByLabelText('New password'), { target: { value: password } });
    await fireEvent.input(utils.getByLabelText('Confirm new password'), { target: { value: confirm } });
    await fireEvent.submit(utils.container.querySelector('form')!);
  }

  it('sets the password, signs in, and shows the new recovery codes', async () => {
    const app = installApp({
      Login: vi.fn(async () => { throw mustSet; }),
      CompleteFirstSignIn: vi.fn(async () => account),
      IssueRecoveryCodes: vi.fn(async () => ['AAAAAAAA-BBBBBBBB']),
    });
    const utils = await reachSetPassword(app);
    expect(session.user).toBeNull();
    expect(utils.getByLabelText('New password')).toHaveFocus();

    await fireEvent.click(utils.getByLabelText('Show password'));
    expectExactText(utils.getByLabelText('New password'), utils.getByLabelText('Confirm new password'));

    await choose(utils, 'my own passphrase');
    await utils.findByText('AAAAAAAA-BBBBBBBB');
    expect(app.CompleteFirstSignIn).toHaveBeenCalledWith('alice', temporary, 'my own passphrase');
    expect(app.IssueRecoveryCodes).toHaveBeenCalledOnce();
    expect(session.user).toBeNull(); // no menu item can leave the codes

    await fireEvent.click(utils.getByLabelText('I have saved my recovery codes somewhere safe.'));
    await fireEvent.click(utils.getByRole('button', { name: 'CONTINUE TO GOPMGR' }));
    expect(session.view).toBe('portfolio');
    expect(session.user).toEqual(account);
  });

  it('cannot be left while the password is set and the codes are made', async () => {
    const app = installApp({
      Login: vi.fn(async () => { throw mustSet; }),
      CompleteFirstSignIn: vi.fn(async () => account),
      IssueRecoveryCodes: vi.fn(() => new Promise(() => {})),
    });
    const utils = await reachSetPassword(app);
    await choose(utils, 'my own passphrase');
    expect(utils.getByRole('button', { name: 'Back to sign in' })).toBeDisabled();
  });

  it('checks the new password before sending it', async () => {
    const app = installApp({
      Login: vi.fn(async () => { throw mustSet; }),
      CompleteFirstSignIn: vi.fn(async () => account),
    });
    const utils = await reachSetPassword(app);
    for (const [password, confirm, message] of [
      ['short', 'short', 'Password must be at least 8 characters.'],
      ['my own passphrase', 'something else', 'Passwords do not match.'],
      [temporary, temporary, 'Choose a password different from the temporary one.'],
    ]) {
      await choose(utils, password, confirm);
      expect(await utils.findByRole('alert')).toHaveTextContent(message);
    }
    expect(app.CompleteFirstSignIn).not.toHaveBeenCalled();
  });

  it('shows a refusal and stays on the step; Back to sign in clears the passwords', async () => {
    const app = installApp({
      Login: vi.fn(async () => { throw mustSet; }),
      CompleteFirstSignIn: vi.fn(async () => {
        throw new Error('your account folder already holds files, so nothing was changed; ask your administrator to move them out, then try again');
      }),
    });
    const utils = await reachSetPassword(app);
    await choose(utils, 'my own passphrase');
    expect(await utils.findByRole('alert')).toHaveTextContent('your account folder already holds files');
    expect(session.user).toBeNull();

    await fireEvent.click(utils.getByRole('button', { name: 'Back to sign in' }));
    expect(utils.getByLabelText('Password')).toHaveValue('');
    expect(utils.getByLabelText('Username')).toHaveValue('alice');
  });

  it('shows a wrong temporary password as invalid credentials', async () => {
    const app = installApp({
      Login: vi.fn(async () => { throw mustSet; }),
      CompleteFirstSignIn: vi.fn(async () => { throw new Error('invalid credentials'); }),
    });
    const utils = await reachSetPassword(app);
    await choose(utils, 'my own passphrase');
    // The username was accepted a step earlier, so capitals are not the cause.
    expect((await utils.findByRole('alert')).textContent).toBe('Invalid username or password.');
  });
});
