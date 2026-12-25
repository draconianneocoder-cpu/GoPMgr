// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, describe, expect, it } from 'vitest';

import { focusClickedBox } from './click-focus';

// jsdom does not move the focus for a pointer event, so any move is ours.
describe('focusClickedBox', () => {
  afterEach(() => {
    document.removeEventListener('pointerdown', focusClickedBox, true);
    document.body.innerHTML = '';
  });

  function press(from: string, on: string) {
    document.body.innerHTML =
      '<input id="role"><textarea id="notes"></textarea><input id="off" disabled><input id="done" type="checkbox"><button id="save"><b id="word">Save</b></button>';
    document.addEventListener('pointerdown', focusClickedBox, true);
    document.getElementById(from)?.focus();
    document.getElementById(on)?.dispatchEvent(new Event('pointerdown', { bubbles: true, cancelable: true }));
    return document.activeElement?.id;
  }

  it('moves the focus from one text box to the clicked one before the browser does', () => {
    expect(press('role', 'notes')).toBe('notes');
    expect(press('notes', 'role')).toBe('role');
  });

  it('leaves every other click to the browser', () => {
    expect(press('role', 'word')).toBe('role');
    expect(press('role', 'done')).toBe('role');
    expect(press('role', 'off')).toBe('role');
    expect(press('save', 'role')).toBe('save');
  });
});
