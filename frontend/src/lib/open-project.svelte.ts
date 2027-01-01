// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { desktopApi } from './desktop-api';
import { leaveProject, session } from './session.svelte';

// db.ErrProjectRequiresEncryptionMigration, pinned by
// TestOpenProjectPlaintextRequiresMigration.
const UNENCRYPTED_TEXT = 'project requires encryption migration';

// The project that is being opened, for the page to mark it.
export const opening = $state<{ path: string }>({ path: '' });

// openProject opens the project at path and goes to its dashboard. The page is
// held meanwhile: the backend has one project open, and a second click or
// another view could leave the session naming a different one. refused gets
// the reason when it does not open, and whether that is because the project
// is not encrypted (EncryptProjectOffer can then open it).
export function openProject(path: string, refused: (reason: string, unencrypted: boolean) => void): void {
  leaveProject('dashboard', async () => {
    opening.path = path;
    try {
      session.project = await desktopApi.OpenProject(path);
      session.projectPath = path;
      return true;
    } catch (err) {
      const reason = err instanceof Error ? err.message : String(err);
      refused(reason, reason.includes(UNENCRYPTED_TEXT));
      return false;
    } finally {
      opening.path = '';
    }
  });
}
