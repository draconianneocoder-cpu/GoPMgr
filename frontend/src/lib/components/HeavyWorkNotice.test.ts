// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';

import HeavyWorkNotice from './HeavyWorkNotice.svelte';

const mocks = vi.hoisted(() => ({
  StopWaitingWork: vi.fn(),
  listeners: new Map<string, (data: unknown) => void>(),
}));
vi.mock('../desktop-api', () => ({ desktopApi: { StopWaitingWork: mocks.StopWaitingWork } }));
vi.mock('../desktop-runtime', () => ({
  desktopRuntime: {
    EventsOn: (name: string, callback: (data: unknown) => void) => {
      mocks.listeners.set(name, callback);
      return () => mocks.listeners.delete(name);
    },
  },
}));

function changed(revision: number, running: string, waiting: string[]) {
  mocks.listeners.get('heavy:changed')?.({ revision, running, waiting });
}

beforeEach(() => {
  vi.useFakeTimers();
  mocks.StopWaitingWork.mockReset().mockResolvedValue(undefined);
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

it('says what waits for what, and lets the user end the wait', async () => {
  render(HeavyWorkNotice);
  changed(1, 'simulation', []);
  changed(2, 'simulation', ['schedule_import']);
  await vi.advanceTimersByTimeAsync(499);
  expect(screen.queryByText('Schedule import')).toBeNull(); // a short wait is not worth a notice
  await vi.advanceTimersByTimeAsync(1);
  const notice = screen.getByRole('status');
  expect(notice).toHaveTextContent(/In progress Simulation Waiting Schedule import/);

  changed(3, 'simulation', ['schedule_import', 'report']);
  await tick();
  expect(notice).toHaveTextContent('Schedule import, Report');

  mocks.StopWaitingWork.mockRejectedValueOnce(new Error('no answer'));
  await fireEvent.click(screen.getByRole('button', { name: 'Stop waiting' }));
  await vi.advanceTimersByTimeAsync(0);
  expect(notice).toHaveTextContent('The wait could not be stopped: no answer');
  await fireEvent.click(screen.getByRole('button', { name: 'Stop waiting' }));
  expect(mocks.StopWaitingWork).toHaveBeenLastCalledWith('');
  changed(4, 'simulation', []);
  await tick();
  expect(notice).toBeEmptyDOMElement();
});

// Another open copy of GoPMgr has the turn; what it does is not known here.
it('says that another open copy is at work', async () => {
  render(HeavyWorkNotice);
  changed(1, '', ['levelling']);
  await vi.advanceTimersByTimeAsync(500);
  expect(screen.getByRole('status')).toHaveTextContent(
    /In progress A task in another open copy of GoPMgr Waiting Resource levelling/,
  );
});

// The backend tells each state from the call that made it, so an older one
// can arrive last. It must not bring a finished wait back.
it('ignores a state that a newer one has overtaken', async () => {
  render(HeavyWorkNotice);
  changed(8, '', []);
  changed(7, 'report', ['levelling']);
  await vi.advanceTimersByTimeAsync(1000);
  expect(screen.getByRole('status')).toBeEmptyDOMElement();
});
