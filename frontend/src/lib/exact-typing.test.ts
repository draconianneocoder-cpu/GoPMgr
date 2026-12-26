// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, expect, it } from 'vitest';
import { keepTypedText } from './exact-typing';

afterEach(() => {
  document.removeEventListener('focusin', keepTypedText, true);
  document.body.replaceChildren();
});

function focusFirst(html: string): HTMLElement {
  document.body.innerHTML = html;
  document.addEventListener('focusin', keepTypedText, true);
  const box = document.body.firstElementChild as HTMLElement;
  box.focus();
  return box;
}

it.each(['<input />', '<input type="search" />', '<textarea></textarea>'])(
  'turns correction and capitalization off in %s and leaves the spelling underlines',
  (html) => {
    const box = focusFirst(html);
    expect(box.getAttribute('autocorrect')).toBe('off');
    expect(box.getAttribute('autocapitalize')).toBe('none');
    expect(box.hasAttribute('spellcheck')).toBe(false);
  },
);

it('keeps a setting that the box already has', () => {
  const box = focusFirst('<input autocorrect="on" autocapitalize="words" />');
  expect(box.getAttribute('autocorrect')).toBe('on');
  expect(box.getAttribute('autocapitalize')).toBe('words');
});
