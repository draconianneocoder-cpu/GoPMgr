// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { tick } from 'svelte';

// modalFocus gives a modal dialog its keyboard behaviour: focus moves into the
// dialog when it opens, Tab and Shift+Tab go through its controls and stay
// inside it, and focus returns to the control that opened it when it closes.
// `aria-modal` alone does none of this, so without it keyboard users keep
// typing into the page the dialog hides.
//
// Tab is moved here and not left to the browser: macOS WebKit leaves buttons
// out of the Tab order, so Tab from the last text box left the dialog.
//
// Use it on the dialog element of a dialog rendered with {#if}: the action's
// mount and destroy are the dialog's open and close. The element should
// carry tabindex="-1" so it can hold focus when it has no enabled control.
// onEscape, when given, is called for Escape.
export interface ModalFocusOptions {
  onEscape?: () => void;
}

// The open dialogs, the newest last. Only the newest gets the keys.
const openDialogs: HTMLElement[] = [];

const focusableSelector =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

const dateBoxes = 'input:is([type="date"], [type="time"], [type="datetime-local"], [type="month"], [type="week"])';
export const textBoxes =
  'textarea, input:not([type="checkbox"], [type="radio"], [type="button"], [type="submit"], [type="file"], [type="range"], [type="color"])';

export function modalFocus(node: HTMLElement, options: ModalFocusOptions = {}) {
  let current = options;
  // Diagram nodes are focusable SVG elements, so either kind can open one.
  const active = document.activeElement;
  const previouslyFocused = active instanceof HTMLElement || active instanceof SVGElement ? active : null;

  const focusable = () => Array.from(node.querySelectorAll<HTMLElement>(focusableSelector));

  // Focuses the control step places after index, going round, and passes over
  // one that is hidden or in a disabled group, which does not take the focus.
  function focusNext(index: number, step: 1 | -1): HTMLElement {
    const controls = focusable();
    for (let tried = 0; tried < controls.length; tried++) {
      index = (index + step + controls.length) % controls.length;
      controls[index].focus();
      if (document.activeElement === controls[index]) return controls[index];
    }
    node.focus();
    return node;
  }

  let open = true;
  openDialogs.push(node);
  void tick().then(() => {
    if (!open || node.contains(document.activeElement)) return;
    // A form opens on its first box, not on the Close button before it.
    const box = focusable().findIndex((control) => control.matches('input, select, textarea'));
    focusNext(Math.max(box, 0) - 1, 1);
  });

  // Listens on the document, because a control that is disabled while it has
  // the focus, as during a save, leaves the focus outside the dialog.
  function onKeydown(event: KeyboardEvent) {
    if (event.defaultPrevented || openDialogs.at(-1) !== node) return;
    if (event.key === 'Escape' && current.onEscape) {
      event.preventDefault();
      current.onEscape();
      return;
    }
    if (event.key !== 'Tab') return;
    const controls = focusable();
    const step = event.shiftKey ? -1 : 1;
    let index = controls.findIndex((control) => control === document.activeElement);
    // In a date box Tab goes from month to day to year. The browser does that,
    // and stays in the dialog while a text box follows.
    const ahead = event.shiftKey ? controls.slice(0, Math.max(index, 0)) : controls.slice(index + 1);
    if (index !== -1 && controls[index].matches(dateBoxes) && ahead.some((control) => control.matches(textBoxes))) return;
    event.preventDefault();
    if (index === -1 && event.shiftKey) index = 0;
    const control = focusNext(index, step);
    // As the browser does when Tab reaches a text box.
    if (control instanceof HTMLInputElement) control.select();
  }
  document.addEventListener('keydown', onKeydown);

  return {
    update(next: ModalFocusOptions = {}) {
      current = next;
    },
    destroy() {
      open = false;
      document.removeEventListener('keydown', onKeydown);
      openDialogs.splice(openDialogs.indexOf(node), 1);
      if (previouslyFocused?.isConnected && !previouslyFocused.matches(':disabled, [inert]')) {
        previouslyFocused.focus();
      }
    },
  };
}
