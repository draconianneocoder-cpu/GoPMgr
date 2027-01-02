// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { navigation } from './session.svelte';

// onSaveKey returns an editor's window keydown handler, which runs `save` on
// Ctrl+S or Cmd+S (REL-114). It does nothing while the app asks about unsaved
// text or holds the page: an inert page still hears window keys.
export function onSaveKey(save: () => unknown): (e: KeyboardEvent) => void {
  return (e) => {
    if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey || e.key.toLowerCase() !== 's') return;
    e.preventDefault();
    if (e.repeat || navigation.pending || navigation.leaving) return;
    void save();
  };
}
