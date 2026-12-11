// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, describe, expect, it, vi } from 'vitest';
import { tick } from 'svelte';
import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';

import UnsavedChangesDialog from './UnsavedChangesDialog.svelte';
import { autosave } from '../autosave.svelte';
import { cancelNavigation, navigation, requestNavigation, session } from '../session.svelte';

// The prompt a guarded navigation opens: it takes keyboard focus (Cancel,
// the least destructive choice), keeps Tab inside, and Escape cancels
// unless a save is running (modalFocus, owned by modal-focus.test.ts).
describe('UnsavedChangesDialog', () => {
  let stop: (() => void) | null = null;
  afterEach(() => {
    cleanup();
    stop?.();
    autosave.discardAll();
    cancelNavigation();
    navigation.saving = false;
    document.body.innerHTML = '';
  });

  async function openPrompt() {
    let draft = 'clean';
    stop = autosave.register(() => draft, async () => true, false);
    draft = 'edited';
    const onCancel = vi.fn();
    const opener = document.createElement('button');
    document.body.append(opener);
    opener.focus();
    const utils = render(UnsavedChangesDialog, { props: { onCancel } });
    session.view = 'dashboard';
    requestNavigation('project_settings');
    const dialog = await utils.findByRole('alertdialog', { name: 'Unsaved changes' });
    return { utils, dialog, onCancel };
  }

  it('focuses Cancel on open and moves Tab through the prompt in both directions', async () => {
    const { utils } = await openPrompt();
    const cancel = utils.getByRole('button', { name: 'Cancel' });
    const discard = utils.getByRole('button', { name: 'Discard' });
    const save = utils.getByRole('button', { name: 'Save and continue' });
    await waitFor(() => expect(document.activeElement).toBe(cancel));

    for (const [from, to, shiftKey] of [
      [cancel, discard, false],
      [discard, save, false],
      [save, cancel, false],
      [cancel, save, true],
      [save, discard, true],
      [discard, cancel, true],
    ] as const) {
      const event = new KeyboardEvent('keydown', { key: 'Tab', shiftKey, bubbles: true, cancelable: true });
      await fireEvent(from, event);
      expect(event.defaultPrevented).toBe(true);
      expect(document.activeElement).toBe(to);
    }
  });

  it('cancels on Escape, but not while saving', async () => {
    const { dialog, onCancel } = await openPrompt();
    navigation.saving = true;
    await fireEvent.keyDown(dialog, { key: 'Escape' });
    expect(onCancel).not.toHaveBeenCalled();
    navigation.saving = false;
    await fireEvent.keyDown(dialog, { key: 'Escape' });
    expect(onCancel).toHaveBeenCalledOnce();
  });

  it('returns focus to the opener when Cancel closes the prompt', async () => {
    let draft = 'clean';
    stop = autosave.register(() => draft, async () => true, false);
    draft = 'edited';
    const opener = document.createElement('button');
    opener.textContent = 'Edit stakeholder';
    document.body.append(opener);
    opener.focus();
    const onCancel = vi.fn(() => cancelNavigation());
    const utils = render(UnsavedChangesDialog, { props: { onCancel } });
    session.view = 'dashboard';
    requestNavigation('project_settings');
    await utils.findByRole('alertdialog', { name: 'Unsaved changes' });

    await fireEvent.click(utils.getByRole('button', { name: 'Cancel' }));

    expect(onCancel).toHaveBeenCalledOnce();
    expect(navigation.pending).toBeNull();
    expect(document.activeElement).toBe(opener);
  });

  // NATIVE-02-FOCUS-01: disabling the focused Save button dropped keyboard
  // focus behind the quit dialog, so Save and continue could not be reached
  // after the database refused the write.
  describe('save focus while a write is refused', () => {
    const refused = 'write stakeholder: database is locked';
    let editor: { value: string };
    let save: ReturnType<typeof vi.fn>;
    let rejectSave: (reason?: unknown) => void;

    function installDeferredSave() {
      editor = { value: 'clean' };
      rejectSave = () => {};
      save = vi.fn(() => {
        if (save.mock.calls.length > 1) return Promise.resolve(true);
        return new Promise<boolean>((_resolve, reject) => {
          rejectSave = reject;
        });
      });
      stop = autosave.register(() => editor.value, save, false);
      editor.value = 'Alpha3 Native 02 Retried';
    }

    async function openDeferredPrompt(focusBeforeOpen?: HTMLElement) {
      installDeferredSave();
      const opener = document.createElement('button');
      opener.textContent = 'Edit stakeholder';
      document.body.append(opener);
      opener.focus();
      const onCancel = vi.fn(() => cancelNavigation());
      const utils = render(UnsavedChangesDialog, { props: { onCancel } });
      session.view = 'dashboard';
      focusBeforeOpen?.focus();
      requestNavigation('project_settings');
      const dialog = await utils.findByRole('alertdialog', { name: 'Unsaved changes' });
      return { utils, dialog, opener, onCancel };
    }

    function mountModal(label: string, role: 'dialog' | 'alertdialog' = 'dialog') {
      const modal = document.createElement('div');
      modal.setAttribute('role', role);
      modal.setAttribute('aria-modal', 'true');
      modal.tabIndex = -1;
      const control = document.createElement('button');
      control.type = 'button';
      control.textContent = label;
      modal.append(control);
      document.body.append(modal);
      return { modal, control };
    }

    function pressTab(shiftKey = false): KeyboardEvent {
      const target = document.activeElement instanceof HTMLElement ? document.activeElement : document.body;
      const event = new KeyboardEvent('keydown', {
        key: 'Tab',
        shiftKey,
        bubbles: true,
        cancelable: true,
      });
      target.dispatchEvent(event);
      return event;
    }

    it('holds focus on the dialog while saving and returns it to the enabled retry after refusal', async () => {
      const { utils, dialog, opener } = await openDeferredPrompt();
      const saveButton = utils.getByRole('button', { name: 'Save and continue' });
      saveButton.focus();
      await fireEvent.click(saveButton);
      await waitFor(() => expect(document.activeElement).toBe(dialog));
      expect(utils.getByRole('button', { name: 'Saving…' })).toBeDisabled();
      expect(utils.getByRole('button', { name: 'Cancel' })).toBeDisabled();
      expect(utils.getByRole('button', { name: 'Discard' })).toBeDisabled();

      const forward = pressTab();
      expect(forward.defaultPrevented).toBe(true);
      expect(document.activeElement).toBe(dialog);
      const backward = pressTab(true);
      expect(backward.defaultPrevented).toBe(true);
      expect(document.activeElement).toBe(dialog);

      const behind = document.createElement('button');
      behind.textContent = 'Editor behind dialog';
      document.body.append(behind);
      behind.focus();
      rejectSave(new Error(refused));

      const retry = await utils.findByRole('button', { name: 'Save and continue' });
      await waitFor(() => expect(document.activeElement).toBe(retry));
      expect(retry).toBeEnabled();
      expect(utils.getByRole('alert')).toHaveTextContent(refused);
      expect(editor.value).toBe('Alpha3 Native 02 Retried');
      expect(autosave.hasDirty()).toBe(true);
      expect(navigation.pending).not.toBeNull();
      expect(save).toHaveBeenCalledOnce();

      await fireEvent.click(retry);
      await waitFor(() => expect(navigation.pending).toBeNull());
      expect(save).toHaveBeenCalledTimes(2);
      expect(autosave.hasDirty()).toBe(false);
      expect(editor.value).toBe('Alpha3 Native 02 Retried');
      expect(document.activeElement).toBe(opener);
    });

    it('does not start a second save while one is in flight', async () => {
      const { utils } = await openDeferredPrompt();
      const saveButton = utils.getByRole('button', { name: 'Save and continue' });
      await fireEvent.click(saveButton);
      await fireEvent.click(saveButton);

      expect(save).toHaveBeenCalledOnce();
      expect(navigation.saving).toBe(true);
      expect(navigation.error).toBe('');
      expect(editor.value).toBe('Alpha3 Native 02 Retried');
    });

    it('does not steal focus when the same dialog is still showing a different prompt', async () => {
      const { utils } = await openDeferredPrompt();
      const prompt = navigation.pending;
      await fireEvent.click(utils.getByRole('button', { name: 'Save and continue' }));
      await waitFor(() => expect(navigation.saving).toBe(true));

      navigation.pending = { view: 'help', editingId: null };
      const replacement = document.createElement('button');
      replacement.textContent = 'Replacement prompt';
      document.body.append(replacement);
      replacement.focus();
      rejectSave(new Error(refused));
      await waitFor(() => expect(navigation.saving).toBe(false));

      expect(navigation.pending).not.toBe(prompt);
      expect(document.activeElement).toBe(replacement);
    });

    it('returns focus to Save when the covered editor is focused again', async () => {
      // An earlier alertdialog must not win by document order. The editor
      // matches StakeholderManager: role="dialog", and it owned focus before
      // this prompt opened.
      mountModal('Earlier confirmation', 'alertdialog');
      const editor = mountModal('Hourly rate');
      const { utils } = await openDeferredPrompt(editor.control);
      await fireEvent.click(utils.getByRole('button', { name: 'Save and continue' }));
      await waitFor(() => expect(navigation.saving).toBe(true));
      editor.control.focus();

      rejectSave(new Error(refused));
      const retry = await utils.findByRole('button', { name: 'Save and continue' });
      await waitFor(() => expect(document.activeElement).toBe(retry));
      expect(retry).toBeEnabled();
    });

    it('does not steal focus from a modal that opened after this prompt', async () => {
      const { utils } = await openDeferredPrompt();
      await fireEvent.click(utils.getByRole('button', { name: 'Save and continue' }));
      await waitFor(() => expect(navigation.saving).toBe(true));
      const newer = mountModal('Newer confirmation', 'alertdialog');
      newer.control.focus();

      rejectSave(new Error(refused));
      await waitFor(() => expect(navigation.saving).toBe(false));
      expect(document.activeElement).toBe(newer.control);
      expect(utils.getByRole('button', { name: 'Save and continue' })).toBeEnabled();
    });

    it('does not steal focus when the prompt is dismissed before the save finishes', async () => {
      const { utils } = await openDeferredPrompt();
      await fireEvent.click(utils.getByRole('button', { name: 'Save and continue' }));
      await waitFor(() => expect(navigation.saving).toBe(true));
      cancelNavigation();
      await tick();
      const resumed = document.createElement('button');
      resumed.textContent = 'Resumed editor';
      document.body.append(resumed);
      resumed.focus();
      rejectSave(new Error(refused));
      await waitFor(() => expect(navigation.saving).toBe(false));

      expect(navigation.pending).toBeNull();
      expect(document.activeElement).toBe(resumed);
    });
  });
});
