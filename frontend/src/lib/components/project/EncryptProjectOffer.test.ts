// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, within } from '@testing-library/svelte';

import EncryptProjectOffer from './EncryptProjectOffer.svelte';
import { holdPage, requestNavigation, session } from '../../session.svelte';
import { getToasts } from '../../toast.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

// A fake of the recovery-code backend whose status follows the calls made,
// so the gate's checks see what the real backend would report.
function codesBackend(initial: { unused: number; legacy: boolean }) {
  const state = { ...initial, accepted: false };
  return {
    RecoveryCodeStatus: vi.fn(async () => ({
      unused: state.unused,
      total: 8,
      legacy: state.legacy,
      encryption_ready: !state.legacy && (state.unused > 0 || state.accepted),
    })),
    PrepareRecoveryCodes: vi.fn(async () => ['AAAAAAAA-BBBBBBBB']),
    ConfirmRecoveryCodes: vi.fn(async () => {
      state.unused = 8;
      state.legacy = false;
    }),
    DiscardRecoveryCodes: vi.fn(async () => undefined),
    AcceptEncryptionWithoutRecoveryCodes: vi.fn(async () => {
      state.accepted = true;
    }),
  };
}

const PATH = '/tmp/gopmgr/plan.gopmgr';
const COPY = `${PATH}.pre-encryption.bak`;

let app: Record<string, ReturnType<typeof vi.fn>>;

beforeEach(() => {
  session.view = 'project_picker';
});

afterEach(() => {
  cleanup();
  session.project = null;
  session.projectPath = null;
  session.view = 'login';
});

function offer(backend: ReturnType<typeof codesBackend>, extra: Record<string, ReturnType<typeof vi.fn>> = {}) {
  app = {
    ...backend,
    EncryptProjectAtRest: vi.fn(async () => COPY),
    OpenProject: vi.fn(async () => ({ id: 'p1', name: 'Plan' })),
    ...extra,
  };
  desktopApiMock.current = app;
  const onclose = vi.fn();
  return { ...render(EncryptProjectOffer, { props: { path: PATH, name: 'Plan', onclose } }), onclose };
}

const encrypt = (ui: ReturnType<typeof offer>) => fireEvent.click(ui.getByRole('button', { name: 'Encrypt and open' }));

describe('encrypting a project to open it', () => {
  it('can be tried again when something else held the page just then', async () => {
    const ui = offer(codesBackend({ unused: 8, legacy: false }));
    let release!: () => void;
    const held = holdPage(() => new Promise<void>((resolve) => { release = resolve; }));
    await encrypt(ui);
    await vi.waitFor(() => expect(app.RecoveryCodeStatus).toHaveBeenCalled());
    await new Promise((resolve) => setTimeout(resolve));
    expect(app.EncryptProjectAtRest).not.toHaveBeenCalled();
    release();
    await held;
    await encrypt(ui);
    await vi.waitFor(() => expect(session.view).toBe('dashboard'));
  });

  it('encrypts and opens it for a user with working codes, and says where the unencrypted copy is', async () => {
    const ui = offer(codesBackend({ unused: 8, legacy: false }));
    await encrypt(ui);
    await vi.waitFor(() => expect(session.view).toBe('dashboard'));
    expect(app.EncryptProjectAtRest).toHaveBeenCalledExactlyOnceWith(PATH);
    expect(app.OpenProject).toHaveBeenCalledExactlyOnceWith(PATH);
    expect(session.project?.id).toBe('p1');
    expect(session.projectPath).toBe(PATH);
    expect(getToasts().at(-1)?.message).toContain(COPY);
  });

  it('lets nothing else start while it encrypts', async () => {
    let finish!: (path: string) => void;
    const ui = offer(codesBackend({ unused: 8, legacy: false }), {
      EncryptProjectAtRest: vi.fn(() => new Promise((resolve) => { finish = resolve; })),
    });
    await encrypt(ui);
    await vi.waitFor(() => expect(app.EncryptProjectAtRest).toHaveBeenCalled());
    requestNavigation('app_settings');
    expect(session.view).toBe('project_picker');
    finish(COPY);
    await vi.waitFor(() => expect(session.view).toBe('dashboard'));
  });

  it('keeps the offer when encrypting fails', async () => {
    const ui = offer(codesBackend({ unused: 8, legacy: false }), {
      EncryptProjectAtRest: vi.fn(async () => { throw new Error('disk full'); }),
    });
    await encrypt(ui);
    expect(await ui.findByRole('alert')).toHaveTextContent('disk full');
    expect(app.OpenProject).not.toHaveBeenCalled();
    expect(session.view).toBe('project_picker');
    expect(ui.getByRole('button', { name: 'Encrypt and open' })).toBeEnabled();
  });

  it('when the encrypted project does not open, says so and where its copy is, and does not encrypt again', async () => {
    const ui = offer(codesBackend({ unused: 8, legacy: false }), {
      OpenProject: vi.fn(async () => { throw new Error('audit verification failed'); }),
    });
    await encrypt(ui);
    expect(await ui.findByRole('alert')).toHaveTextContent(/did not open: audit verification failed/);
    expect(ui.getByTestId('encryption-backup-notice')).toHaveTextContent(COPY);
    expect(ui.queryByRole('button', { name: 'Encrypt and open' })).toBeNull();
    expect(session.project).toBeNull();
    expect(session.view).toBe('project_picker');
  });

  it('with legacy codes, guides through new codes and then encrypts, never offering to skip', async () => {
    const ui = offer(codesBackend({ unused: 8, legacy: true }));
    await encrypt(ui);
    const gate = await ui.findByRole('region', { name: /save a way back in/i });
    expect(gate).toHaveTextContent(/from an older version of GoPMgr/);
    expect(within(gate).queryByRole('button', { name: 'Continue without recovery codes' })).toBeNull();
    expect(app.EncryptProjectAtRest).not.toHaveBeenCalled();

    await fireEvent.click(ui.getByRole('button', { name: 'Create new recovery codes' }));
    await fireEvent.input(ui.getByLabelText('Current password'), { target: { value: 'current-password' } });
    await fireEvent.click(ui.getByRole('button', { name: 'Create codes' }));
    await ui.findByText('AAAAAAAA-BBBBBBBB');
    await fireEvent.click(ui.getByLabelText('I have saved these codes somewhere safe.'));
    await fireEvent.click(ui.getByRole('button', { name: 'Use the new codes' }));
    await vi.waitFor(() => expect(session.view).toBe('dashboard'));
    expect(app.EncryptProjectAtRest).toHaveBeenCalledOnce();
  });

  it('with no codes, encrypts after the user accepts going without them', async () => {
    const ui = offer(codesBackend({ unused: 0, legacy: false }));
    await encrypt(ui);
    const gate = await ui.findByRole('region', { name: /save a way back in/i });
    const skip = within(gate).getByRole('button', { name: 'Continue without recovery codes' });
    expect(skip).toBeDisabled();
    await fireEvent.click(within(gate).getByLabelText(/projects I create or encrypt until I sign out/));
    await fireEvent.click(skip);
    await vi.waitFor(() => expect(session.view).toBe('dashboard'));
    expect(app.AcceptEncryptionWithoutRecoveryCodes).toHaveBeenCalledOnce();
    expect(app.EncryptProjectAtRest).toHaveBeenCalledOnce();
  });

  it('does not encrypt when the guided step is cancelled', async () => {
    const ui = offer(codesBackend({ unused: 0, legacy: false }));
    await encrypt(ui);
    await fireEvent.click(within(await ui.findByRole('region', { name: /save a way back in/i })).getByRole('button', { name: 'Cancel' }));
    expect(ui.queryByRole('region', { name: /save a way back in/i })).toBeNull();
    expect(ui.getByRole('button', { name: 'Encrypt and open' })).toBeEnabled();
    expect(app.EncryptProjectAtRest).not.toHaveBeenCalled();
  });

  it('shows the guided step, not the raw error, when the backend refuses after a stale check', async () => {
    const backend = codesBackend({ unused: 0, legacy: false });
    backend.RecoveryCodeStatus.mockResolvedValueOnce({ unused: 8, total: 8, legacy: false, encryption_ready: true });
    const refusal = 'Save recovery codes before creating or encrypting a project.';
    const ui = offer(backend, { EncryptProjectAtRest: vi.fn().mockRejectedValueOnce(new Error(refusal)) });
    await encrypt(ui);
    expect(await ui.findByRole('region', { name: /save a way back in/i })).toBeInTheDocument();
    expect(ui.queryByText(refusal)).toBeNull();
  });

  it('does not encrypt when the page closed during the check for recovery codes', async () => {
    const backend = codesBackend({ unused: 8, legacy: false });
    let answer!: (status: unknown) => void;
    backend.RecoveryCodeStatus.mockImplementation(() => new Promise((resolve) => { answer = resolve as typeof answer; }));
    const ui = offer(backend);
    await encrypt(ui);
    ui.unmount();
    answer({ unused: 8, total: 8, legacy: false, encryption_ready: true });
    await new Promise((resolve) => setTimeout(resolve));
    expect(app.EncryptProjectAtRest).not.toHaveBeenCalled();
  });
});
