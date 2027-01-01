// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { session } from './session.svelte';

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

// pageExit names the page to go to instead of one that does not work, or null
// when the user is already there.
export function pageExit(): 'login' | 'dashboard' | 'portfolio' | null {
  if (!session.user) return session.view === 'login' ? null : 'login';
  if (session.project && session.view !== 'dashboard') return 'dashboard';
  return session.view === 'portfolio' ? null : 'portfolio';
}

// isDrawingError reports whether Svelte itself raised the error. Drawing can
// also run inside an awaited tick(), whose promise it then rejects. Svelte
// writes the address of the explanation on a line of its own.
export function isDrawingError(error: unknown): boolean {
  return error instanceof Error && error.message.split('\n').some((line) => line.startsWith('https://svelte.dev/e/'));
}
