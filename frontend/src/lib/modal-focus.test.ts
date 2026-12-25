// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, describe, expect, it, vi } from 'vitest';
import { tick } from 'svelte';

import { modalFocus as attach } from './modal-focus';

// The keyboard contract of every custom modal that uses modalFocus; each
// dialog's own test checks only that it uses it.
describe('modalFocus', () => {
  const attached: ReturnType<typeof attach>[] = [];
  const modalFocus: typeof attach = (node, options) => {
    const action = attach(node, options);
    attached.push(action);
    return action;
  };
  afterEach(() => {
    for (const action of attached.splice(0)) action.destroy();
    document.body.innerHTML = '';
  });

  function setup(dialogHTML: string) {
    document.body.innerHTML = `<button id="opener">Open</button><div id="dialog" tabindex="-1">${dialogHTML}</div><button id="behind">Behind</button>`;
    const opener = document.getElementById('opener') as HTMLButtonElement;
    const dialog = document.getElementById('dialog') as HTMLElement;
    opener.focus();
    return { opener, dialog };
  }

  function tab(node: HTMLElement, shiftKey = false) {
    node.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', shiftKey, bubbles: true, cancelable: true }));
  }

  it('moves focus to the first enabled control, keeps Tab inside, and restores focus on close', async () => {
    const { opener, dialog } = setup('<button disabled>Off</button><input id="first"><button id="last">Save</button>');
    const action = modalFocus(dialog);
    await tick();
    expect(document.activeElement?.id).toBe('first');

    (document.getElementById('last') as HTMLElement).focus();
    tab(dialog);
    expect(document.activeElement?.id).toBe('first');
    tab(dialog, true);
    expect(document.activeElement?.id).toBe('last');

    action.destroy();
    expect(document.activeElement).toBe(opener);
  });

  // Close comes first in a form's title bar. A name typed at once went to it,
  // and its first space closed the form.
  it('opens a form on its first box and a question on its first button', async () => {
    const { dialog } = setup('<button id="close">×</button><input id="name"><button id="save">Save</button>');
    const form = modalFocus(dialog);
    await tick();
    expect(document.activeElement?.id).toBe('name');
    form.destroy();
    dialog.innerHTML = '<button id="cancel">Cancel</button><button id="delete">Delete</button>';
    modalFocus(dialog);
    await tick();
    expect(document.activeElement?.id).toBe('cancel');
  });

  it('holds focus on the dialog when it has no enabled control', async () => {
    const { dialog } = setup('<button disabled>Saving…</button>');
    modalFocus(dialog);
    await tick();
    expect(document.activeElement).toBe(dialog);
    tab(dialog);
    expect(document.activeElement).toBe(dialog);
  });

  it('calls onEscape, and the latest one after an update', async () => {
    const { dialog } = setup('<button>Cancel</button>');
    const first = vi.fn();
    const second = vi.fn();
    const action = modalFocus(dialog, { onEscape: first });
    action.update({ onEscape: second });
    dialog.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    expect(first).not.toHaveBeenCalled();
    expect(second).toHaveBeenCalledOnce();
  });

  it('restores focus to an SVG opener, such as a diagram node', async () => {
    document.body.innerHTML = '<svg><text id="node" tabindex="0">Cause</text></svg><div id="dialog" tabindex="-1"><button>OK</button></div>';
    const node = document.getElementById('node') as unknown as SVGElement;
    node.focus();
    const action = modalFocus(document.getElementById('dialog') as HTMLElement);
    await tick();
    action.destroy();
    expect(document.activeElement).toBe(node);
  });

  it('does not move focus to an opener that is gone or disabled', async () => {
    const { opener, dialog } = setup('<button id="inside">OK</button>');
    const action = modalFocus(dialog);
    await tick();
    opener.disabled = true;
    action.destroy();
    expect(document.activeElement).not.toBe(opener);
  });

  // macOS WebKit leaves buttons out of the Tab order, so Tab from the last
  // text box went past them and out of the dialog.
  it('moves through every control itself, buttons included, and selects the text of the next box', () => {
    const { dialog } = setup('<input id="name"><button id="save">Save</button><input id="note" value="old">');
    modalFocus(dialog);
    const name = document.getElementById('name') as HTMLInputElement;
    name.focus();
    tab(name);
    expect(document.activeElement?.id).toBe('save');
    tab(document.activeElement as HTMLElement);
    const note = document.getElementById('note') as HTMLInputElement;
    expect(document.activeElement).toBe(note);
    expect([note.selectionStart, note.selectionEnd]).toEqual([0, 3]);
  });

  // Tab also goes from month to day to year inside a date box.
  it('leaves Tab in a date box to the browser only while a text box follows', () => {
    const { dialog } = setup('<input id="start" type="date"><input id="note"><input id="end" type="date"><button id="save">Save</button>');
    modalFocus(dialog);
    const press = (id: string) => {
      const box = document.getElementById(id) as HTMLElement;
      box.focus();
      const event = new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true });
      box.dispatchEvent(event);
      return [event.defaultPrevented, document.activeElement?.id];
    };
    expect(press('start')).toEqual([false, 'start']);
    expect(press('end')).toEqual([true, 'save']);
  });

  it('passes over a control that cannot take focus', () => {
    const { dialog } = setup('<input id="name"><fieldset disabled><input id="locked"></fieldset><button id="save">Save</button>');
    modalFocus(dialog);
    const name = document.getElementById('name') as HTMLInputElement;
    name.focus();
    tab(name);
    expect(document.activeElement?.id).toBe('save');
  });

  // A control disabled while it has the focus, as during a save, leaves the
  // focus on the page. Tab and Escape then did nothing.
  it('still answers Tab and Escape after the focus was lost', () => {
    const { dialog } = setup('<input id="name"><button id="save">Save</button>');
    const onEscape = vi.fn();
    const action = modalFocus(dialog, { onEscape });
    (document.activeElement as HTMLElement).blur();
    tab(document.body);
    expect(document.activeElement?.id).toBe('name');
    (document.activeElement as HTMLElement).blur();
    const escape = () => document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    escape();
    expect(onEscape).toHaveBeenCalledOnce();
    action.destroy();
    escape();
    expect(onEscape).toHaveBeenCalledOnce();
  });

  it('leaves the keys to the dialog opened last', () => {
    const { dialog } = setup('<input id="name">');
    document.body.insertAdjacentHTML('beforeend', '<div id="prompt" tabindex="-1"><button id="stay">Stay</button></div>');
    const under = vi.fn();
    const over = vi.fn();
    modalFocus(dialog, { onEscape: under });
    const prompt = modalFocus(document.getElementById('prompt') as HTMLElement, { onEscape: over });
    const escape = () => document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    escape();
    tab(document.body);
    expect(document.activeElement?.id).toBe('stay');
    expect([under.mock.calls.length, over.mock.calls.length]).toEqual([0, 1]);
    prompt.destroy();
    escape();
    expect(under).toHaveBeenCalledOnce();
  });
});
