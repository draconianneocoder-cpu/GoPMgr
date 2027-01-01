// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';

import App from '../../App.svelte';
import { session } from '../session.svelte';

const mock = vi.hoisted(() => ({
  api: {} as Record<string, ReturnType<typeof vi.fn>>,
  events: {} as Record<string, () => void>,
  missing: false,
}));
vi.mock('../desktop-api', () => ({ get desktopApi() { return mock.api; } }));
vi.mock('../desktop-runtime', () => ({
  desktopRuntime: { EventsOn: (name: string, fn: () => void) => { mock.events[name] = fn; return () => {}; } },
}));
vi.mock('./project/Dashboard.svelte', () => import('./__test_harness__/BreakablePage.svelte'));
vi.mock('./project/ProjectPicker.svelte', () => {
  if (mock.missing) throw new Error('page is missing');
  return import('./__test_harness__/BreakablePage.svelte');
});
vi.mock('./project/ProjectLaunchpad.svelte', () => { throw new Error('page is missing'); });
vi.mock('./project/Portfolio.svelte', () => import('./__test_harness__/BreakablePage.svelte'));

beforeEach(() => {
  mock.api = {
    CurrentUser: vi.fn(async () => null),
    GetAppInfo: vi.fn(async () => ({ settings: {} })),
    EnableNativeCloseGuard: vi.fn(async () => undefined),
    AccountSetup: vi.fn(async () => ({ has_accounts: false, has_admin: false })),
    CreateAccount: vi.fn(async () => ({ username: 'alice', display_name: 'Alice', is_admin: true })),
    IssueRecoveryCodes: vi.fn(async () => ['AAAAAAAA-BBBBBBBB']),
  };
  session.user = null;
  session.project = null;
  session.view = 'login';
});
afterEach(() => {
  cleanup();
  session.user = null;
  session.project = null;
  session.view = 'login';
});

it('keeps the page and its text when closing the project fails', async () => {
  session.user = { username: 'u' } as Account;
  session.project = { id: 'p', name: 'P' } as ProjectMeta;
  session.view = 'dashboard';
  mock.api.CloseProject = vi.fn(async () => { throw new Error('disk full'); });
  render(App);
  await screen.findByLabelText('Notes');
  mock.events['menu:close-project']();
  expect(await screen.findByText(/Could not close project: disk full/)).toBeInTheDocument();
  expect(screen.getByLabelText('Notes')).toBeInTheDocument();
});

it('keeps the sign-in page when the close guard cannot be set', async () => {
  mock.api.EnableNativeCloseGuard = vi.fn(async () => { throw new Error('no window'); });
  render(App);
  expect(await screen.findByText(/Could not enable the native close guard: no window/)).toBeInTheDocument();
  expect(await screen.findByLabelText('Password')).toBeInTheDocument();
});

it('keeps new recovery codes on screen when a menu item asks for another page', async () => {
  session.view = 'create_account';
  render(App);
  const type = async (label: string, value: string) => fireEvent.input(await screen.findByLabelText(label), { target: { value } });
  await type('Username', 'alice');
  await type('Password', 'correct horse battery');
  await type('Confirm password', 'correct horse battery');
  await fireEvent.submit(document.querySelector('form')!);
  await screen.findByText('AAAAAAAA-BBBBBBBB');

  for (const item of ['dashboard', 'new-project', 'open-project', 'app-settings', 'help']) mock.events[`menu:${item}`]();
  await new Promise((resolve) => setTimeout(resolve));
  expect(session.view).toBe('create_account');
  expect(screen.getByText('AAAAAAAA-BBBBBBBB')).toBeInTheDocument();

  await fireEvent.click(screen.getByLabelText('I have saved my recovery codes somewhere safe.'));
  await fireEvent.click(screen.getByRole('button', { name: 'CONTINUE TO GOPMGR' }));
  await waitFor(() => expect(session.view).toBe('portfolio'));
  expect(session.user?.username).toBe('alice');
});

it('offers a page that could not be loaded again, and a page to go to instead', async () => {
  mock.missing = true;
  session.user = { username: 'u' } as Account;
  session.view = 'project_picker';
  render(App);
  expect(await screen.findByText(/This page could not be opened/)).toBeInTheDocument();

  mock.missing = false;
  await fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(await screen.findByLabelText('Notes')).toBeInTheDocument();
});

it('leads from a page that could not be loaded to one the user can open', async () => {
  mock.missing = true;
  session.user = { username: 'u' } as Account;
  session.view = 'launchpad';
  render(App);
  await screen.findByText(/This page could not be opened/);
  await fireEvent.click(screen.getByRole('button', { name: 'Go to the portfolio' })); // no project is open
  expect(await screen.findByLabelText('Notes')).toBeInTheDocument();
  expect(session.view).toBe('portfolio');
});
