// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { expect } from 'vitest';

// macOS corrects and capitalizes plain text when the cursor leaves a field.
// jsdom cannot show that; these attributes are what turns it off in WebKit.
export function expectExactText(...inputs: HTMLElement[]) {
  for (const input of inputs) {
    expect(input.getAttribute('autocapitalize')).toBe('none');
    expect(input.getAttribute('autocorrect')).toBe('off');
    expect(input.getAttribute('spellcheck')).toBe('false');
  }
}
