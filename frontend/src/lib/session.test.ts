// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, describe, expect, it, vi } from 'vitest';
import { autosave } from './autosave.svelte';
import {
  cancelNavigation,
  discardAndContinueNavigation,
  holdPage,
  leaveProject,
  navigation,
  requestNavigation,
  saveAndContinueNavigation,
  session,
} from './session.svelte';

afterEach(() => {
  cancelNavigation();
  autosave.discardAll();
  session.view = 'portfolio';
});

describe('guarded navigation', () => {
  it('stays on the editor when save fails and continues after retry', async () => {
    let value = 'saved';
    const save = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true);
    const unregister = autosave.register(() => value, save, false);
    value = 'edited';

    session.view = 'cpm';
    requestNavigation('portfolio');
    expect(navigation.pending?.view).toBe('portfolio');

    await saveAndContinueNavigation();
    expect(session.view).toBe('cpm');
    expect(navigation.pending?.view).toBe('portfolio');

    await saveAndContinueNavigation();
    expect(session.view).toBe('portfolio');
    expect(navigation.pending).toBeNull();
    unregister();
  });

  // A chart opened from far down the dashboard was shown from its middle
  // (REL-118).
  it('opens a page at its top, and leaves the scroll position of a page that stays', async () => {
    document.documentElement.scrollTop = 300;
    requestNavigation(session.view, session.editingId);
    await Promise.resolve();
    expect(document.documentElement.scrollTop).toBe(300);
    requestNavigation('gantt', 'c');
    await Promise.resolve();
    expect(session.view).toBe('gantt');
    expect(document.documentElement.scrollTop).toBe(0);
    session.editingId = null;
  });

  it('requires explicit discard before leaving', async () => {
    let value = 'saved';
    const unregister = autosave.register(() => value, () => true, false);
    value = 'edited';
    session.view = 'gantt';
    requestNavigation('dashboard');
    expect(session.view).toBe('gantt');
    await discardAndContinueNavigation();
    expect(session.view).toBe('dashboard');
    unregister();
  });

  it('asks again about discarded text when the user could not leave', async () => {
    vi.useFakeTimers();
    let value = 'saved';
    const save = vi.fn(() => true);
    const unregister = autosave.register(() => value, save);
    autosave.setInterval(1);
    try {
      value = 'edited';
      session.view = 'cpm';
      requestNavigation('portfolio', null, async () => false);
      await discardAndContinueNavigation();
      expect(session.view).toBe('cpm');

      await vi.advanceTimersByTimeAsync(3000);
      expect(save).not.toHaveBeenCalled(); // the user chose not to keep it
      requestNavigation('dashboard');
      expect(navigation.pending?.view).toBe('dashboard');
    } finally {
      unregister();
      autosave.setInterval(0);
      vi.useRealTimers();
    }
  });

  // File > Application Settings while that page is open does not reload it.
  it('asks again about discarded text when the page asked for is already open', async () => {
    let value = 'saved';
    const unregister = autosave.register(() => value, () => true);
    value = 'edited';
    session.view = 'app_settings';
    session.editingId = null;
    requestNavigation('app_settings');
    await discardAndContinueNavigation();
    requestNavigation('portfolio');
    expect(navigation.pending?.view).toBe('portfolio');
    unregister();
  });
});

// Closing a project or signing out takes a moment. Text typed, or a view
// opened, in that moment would be dropped without the prompt. jsdom does not
// enforce `inert`, so these check the property.
describe('leaving a project', () => {
  it('locks the page and refuses other navigation until the work ends', async () => {
    let finish!: (left: boolean) => void;
    session.view = 'dashboard';
    leaveProject('portfolio', () => new Promise((resolve) => { finish = resolve; }));
    expect(document.body.inert).toBe(true);
    requestNavigation('app_settings');
    expect(session.view).toBe('dashboard');

    finish(true);
    await vi.waitFor(() => expect(session.view).toBe('portfolio'));
    expect(document.body.inert).toBe(false);
    requestNavigation('app_settings');
    expect(session.view).toBe('app_settings');
  });

  it('gives the page and its focus back when the work fails', async () => {
    const field = document.body.appendChild(document.createElement('input'));
    field.focus();
    session.view = 'dashboard';
    leaveProject('portfolio', async () => false);
    field.blur(); // as a browser does for an inert field
    await vi.waitFor(() => expect(document.body.inert).toBe(false));
    expect(session.view).toBe('dashboard');
    expect(document.activeElement).toBe(field);
    field.remove();
  });
});

// Encrypting, repairing or deleting a project closes it in the backend. A view
// opened meanwhile would show a project that is not open any more.
describe('holding the page during a change to the open project', () => {
  it('refuses other navigation until the change ends, also when it fails', async () => {
    let fail!: (err: Error) => void;
    session.view = 'project_settings';
    const held = holdPage(() => new Promise<void>((_, reject) => { fail = reject; }));
    expect(document.body.inert).toBe(true);
    requestNavigation('dashboard');
    expect(session.view).toBe('project_settings');

    fail(new Error('disk full'));
    await expect(held).rejects.toThrow('disk full');
    expect(document.body.inert).toBe(false);
    requestNavigation('dashboard');
    expect(session.view).toBe('dashboard');
  });
});
