// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { textBoxes } from './modal-focus';

// keepTypedText turns automatic correction and capitalization off in the text
// box that gets the focus, unless the box sets its own.
//
// While macOS shows a correction, a click on another box lets WebKit apply it
// and put the cursor back, so the next text lands in the first box. Handling
// the click does not prevent that; not offering the correction does.
export function keepTypedText(event: Event) {
  const box = event.target;
  if (!(box instanceof Element) || !box.matches(textBoxes)) return;
  if (!box.hasAttribute('autocorrect')) box.setAttribute('autocorrect', 'off');
  if (!box.hasAttribute('autocapitalize')) box.setAttribute('autocapitalize', 'none');
}
