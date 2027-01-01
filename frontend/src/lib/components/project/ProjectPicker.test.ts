// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { cleanup, fireEvent, render, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

import ProjectPicker from './ProjectPicker.svelte';
import { requestNavigation, session } from '../../session.svelte';
import { getToasts } from '../../toast.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

afterEach(() => {
  cleanup();
  session.project = null;
  session.projectPath = null;
  session.view = 'login';
  vi.restoreAllMocks();
});

function deletion(overrides: Partial<ProjectDeletion>): ProjectDeletion {
  return {
    id: 'deletion_1',
    project_id: 'project_1',
    project_name: 'Bridge Retrofit',
    location: '20260922-150405-Bridge Retrofit/project.gopmgr',
    deleted_by: 'alice',
    requested_at: '2026-09-22T15:04:05Z',
    outcome: 'deleted',
    outcome_at: '2026-09-22T15:04:06Z',
    detail: '',
    audit_events: 7,
    audit_valid: true,
    audit_terminal_hash: '0123456789abcdef0123456789abcdef',
    ...overrides,
  };
}

const alpha: ProjectFile = { path: '/p/a.gopmgr', name: 'Alpha', modified: '' };
const beta: ProjectFile = { path: '/p/b.gopmgr', name: 'Beta', modified: '' };

function installApp(opts: { projects?: ProjectFile[]; deletions?: () => Promise<ProjectDeletion[]> }) {
  const app = {
    ListProjects: vi.fn(async () => opts.projects ?? []),
    ListProjectDeletions: vi.fn(opts.deletions ?? (async () => [])),
    DeleteProject: vi.fn(async () => {}),
  };
  desktopApiMock.current = app;
  return app;
}

describe('ProjectPicker deleted-projects history', () => {
  it('describes every outcome and audit state in the deletion log', async () => {
    installApp({
      deletions: async () => [
        deletion({ id: 'd1', project_name: 'Verified' }),
        deletion({ id: 'd2', project_name: 'Tampered', audit_valid: false }),
        deletion({ id: 'd3', project_name: 'Empty', project_id: '', audit_events: 0, audit_terminal_hash: '' }),
        deletion({ id: 'd4', project_name: 'Locked', outcome: 'failed', detail: 'permission denied' }),
        deletion({ id: 'd5', project_name: 'Interrupted', outcome: '', outcome_at: '' }),
        deletion({ id: 'd6', project_name: 'Pre-audit', audit_events: 0, audit_terminal_hash: '' }),
        deletion({ id: 'd7', project_name: 'Tampered early', audit_valid: false, audit_events: 0, audit_terminal_hash: '' }),
      ],
    });
    const { findByText, getByRole } = render(ProjectPicker);

    expect(await findByText('Deleted projects (7)')).toBeInTheDocument();
    const list = within(getByRole('list', { name: 'Deleted projects' }));
    const item = (name: string) => list.getByText(name).closest('li') as HTMLElement;

    expect(item('Verified')).toHaveTextContent('Deleted');
    expect(item('Verified')).toHaveTextContent('by alice');
    expect(item('Verified')).toHaveTextContent('Audit trail verified: 7 events, final hash 0123456789ab…');
    expect(item('Tampered')).toHaveTextContent('Audit trail failed verification before deletion.');
    expect(item('Empty')).toHaveTextContent('Empty file with no project data.');
    expect(item('Locked')).toHaveTextContent('Deletion failed');
    expect(item('Locked')).toHaveTextContent('permission denied. Some files may already be gone.');
    expect(item('Interrupted')).toHaveTextContent('the result was not recorded.');
    // A valid chain with no events predates the audit trail; it is not "verified".
    expect(item('Pre-audit')).toHaveTextContent('No audit trail was recorded for this project.');
    expect(item('Pre-audit')).not.toHaveTextContent('verified');
    // An invalid chain must always read as failed, whatever its count.
    expect(item('Tampered early')).toHaveTextContent('Audit trail failed verification before deletion.');
  });

  it('stays hidden while nothing has been deleted', async () => {
    const app = installApp({ projects: [{ path: '/p/a.gopmgr', name: 'Alpha', modified: '' }] });
    const { findByText, queryByText } = render(ProjectPicker);

    expect(await findByText('Alpha')).toBeInTheDocument();
    expect(app.ListProjectDeletions).toHaveBeenCalled();
    expect(queryByText(/Deleted projects/)).toBeNull();
  });

  it('reports a failed history load without hiding the project list', async () => {
    installApp({
      projects: [{ path: '/p/a.gopmgr', name: 'Alpha', modified: '' }],
      deletions: async () => {
        throw new Error('open project deletion log: locked');
      },
    });
    const { findByText, getByRole } = render(ProjectPicker);

    expect(await findByText('Alpha')).toBeInTheDocument();
    expect(await findByText(/Could not load deleted projects: .*locked/)).toBeInTheDocument();
    expect(getByRole('alert')).toHaveTextContent('Could not load deleted projects');
  });

  it('shows a new entry right after a project is deleted', async () => {
    let history: ProjectDeletion[] = [];
    const app = installApp({
      projects: [{ path: '/p/a.gopmgr', name: 'Alpha', modified: '' }],
      deletions: async () => history,
    });
    app.DeleteProject.mockImplementation(async () => {
      history = [deletion({ id: 'd9', project_name: 'Alpha' })];
      app.ListProjects.mockResolvedValue([]);
    });
    const { findByText, findByRole, getByRole } = render(ProjectPicker);

    await fireEvent.click(await findByRole('button', { name: 'Delete Alpha' }));
    await fireEvent.click(getByRole('button', { name: 'Confirm delete Alpha' }));

    expect(await findByText('Deleted projects (1)')).toBeInTheDocument();
    expect(app.DeleteProject).toHaveBeenCalledWith('/p/a.gopmgr');
  });
});

describe('ProjectPicker restore', () => {
  it('says that signing is switched off once a backup is restored', async () => {
    const app = installApp({});
    Object.assign(app, { RestoreProjectArchive: vi.fn(async () => ({ path: '/p', name: 'Plan (restored)', modified: '' })) });
    const { getByRole, findByRole, queryByRole } = render(ProjectPicker);

    expect(queryByRole('status')).toBeNull();
    await fireEvent.click(getByRole('button', { name: 'Restore backup' }));

    const notice = await findByRole('status');
    expect(notice.textContent).toContain('Signing is switched off in a restored project');
    expect(queryByRole('alert')).toBeNull();
  });

  it('shows no notice when the restore fails or is cancelled', async () => {
    const app = installApp({});
    const restore = vi.fn(async () => { throw new Error('open /backups/Cancelled.pmba: backup is damaged'); }); // the file's name is not a cancel
    Object.assign(app, { RestoreProjectArchive: restore });
    const { getByRole, findByRole, queryByRole } = render(ProjectPicker);

    await fireEvent.click(getByRole('button', { name: 'Restore backup' }));
    expect((await findByRole('alert')).textContent).toContain('backup is damaged');
    expect(queryByRole('status')).toBeNull();

    restore.mockImplementationOnce(async () => { throw new Error('restore cancelled'); });
    await fireEvent.click(getByRole('button', { name: 'Restore backup' }));
    await vi.waitFor(() => expect(queryByRole('alert')).toBeNull());
    expect(queryByRole('status')).toBeNull();
  });
});

// Every later call reads and writes the project that the backend has open, so
// the session has to name that one.
describe('the project that is open', () => {
  it('is the first one clicked, and nothing else starts while it opens', async () => {
    session.view = 'project_picker';
    const app = installApp({ projects: [alpha, beta] });
    let opened!: (meta: unknown) => void;
    const OpenProject = vi.fn<(path: string) => Promise<unknown>>(() => new Promise((resolve) => { opened = resolve; }));
    Object.assign(app, { OpenProject });
    const ui = render(ProjectPicker);
    await fireEvent.click(await ui.findByText('Alpha'));
    await fireEvent.click(ui.getByText('Beta'));
    requestNavigation('app_settings');
    expect(session.view).toBe('project_picker');
    expect(await ui.findByText('Opening…')).toBeInTheDocument();

    opened({ id: 'a', name: 'Alpha' });
    await vi.waitFor(() => expect(session.view).toBe('dashboard'));
    expect(OpenProject).toHaveBeenCalledExactlyOnceWith('/p/a.gopmgr');
    expect(session.projectPath).toBe('/p/a.gopmgr');
    expect(session.project?.id).toBe('a');
  });

  it('is forgotten when deleting it fails, because the backend closed it first', async () => {
    const app = installApp({ projects: [alpha] });
    app.DeleteProject.mockRejectedValue(new Error('disk full'));
    const CloseProject = vi.fn(async () => undefined);
    Object.assign(app, { CloseProject });
    session.project = { id: 'a', name: 'Alpha' } as unknown as typeof session.project;
    session.projectPath = alpha.path;
    const ui = render(ProjectPicker);
    await fireEvent.click(await ui.findByRole('button', { name: 'Delete Alpha' }));
    await fireEvent.click(ui.getByRole('button', { name: 'Confirm delete Alpha' }));
    expect(await ui.findByRole('alert')).toHaveTextContent('Delete failed: Error: disk full');
    expect(CloseProject).toHaveBeenCalledOnce();
    expect(session.project).toBeNull();
    expect(session.projectPath).toBeNull();
  });

  it('cannot be opened or left while it is being deleted', async () => {
    session.view = 'project_picker';
    const app = installApp({ projects: [alpha] });
    let done!: () => void;
    app.DeleteProject.mockImplementation(() => new Promise<void>((resolve) => { done = resolve; }));
    const ui = render(ProjectPicker);
    await fireEvent.click(await ui.findByRole('button', { name: 'Delete Alpha' }));
    await fireEvent.click(ui.getByRole('button', { name: 'Confirm delete Alpha' }));
    requestNavigation('dashboard');
    expect(session.view).toBe('project_picker');
    done();
    await vi.waitFor(() => expect(document.body.inert).toBe(false));
  });
});

describe('ProjectPicker project list', () => {
  it('does not say that there are no projects before or when it cannot read them', async () => {
    const app = installApp({});
    let fail!: (err: Error) => void;
    app.ListProjects.mockImplementation(() => new Promise((_, reject) => { fail = reject; }));
    const ui = render(ProjectPicker);
    expect(ui.queryByText(/No projects yet/)).toBeNull();
    fail(new Error('disk'));
    expect(await ui.findByRole('alert')).toHaveTextContent('Could not list projects');
    expect(ui.queryByText(/No projects yet/)).toBeNull();
  });

  it('says that signing is switched off also when the user left during the restore', async () => {
    const app = installApp({});
    let restored!: (file: ProjectFile) => void;
    Object.assign(app, { RestoreProjectArchive: vi.fn(() => new Promise((resolve) => { restored = resolve; })) });
    const ui = render(ProjectPicker);
    await fireEvent.click(ui.getByRole('button', { name: 'Restore backup' }));
    ui.unmount();
    restored(alpha);
    await vi.waitFor(() => expect(getToasts().at(-1)?.message).toContain('Signing is switched off'));
  });
});

describe('a project that is not encrypted', () => {
  it('is offered for encryption, because GoPMgr opens only encrypted ones', async () => {
    session.view = 'project_picker';
    const app = installApp({ projects: [alpha] });
    Object.assign(app, { OpenProject: vi.fn(async () => { throw new Error('project requires encryption migration'); }) });
    const ui = render(ProjectPicker);
    await fireEvent.click(await ui.findByText('Alpha'));
    const offer = await ui.findByRole('region', { name: 'Alpha is not encrypted' });
    expect(within(offer).getByRole('button', { name: 'Encrypt and open' })).toBeEnabled();
    expect(ui.queryByRole('alert')).toBeNull();
  });

  it('puts the focus on the offer, which appears while the page is still locked', async () => {
    // A browser ignores focus() on a page that is inert; jsdom does not.
    const focus = HTMLElement.prototype.focus;
    vi.spyOn(HTMLElement.prototype, 'focus').mockImplementation(function (this: HTMLElement) {
      if (!document.body.inert) focus.call(this);
    });
    session.view = 'project_picker';
    const app = installApp({ projects: [alpha] });
    Object.assign(app, { OpenProject: vi.fn(async () => { throw new Error('project requires encryption migration'); }) });
    const ui = render(ProjectPicker);
    const row = (await ui.findByText('Alpha')).closest('button')!;
    row.focus();
    await fireEvent.click(row);
    await vi.waitFor(() => expect(ui.getByRole('heading', { name: 'Alpha is not encrypted' })).toHaveFocus());
  });
});
