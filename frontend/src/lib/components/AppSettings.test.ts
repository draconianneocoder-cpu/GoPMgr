// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, waitFor, within } from '@testing-library/svelte';
import { tick } from 'svelte';

import AppSettings from './AppSettings.svelte';
import { THEME_STORAGE_KEY } from '../theme';
import { session } from '../session.svelte';
import { autosave } from '../autosave.svelte';
import {
  cancelNavigation,
  navigation,
  requestNavigation,
  saveAndContinueNavigation,
  session as navSession,
} from '../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

const appInfo = {
  version: '1.1.0',
  username: 'tester',
  data_location: '/tmp/gopmgr',
  logs_dir: '/tmp/gopmgr/logs',
  fonts: [],
  settings: {
    default_font: '',
    default_theme: '',
    app_theme: 'dark',
    auto_save_seconds: 60,
    auto_check_updates: false,
  },
};

const upToDateStatus = {
  configured: true,
  current: '1.1.0',
  update_available: false,
  channel: 'stable',
  platform: 'darwin',
};

let app: Record<string, ReturnType<typeof vi.fn>>;

beforeEach(() => {
  app = {
    GetAppInfo: vi.fn(async () => appInfo),
    GetImportLimits: vi.fn(async () => ({
      task_limit: 100_000, assignment_limit: 200_000, resource_limit: 100_000, link_limit: 400_000,
      source: 'default', set_at: '', default_task_limit: 100_000, min_task_limit: 50_000, max_task_limit: 2_500_000, step: 50_000,
      measurement_supported: true, measurement: null,
    })),
    HasAnyAdmin: vi.fn(async () => true),
    RecoveryCodeStatus: vi.fn(async () => ({ unused: 8, total: 8, legacy: false })),
    SaveAppSettings: vi.fn(async () => undefined),
    CheckLatestVersion: vi.fn(async () => upToDateStatus),
  };
  desktopApiMock.current = app;
  window.localStorage.clear();
  document.documentElement.dataset.theme = 'dark';
  session.updateStatus = null;
});

afterEach(() => {
  session.user = null;
  window.localStorage.clear();
  document.documentElement.dataset.theme = 'dark';
  session.updateStatus = null;
});

describe('account settings', () => {
  // App.svelte takes a new account object for another sign-in.
  it('keeps the same sign-in when the user becomes the administrator', async () => {
    app.HasAnyAdmin = vi.fn(async () => false);
    app.BecomeAdmin = vi.fn(async () => undefined);
    session.user = { username: 'tester', is_admin: false } as Account;
    const signedIn = session.user;
    const utils = render(AppSettings);
    await fireEvent.click(await utils.findByRole('button', { name: 'Become administrator' }));
    await waitFor(() => expect(session.user?.is_admin).toBe(true));
    expect(session.user).toBe(signedIn);
  });

  it('lists every administrator access to your data', async () => {
    app.MyDataAccessHistory = vi.fn(async () => [
      { id: 3, occurred_at: '2026-10-02T10:00:00Z', actor: 'alice', username: 'bob', action: 'admin_access', detail: 'Ticket 3' },
    ]);
    const { findByRole } = render(AppSettings);
    const history = await findByRole('group', { name: 'Administrator access to your data' });
    await waitFor(() => expect(history.textContent).toContain('Reason: Ticket 3'));
  });
});

describe('application appearance settings', () => {
  it('previews a selected appearance immediately', async () => {
    const { findByRole } = render(AppSettings);
    const lightChoice = await findByRole('radio', { name: /light fieldbook/i });

    await fireEvent.click(lightChoice);

    expect(document.documentElement.dataset.theme).toBe('light');
  });

  it('remembers the appearance only after save succeeds', async () => {
    const { findByRole, getByRole } = render(AppSettings);
    await fireEvent.click(await findByRole('radio', { name: /light fieldbook/i }));
    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBeNull();

    await fireEvent.click(getByRole('button', { name: /save settings/i }));

    await waitFor(() => expect(app.SaveAppSettings).toHaveBeenCalled());
    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe('light');
  });

  it('restores the committed appearance when an unsaved preview is closed', async () => {
    const { findByRole, unmount } = render(AppSettings);
    await fireEvent.click(await findByRole('radio', { name: /light fieldbook/i }));

    unmount();

    expect(document.documentElement.dataset.theme).toBe('dark');
  });
});

describe('default document font', () => {
  const font = (name: string, description: string) => ({
    name,
    category: 'sans',
    description,
    license: 'OFL-1.1',
    origin: 'bundled',
    styles: ['Regular', 'Bold'],
  });

  beforeEach(() => {
    app.GetAppInfo = vi.fn(async () => ({
      ...appInfo,
      fonts: [
        font('IBM Plex Sans', 'Latin, Greek, and Cyrillic.'),
        font('IBM Plex Sans JP', 'Japanese, with Latin.'),
        font('My Font', ''),
      ],
    }));
  });

  it('describes the selected font to sighted and screen-reader users', async () => {
    const { findByRole } = render(AppSettings);
    const picker = await findByRole('combobox', { name: /default document font/i });

    // An empty choice is IBM Plex Sans, so its description shows first.
    expect(picker).toHaveAccessibleDescription('Latin, Greek, and Cyrillic.');

    await fireEvent.change(picker, { target: { value: 'IBM Plex Sans JP' } });
    expect(picker).toHaveAccessibleDescription('Japanese, with Latin.');

    await fireEvent.change(picker, { target: { value: 'My Font' } });
    expect(picker).not.toHaveAttribute('aria-describedby');
    expect(document.getElementById('app-default-font-description')).toBeNull();
  });

  // Importing Roboto-Regular.ttf gives a second font named Roboto. That once
  // kept the whole page from showing.
  it('opens when an imported font has the name of a supplied one', async () => {
    app.GetAppInfo = vi.fn(async () => ({
      ...appInfo,
      fonts: [font('Roboto', 'Supplied.'), { ...font('Roboto', 'User-imported font'), origin: 'user' }],
    }));
    const { findByRole } = render(AppSettings);
    const picker = await findByRole('combobox', { name: /default document font/i });
    expect(within(picker).getAllByRole('option', { name: 'Roboto' })).toHaveLength(2);
  });

  it('saves the chosen font', async () => {
    const { findByRole, getByRole } = render(AppSettings);
    const picker = await findByRole('combobox', { name: /default document font/i });
    await fireEvent.change(picker, { target: { value: 'IBM Plex Sans JP' } });

    await fireEvent.click(getByRole('button', { name: /save settings/i }));

    await waitFor(() =>
      expect(app.SaveAppSettings).toHaveBeenCalledWith(expect.objectContaining({ default_font: 'IBM Plex Sans JP' })),
    );
  });
});

describe('automatic update checking and installation', () => {
  it('saves the auto-check-updates preference', async () => {
    const { findByRole, getByRole } = render(AppSettings);
    const toggle = await findByRole('checkbox', { name: /automatically check for updates on launch/i });
    expect(toggle).not.toBeChecked();

    await fireEvent.click(toggle);
    await fireEvent.click(getByRole('button', { name: /save settings/i }));

    await waitFor(() =>
      expect(app.SaveAppSettings).toHaveBeenCalledWith(
        expect.objectContaining({ auto_check_updates: true }),
      ),
    );
  });

  it('shows no download button when the build is already current', async () => {
    const { findByRole, queryByRole } = render(AppSettings);
    await fireEvent.click(await findByRole('button', { name: 'Check for updates' }));

    await waitFor(() => expect(app.CheckLatestVersion).toHaveBeenCalled());
    expect(queryByRole('button', { name: /download & open installer/i })).not.toBeInTheDocument();
  });

  it('downloads, verifies, and opens the installer on macOS with no quit step', async () => {
    app.CheckLatestVersion = vi.fn(async () => ({
      configured: true,
      current: '1.1.0',
      latest: '1.2.0',
      update_available: true,
      channel: 'stable',
      sha256: 'a'.repeat(64),
      platform: 'darwin',
    }));
    app.DownloadAndInstallUpdate = vi.fn(async () => '/Users/tester/Library/GoPMgr/updates/GoPMgr-1.2.0.dmg');

    const { findByRole, findByText, queryByRole } = render(AppSettings);
    await fireEvent.click(await findByRole('button', { name: 'Check for updates' }));
    const installButton = await findByRole('button', { name: /download & open installer/i });

    await fireEvent.click(installButton);

    await waitFor(() => expect(app.DownloadAndInstallUpdate).toHaveBeenCalledTimes(1));
    expect(await findByText(/drag gopmgr to applications/i)).toBeInTheDocument();
    expect(queryByRole('button', { name: /close & install/i })).not.toBeInTheDocument();
  });

  it('asks for confirmation before quitting to finish a Windows install', async () => {
    app.CheckLatestVersion = vi.fn(async () => ({
      configured: true,
      current: '1.1.0',
      latest: '1.2.0',
      update_available: true,
      channel: 'stable',
      sha256: 'a'.repeat(64),
      platform: 'windows',
    }));
    app.DownloadAndInstallUpdate = vi.fn(async () => 'C:\\Users\\tester\\AppData\\GoPMgr\\updates\\GoPMgr-1.2.0.exe');
    app.QuitToInstallUpdate = vi.fn(async () => undefined);

    const { findByRole } = render(AppSettings);
    await fireEvent.click(await findByRole('button', { name: 'Check for updates' }));
    await fireEvent.click(await findByRole('button', { name: /download & open installer/i }));

    const quitButton = await findByRole('button', { name: /close & install/i });
    expect(app.QuitToInstallUpdate).not.toHaveBeenCalled();

    await fireEvent.click(quitButton);
    await waitFor(() => expect(app.QuitToInstallUpdate).toHaveBeenCalledTimes(1));
  });

  it('shows a clear error and no quit prompt when the download fails verification', async () => {
    app.CheckLatestVersion = vi.fn(async () => ({
      configured: true,
      current: '1.1.0',
      latest: '1.2.0',
      update_available: true,
      channel: 'stable',
      sha256: 'a'.repeat(64),
      platform: 'windows',
    }));
    app.DownloadAndInstallUpdate = vi.fn(async () => {
      throw new Error('update: downloaded artifact checksum mismatch: got b, want a');
    });

    const { findByRole, findByText, queryByRole } = render(AppSettings);
    await fireEvent.click(await findByRole('button', { name: 'Check for updates' }));
    await fireEvent.click(await findByRole('button', { name: /download & open installer/i }));

    expect(await findByText(/checksum mismatch/i)).toBeInTheDocument();
    expect(queryByRole('button', { name: /close & install/i })).not.toBeInTheDocument();
  });

  it('pre-populates from a prior automatic check without re-checking', async () => {
    session.updateStatus = {
      configured: true,
      current: '1.1.0',
      latest: '1.2.0',
      update_available: true,
      channel: 'stable',
      sha256: 'a'.repeat(64),
      platform: 'darwin',
    };

    const { findByText } = render(AppSettings);

    expect(await findByText('Update available: 1.2.0')).toBeInTheDocument();
    expect(app.CheckLatestVersion).not.toHaveBeenCalled();
  });

  // A build this Mac is too old to open is withheld by the backend; Settings
  // must say why rather than call the running build current.
  it('names the macOS a withheld update needs and offers no download', async () => {
    session.updateStatus = {
      configured: true,
      current: '1.1.0',
      latest: '1.2.0',
      update_available: false,
      requires_os: '27.0.0',
      running_os: '26.4',
      channel: 'stable',
      platform: 'darwin',
    };

    const { findByText, queryByText, queryByRole } = render(AppSettings);

    expect(await findByText('GoPMgr 1.2.0 needs macOS 27.0.0 or later. This Mac runs macOS 26.4.')).toBeInTheDocument();
    expect(queryByText('This build is current.')).not.toBeInTheDocument();
    expect(queryByRole('button', { name: /download/i })).not.toBeInTheDocument();
  });
});

describe('account section', () => {
  it('submits a password change without saving app settings', async () => {
    app.ChangePassword = vi.fn(async () => undefined);
    const utils = render(AppSettings);
    const current = await utils.findByLabelText('Current password');

    await fireEvent.input(current, { target: { value: 'original-password' } });
    await fireEvent.input(utils.getByLabelText('New password'), { target: { value: 'replacement-password' } });
    await fireEvent.input(utils.getByLabelText('Confirm new password'), { target: { value: 'replacement-password' } });
    // false means the submit's default action (a page reload in the
    // desktop webview) was prevented.
    expect(await fireEvent.submit(current.closest('form')!)).toBe(false);

    await waitFor(() => expect(app.ChangePassword).toHaveBeenCalledWith('original-password', 'replacement-password'));
    expect(app.SaveAppSettings).not.toHaveBeenCalled();
  });
});


// Owner decision 2026-11-24 ("All five forms"): unsaved settings ask
// before they are discarded by leaving the view.
describe('AppSettings unsaved changes', () => {
  afterEach(() => {
    autosave.discardAll();
    cancelNavigation();
    navigation.saving = false;
    navigation.error = '';
  });

  it.each([
    { label: 'save', button: 'Save settings', operation: 'SaveAppSettings', fail: false },
    { label: 'failed save', button: 'Save settings', operation: 'SaveAppSettings', fail: true },
    { label: 'reset', button: 'Reset defaults', operation: 'ResetAppSettings', fail: false },
  ])('protects editable preferences during a pending $label', async ({ button, operation, fail }) => {
    const pending = Promise.withResolvers<typeof appInfo.settings>();
    app.MyDataAccessHistory = vi.fn(async () => []);
    app.ResetAppSettings = vi.fn(async () => appInfo.settings);
    app[operation] = vi.fn(() => pending.promise);
    const ui = render(AppSettings);
    const reportTheme = await ui.findByRole('combobox', { name: /default report\/PDF theme/i });
    await fireEvent.change(reportTheme, { target: { value: 'classic' } });

    const preferences = [
      ...ui.getAllByRole('radio'),
      ui.getByRole('checkbox', { name: /auto-save open editors/i }),
      ui.getByRole('combobox', { name: /auto-save interval/i }),
      ui.getByRole('combobox', { name: /default document font/i }),
      reportTheme,
      ui.getByRole('checkbox', { name: /automatically check for updates on launch/i }),
    ];
    for (const control of preferences) expect(control).toBeEnabled();

    const saveButton = ui.getByRole('button', { name: 'Save settings' });
    const resetButton = ui.getByRole('button', { name: 'Reset defaults' });
    const save = operation === 'SaveAppSettings';
    ui.getByRole('button', { name: button }).click();
    (save ? resetButton : saveButton).click();
    await tick();

    expect(app.ResetAppSettings).toHaveBeenCalledTimes(save ? 0 : 1);
    if (save) {
      expect(app.SaveAppSettings).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ default_theme: 'classic' }));
    }
    for (const control of preferences) expect(control).toBeDisabled();
    expect(ui.getByRole('button', { name: 'Check for updates' })).toBeEnabled();
    expect(ui.getByLabelText('Current password')).toBeEnabled();
    expect(ui.getByRole('button', { name: /change the limit/i })).toBeEnabled();

    navSession.view = 'app_settings';
    requestNavigation('dashboard');
    const guardedSave = saveAndContinueNavigation();
    expect(app.SaveAppSettings).toHaveBeenCalledTimes(save ? 1 : 0);
    await guardedSave;
    expect(navSession.view).toBe('app_settings');
    expect(navigation.pending?.view).toBe('dashboard');
    expect(navigation.error).toMatch(/settings change.*in progress/i);

    if (fail) {
      pending.reject(new Error('Preferences could not be saved'));
      expect(await ui.findByRole('alert')).toHaveTextContent('Preferences could not be saved');
      expect(autosave.hasDirty()).toBe(true);
      expect(reportTheme).toHaveValue('classic');
    } else {
      const message = operation === 'ResetAppSettings' ? 'Defaults restored.' : 'Saved.';
      pending.resolve(appInfo.settings);
      expect(await ui.findByText(message)).toBeInTheDocument();
      expect(autosave.hasDirty()).toBe(false);
    }
    for (const control of preferences) expect(control).toBeEnabled();
  });

  it.each([
    { button: 'Save settings', operation: 'SaveAppSettings' },
    { button: 'Reset defaults', operation: 'ResetAppSettings' },
  ])('ignores a late $operation response after leaving Settings', async ({ button, operation }) => {
    const pending = Promise.withResolvers<typeof appInfo.settings>();
    app[operation] = vi.fn(() => pending.promise);
    const ui = render(AppSettings);
    await fireEvent.click(await ui.findByRole('radio', { name: /light fieldbook/i }));
    await fireEvent.click(ui.getByRole('checkbox', { name: /auto-save open editors/i }));
    await fireEvent.click(ui.getByRole('button', { name: button }));
    expect(app[operation]).toHaveBeenCalledTimes(1);
    ui.unmount();
    const previousInterval = autosave.intervalSeconds;
    autosave.setInterval(67);

    pending.resolve({ ...appInfo.settings, app_theme: 'light', auto_save_seconds: 120 });
    await pending.promise;
    await tick();

    try {
      expect(document.documentElement.dataset.theme).toBe('dark');
      expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBeNull();
      expect(autosave.intervalSeconds).toBe(67);
      await autosave.saveAllNow();
      expect(app.SaveAppSettings).toHaveBeenCalledTimes(operation === 'SaveAppSettings' ? 1 : 0);
    } finally {
      autosave.setInterval(previousInterval);
    }
  });

  it('does not register a draft when loading finishes after leaving Settings', async () => {
    const pending = Promise.withResolvers<typeof appInfo>();
    app.GetAppInfo = vi.fn(() => pending.promise);
    document.documentElement.dataset.theme = 'light';
    const ui = render(AppSettings);
    expect(app.GetAppInfo).toHaveBeenCalledTimes(1);
    ui.unmount();

    pending.resolve(appInfo);
    await pending.promise;
    await tick();

    expect(document.documentElement.dataset.theme).toBe('light');
    expect(app.HasAnyAdmin).not.toHaveBeenCalled();
    await autosave.saveAllNow();
    expect(app.SaveAppSettings).not.toHaveBeenCalled();
  });

  it('does not continue guarded navigation after an earlier action leaves Settings', async () => {
    const projectClose = Promise.withResolvers<boolean>();
    const settingsSave = Promise.withResolvers<void>();
    app.SaveAppSettings = vi.fn(() => settingsSave.promise);
    const ui = render(AppSettings);
    const themeSelect = await ui.findByLabelText(/Default report\/PDF theme/i);
    navSession.view = 'app_settings';
    requestNavigation('portfolio', null, () => projectClose.promise);

    await fireEvent.change(themeSelect, { target: { value: 'classic' } });
    const openHelp = vi.fn(async () => true);
    requestNavigation('help', null, openHelp);
    const continuing = saveAndContinueNavigation();
    expect(app.SaveAppSettings).toHaveBeenCalledTimes(1);

    projectClose.resolve(true);
    await waitFor(() => expect(navSession.view).toBe('portfolio'));
    ui.unmount();

    settingsSave.resolve();
    await continuing;

    expect(navSession.view).toBe('portfolio');
    expect(openHelp).not.toHaveBeenCalled();
    expect(navigation.pending?.view).toBe('help');
    expect(navigation.saving).toBe(false);
  });

  it('asks before leaving with a changed setting, then saves it', async () => {
    const ui = render(AppSettings);
    const themeSelect = await ui.findByLabelText(/Default report\/PDF theme/i);
    navSession.view = 'app_settings';
    await fireEvent.change(themeSelect, { target: { value: 'classic' } });
    requestNavigation('dashboard');
    expect(navigation.pending?.view).toBe('dashboard');

    await saveAndContinueNavigation();
    expect(app.SaveAppSettings).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ default_theme: 'classic' }));
    expect(navSession.view).toBe('dashboard');
  });
});
