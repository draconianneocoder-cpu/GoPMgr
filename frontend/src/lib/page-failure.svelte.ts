// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// pageFailure holds an error that nothing handled while the open page was
// drawn or used. The page then keeps what it showed before and says nothing.
//
// The page is not put in a <svelte:boundary>: that removes the page before it
// reports the error, and the user's unsaved text with it. Left alone, the page
// still holds the text and can save it.
class PageFailure {
  detail = $state('');
  /** Counts reopenings; App loads the page again when it changes. */
  reopened = $state(0);

  report(error: unknown) {
    const message = error instanceof Error ? error.message : String(error);
    this.detail ||= message.split('\n')[0] || 'Error';
  }

  clear() {
    this.detail = '';
  }
}

export const pageFailure = new PageFailure();

// isDrawingError reports whether Svelte itself raised the error. Drawing can
// also run inside an awaited tick(), whose promise it then rejects. Svelte
// writes the address of the explanation on a line of its own.
export function isDrawingError(error: unknown): boolean {
  return error instanceof Error && error.message.split('\n').some((line) => line.startsWith('https://svelte.dev/e/'));
}
