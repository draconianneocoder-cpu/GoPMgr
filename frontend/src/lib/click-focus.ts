// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { textBoxes } from './modal-focus';

// focusClickedBox moves the focus to a clicked text box before the browser
// does. While macOS offers a correction, WebKit answers a click on another box
// by making the correction and putting the cursor back, so what was typed next
// went into the box just left. Focus moved by a script drops the offer.
// Use it as a capturing pointerdown listener on the document.
export function focusClickedBox(event: Event) {
  const box = event.target instanceof Element ? event.target.closest<HTMLElement>(textBoxes) : null;
  const active = document.activeElement;
  if (box && box !== active && active?.matches(textBoxes)) box.focus({ preventScroll: true });
}
