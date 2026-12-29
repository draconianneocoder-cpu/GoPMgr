// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { tick } from 'svelte';

import App from '../../App.svelte';
import { session } from '../session.svelte';
import { page } from './__test_harness__/BreakablePage.svelte';

vi.mock('../desktop-api', () => ({
  desktopApi: {
    CurrentUser: async () => null,
    GetAppInfo: async () => ({ settings: {} }),
    EnableNativeCloseGuard: async () => {},
  },
}));
vi.mock('../desktop-runtime', () => ({ desktopRuntime: { EventsOn: () => () => {} } }));
vi.mock('./project/Dashboard.svelte', () => import('./__test_harness__/BreakablePage.svelte'));
vi.mock('./project/Portfolio.svelte', () => import('./__test_harness__/BreakablePage.svelte'));

// A browser reports an error thrown in a microtask, where Svelte draws, to
// the window. Node reports it to the process, which would end the test.
const nodeQueueMicrotask = globalThis.queueMicrotask;
function browserQueueMicrotask(task: () => void) {
  nodeQueueMicrotask(() => {
    try {
      task();
    } catch (error) {
      window.dispatchEvent(new ErrorEvent('error', { error, message: String(error) }));
    }
  });
}

async function notice() {
  await screen.findByText('Something went wrong on this page');
  return screen.getByRole('alert');
}

beforeEach(() => {
  vi.stubGlobal('queueMicrotask', browserQueueMicrotask);
  page.damaged = false;
  page.saved = [];
  session.user = { id: 'u', username: 'u' } as Account;
  session.project = { id: 'p', name: 'P' } as ProjectMeta;
  session.view = 'dashboard';
});
afterEach(() => {
  vi.unstubAllGlobals();
  session.user = null;
  session.project = null;
  session.view = 'login';
});

it('says that a page stopped updating, and reopens it without losing the text', async () => {
  render(App);
  await fireEvent.input(await screen.findByLabelText('Notes'), { target: { value: 'typed' } });
  // Not fireEvent, which draws at once and would take the error itself.
  screen.getByRole('button', { name: 'Break' }).click();

  const alert = await notice();
  expect(alert).toHaveTextContent('each_key_duplicate');
  expect(screen.getByLabelText('Notes')).toHaveValue('typed');

  await fireEvent.click(within(alert).getByRole('button', { name: 'Open the page again' }));
  await fireEvent.click(await screen.findByRole('button', { name: /save and continue/i }));

  await waitFor(() => expect(screen.getByLabelText('Notes')).toHaveValue(''));
  expect(page.saved).toEqual(['typed']);
  expect(alert).toBeEmptyDOMElement();
});

it('offers another page when this one cannot be opened at all', async () => {
  page.damaged = true;
  render(App);
  await fireEvent.click(within(await notice()).getByRole('button', { name: 'Open the page again' }));
  const again = await screen.findByRole('button', { name: 'Go to the portfolio' });

  page.damaged = false;
  await fireEvent.click(again);
  expect(await screen.findByText('one')).toBeInTheDocument();
  expect(session.view).toBe('portfolio');
  expect(screen.getByRole('alert')).toBeEmptyDOMElement();
});

it('tells a drawing error from other reports', async () => {
  render(App);
  await screen.findByLabelText('Notes');
  // A browser's note about sizes, and a refused call that nobody handled.
  window.dispatchEvent(new ErrorEvent('error', { message: 'ResizeObserver loop completed with undelivered notifications.' }));
  const rejected = (message: string) =>
    window.dispatchEvent(Object.assign(new Event('unhandledrejection'), { reason: new Error(message) }));
  rejected('no project open');
  await tick();
  expect(screen.getByRole('alert')).toBeEmptyDOMElement();

  // What a built app gives when drawing fails inside an awaited tick().
  rejected('https://svelte.dev/e/each_key_duplicate');
  expect(await notice()).toHaveTextContent('dashboard, https://svelte.dev/e/each_key_duplicate');
});
