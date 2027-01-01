// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, waitFor, within } from '@testing-library/svelte';

import { autosave } from '../../autosave.svelte';
import ProjectLaunchpad from './ProjectLaunchpad.svelte';
import { cancelNavigation, navigation, requestNavigation, saveAndContinueNavigation, session } from '../../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

const policies = [
  {
    country_code: 'US',
    name: 'United States',
    time_zones: ['America/New_York', 'America/Chicago'],
  },
  {
    country_code: 'JP',
    name: 'Japan',
    time_zones: ['Asia/Tokyo'],
  },
];

let app: Record<string, ReturnType<typeof vi.fn>>;

// The screen reads the computer's zone from Intl; without this the results
// would depend on where the tests run.
const intlOptions = new Intl.DateTimeFormat('en-US').resolvedOptions();
function setComputerZone(timeZone: string) {
  vi.spyOn(Intl.DateTimeFormat.prototype, 'resolvedOptions').mockReturnValue({ ...intlOptions, timeZone });
}

afterEach(() => {
  vi.restoreAllMocks();
});

beforeEach(() => {
  setComputerZone('America/New_York');
  app = {
    ListCalendarPolicies: vi.fn(async () => policies),
    LaunchpadEvaluate: vi.fn(async () => ['charter']),
    CreateProjectFromLaunchpad: vi.fn(async () => ({
      project: { id: 'project-1', name: 'Tokyo Delivery' },
      seeds: [],
      path: '/tmp/Tokyo Delivery.gopmgr',
    })),
    RecoveryCodeStatus: vi.fn(async () => ({ unused: 8, total: 8, legacy: false, encryption_ready: true })),
  };
  desktopApiMock.current = app;
});

async function reachSetup(onCreated = vi.fn()) {
  const utils = render(ProjectLaunchpad, {
    props: { onCreated, onCancel: vi.fn() },
  });

  await fireEvent.click(utils.getByRole('button', { name: /software/i }));
  expect(utils.getByRole('heading', { name: /what kind of project/i })).toBeInTheDocument();
  await fireEvent.click(utils.getByRole('button', { name: /continue/i }));

  await fireEvent.click(utils.getByRole('button', { name: /^web dev$/i }));
  await fireEvent.click(utils.getByRole('button', { name: /continue/i }));

  await fireEvent.click(utils.getByRole('button', { name: /^scrum time-boxed/i }));
  await fireEvent.click(utils.getByRole('button', { name: /continue/i }));

  await waitFor(() => expect(app.LaunchpadEvaluate).toHaveBeenCalledWith('software', 'scrum'));
  return utils;
}

describe('project launchpad', () => {
  it('labels progress and requires explicit confirmation before advancing', async () => {
    const { getByRole } = render(ProjectLaunchpad, {
      props: { onCreated: vi.fn(), onCancel: vi.fn() },
    });

    const progress = getByRole('list', { name: /project creation progress/i });
    expect(progress).toHaveTextContent('Industry');
    expect(progress).toHaveTextContent('Focus');
    expect(progress).toHaveTextContent('Method');
    expect(progress).toHaveTextContent('Setup');

    await fireEvent.click(getByRole('button', { name: /software/i }));
    expect(getByRole('heading', { name: /what kind of project/i })).toBeInTheDocument();
    await fireEvent.click(getByRole('button', { name: /continue/i }));
    expect(getByRole('heading', { name: /narrow it down/i })).toBeInTheDocument();
  });

  it('uses backend policies and sends the selected time zone during creation', async () => {
    const onCreated = vi.fn();
    const utils = await reachSetup(onCreated);

    await waitFor(() => expect(app.ListCalendarPolicies).toHaveBeenCalledOnce());
    await fireEvent.change(utils.getByLabelText(/business calendar policy/i), {
      target: { value: 'JP' },
    });
    expect(utils.getByLabelText(/schedule and chart time zone/i)).toHaveValue('Asia/Tokyo');

    await fireEvent.input(utils.getByLabelText(/project name/i), {
      target: { value: 'Tokyo Delivery' },
    });
    await fireEvent.click(utils.getByRole('button', { name: /create project/i }));

    await waitFor(() =>
      expect(app.CreateProjectFromLaunchpad).toHaveBeenCalledWith(
        'Tokyo Delivery',
        '',
        'software',
        'Web Dev',
        'scrum',
        'JP',
        'Asia/Tokyo',
        ['charter'],
      ),
    );
    expect(onCreated).toHaveBeenCalledWith(
      expect.objectContaining({ id: 'project-1', name: 'Tokyo Delivery' }),
      '/tmp/Tokyo Delivery.gopmgr',
    );
  });

  it.each([
    ['America/Chicago', 'US', 'America/Chicago'],
    ['Asia/Tokyo', 'JP', 'Asia/Tokyo'],
    ['Pacific/Auckland', 'US', 'America/New_York'],
  ])('on a computer set to %s, starts with the %s calendar and %s', async (computer, country, zone) => {
    setComputerZone(computer);
    const utils = await reachSetup();

    await waitFor(() => expect(utils.getByLabelText(/business calendar policy/i)).toHaveValue(country));
    expect(utils.getByLabelText(/schedule and chart time zone/i)).toHaveValue(zone);
  });

  it("returns to the computer's zone when its country is chosen again", async () => {
    setComputerZone('America/Chicago');
    const utils = await reachSetup();
    const country = utils.getByLabelText(/business calendar policy/i);
    const zone = utils.getByLabelText(/schedule and chart time zone/i);
    await waitFor(() => expect(zone).toHaveValue('America/Chicago'));

    await fireEvent.change(country, { target: { value: 'JP' } });
    expect(zone).toHaveValue('Asia/Tokyo');
    await fireEvent.change(country, { target: { value: 'US' } });
    expect(zone).toHaveValue('America/Chicago');
  });
});

describe('project launchpad project that is only partly set up', () => {
  it('reports the created project and does not offer to create it again', async () => {
    app.CreateProjectFromLaunchpad = vi.fn(async () => {
      throw new Error('project created but some starter artifacts were not added: disk full');
    });
    // The backend has closed this project and opened the new one.
    app.CloseProject = vi.fn(async () => undefined);
    session.project = { id: 'old', name: 'Old plan' } as unknown as typeof session.project;
    session.projectPath = '/tmp/old.gopmgr';
    const onCreated = vi.fn();
    const utils = await reachSetup(onCreated);
    await fireEvent.input(utils.getByLabelText(/project name/i), { target: { value: 'Tokyo Delivery' } });
    await fireEvent.click(utils.getByRole('button', { name: /create project/i }));

    expect(await utils.findByRole('alert')).toHaveTextContent(
      'Project created, but some starter artifacts were not added: disk full. Open it from the project list.',
    );
    expect(utils.getByRole('button', { name: /create project/i })).toBeDisabled();
    expect(onCreated).not.toHaveBeenCalled();
    expect(app.CloseProject).toHaveBeenCalledOnce();
    expect(session.project).toBeNull();
    expect(session.projectPath).toBeNull();
  });
});

describe('leaving while the project is being created', () => {
  it('waits until the new project is open', async () => {
    session.view = 'launchpad';
    let finish!: (result: unknown) => void;
    app.CreateProjectFromLaunchpad = vi.fn(() => new Promise((resolve) => { finish = resolve; }));
    const onCreated = vi.fn();
    const utils = await reachSetup(onCreated);
    await fireEvent.input(utils.getByLabelText(/project name/i), { target: { value: 'Tokyo Delivery' } });
    await fireEvent.click(utils.getByRole('button', { name: /create project/i }));
    requestNavigation('project_picker');
    expect(session.view).toBe('launchpad');
    // App.svelte goes to the dashboard from here, so the page is free again.
    onCreated.mockImplementation(() => requestNavigation('dashboard'));
    finish({ project: { id: 'project-1' }, seeds: [], path: '/tmp/new.gopmgr' });
    await waitFor(() => expect(session.view).toBe('dashboard'));
  });
});

// Added 2026-08-19 alongside migrating this wizard's three nav-style buttons
// ("Cancel" and two step-gated "← Back" buttons) from raw <button>s to the
// new `nav` Button variant. The two "← Back" buttons are NOT both reachable
// from one mount: the first is scoped to `{#if step === 4}`, the second to
// `{#if step < 4 && step > 1}` — they're mutually exclusive by step, so this
// covers each from the step where it actually renders, rather than assuming
// a single mount reaches all three (an initial-plan error caught by Gate A:
// a test that only ever reaches the step-4 "Cancel"/"Back" pair would leave
// the step-2/3 "Back" button's migration unverified).
const navExpected = 'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort();

describe('ProjectLaunchpad migrated nav buttons', () => {
  it('names the industry and methodology as the user chose them', async () => {
    const utils = render(ProjectLaunchpad, { props: { onCreated: vi.fn(), onCancel: vi.fn() } });
    await fireEvent.click(utils.getByRole('button', { name: /^engineering/i }));
    await fireEvent.click(utils.getByRole('button', { name: /continue/i }));
    expect(utils.getByRole('heading', { name: 'Narrow it down (Engineering)' })).toBeInTheDocument();
    await fireEvent.click(utils.getByRole('button', { name: /^manufacturing$/i }));
    await fireEvent.click(utils.getByRole('button', { name: /continue/i }));
    await fireEvent.click(utils.getByRole('button', { name: /^six sigma/i }));
    await fireEvent.click(utils.getByRole('button', { name: /continue/i }));

    expect(await utils.findByText('Starter artifacts (suggested for Engineering + Six Sigma)')).toBeInTheDocument();
  });

  it('"Cancel" (step 1, header): Button variant="nav"', () => {
    const { getByRole } = render(ProjectLaunchpad, {
      props: { onCreated: vi.fn(), onCancel: vi.fn() },
    });

    const btn = getByRole('button', { name: 'Cancel' });
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(navExpected);
  });

  it('"← Back" (step 2, step < 4 && step > 1 block): Button variant="nav"', async () => {
    const { getByRole } = render(ProjectLaunchpad, {
      props: { onCreated: vi.fn(), onCancel: vi.fn() },
    });

    await fireEvent.click(getByRole('button', { name: /software/i }));
    await fireEvent.click(getByRole('button', { name: /continue/i }));

    const btn = getByRole('button', { name: /back/i });
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(navExpected);
  });

  it('"← Back" (step 4, step === 4 block): Button variant="nav"', async () => {
    const utils = await reachSetup();

    const btn = utils.getByRole('button', { name: /back/i });
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(navExpected);
  });
});

describe('project launchpad recovery-code gate', () => {
  it('asks for a way back in before creating, and creates once the user accepts', async () => {
    let accepted = false;
    Object.assign(app, {
      RecoveryCodeStatus: vi.fn(async () => ({ unused: 0, total: 8, legacy: false, encryption_ready: accepted })),
      AcceptEncryptionWithoutRecoveryCodes: vi.fn(async () => {
        accepted = true;
      }),
    });
    const onCreated = vi.fn();
    const utils = await reachSetup(onCreated);
    await fireEvent.input(utils.getByLabelText(/project name/i), { target: { value: 'Tokyo Delivery' } });
    await fireEvent.click(utils.getByRole('button', { name: /create project/i }));

    const gate = await utils.findByRole('region', { name: /save a way back in/i });
    expect(app.CreateProjectFromLaunchpad).not.toHaveBeenCalled();
    await fireEvent.click(within(gate).getByLabelText(/projects I create or encrypt until I sign out/));
    await fireEvent.click(within(gate).getByRole('button', { name: 'Continue without recovery codes' }));

    await waitFor(() => expect(app.CreateProjectFromLaunchpad).toHaveBeenCalledOnce());
    await waitFor(() => expect(onCreated).toHaveBeenCalledOnce());
  });
});

describe('ProjectLaunchpad blank project', () => {
  async function openBlank(onCreated = vi.fn()) {
    app.CreateProject = vi.fn(async () => ({ path: '/p/Blank.gopmgr', name: 'Blank', modified: '' }));
    app.OpenProject = vi.fn(async () => ({ id: 'project-9', name: 'Blank' }));
    const utils = render(ProjectLaunchpad, { props: { onCreated, onCancel: vi.fn() } });
    await fireEvent.click(utils.getByRole('button', { name: 'Start with a blank project' }));
    return { utils, onCreated };
  }

  it('creates and opens a blank project from a name alone', async () => {
    const { utils, onCreated } = await openBlank();
    const create = utils.getByRole('button', { name: 'Create blank project' });
    expect(create).toBeDisabled();
    await fireEvent.input(utils.getByLabelText('Project name'), { target: { value: '  Blank  ' } });
    await fireEvent.click(create);
    await waitFor(() => expect(onCreated).toHaveBeenCalledWith({ id: 'project-9', name: 'Blank' }, '/p/Blank.gopmgr'));
    expect(app.CreateProject).toHaveBeenCalledWith('Blank', '', 'US', 'America/New_York');
    expect(app.OpenProject).toHaveBeenCalledWith('/p/Blank.gopmgr');
    expect(app.CreateProjectFromLaunchpad).not.toHaveBeenCalled();
  });

  it("names and uses the calendar and time zone of the computer", async () => {
    setComputerZone('Asia/Tokyo');
    const { utils } = await openBlank();
    expect(await utils.findByText(/uses the Japan business calendar and the Asia\/Tokyo time zone/)).toBeInTheDocument();
    await fireEvent.input(utils.getByLabelText('Project name'), { target: { value: 'Blank' } });
    await fireEvent.click(utils.getByRole('button', { name: 'Create blank project' }));
    await waitFor(() => expect(app.CreateProject).toHaveBeenCalledWith('Blank', '', 'JP', 'Asia/Tokyo'));
  });

  it('waits for the calendars before creating, and falls back to the US calendar without them', async () => {
    let fail: (reason: unknown) => void = () => {};
    app.ListCalendarPolicies = vi.fn(() => new Promise((_, reject) => { fail = reject; }));
    setComputerZone('Asia/Tokyo');
    const { utils } = await openBlank();
    await fireEvent.input(utils.getByLabelText('Project name'), { target: { value: 'Blank' } });
    const create = utils.getByRole('button', { name: 'Create blank project' });
    expect(create).toBeDisabled();

    fail('unavailable');
    await waitFor(() => expect(create).toBeEnabled());
    expect(utils.getByText(/uses the US business calendar and the America\/New_York time zone/)).toBeInTheDocument();
    await fireEvent.click(create);
    await waitFor(() => expect(app.CreateProject).toHaveBeenCalledWith('Blank', '', 'US', 'America/New_York'));
  });

  it('asks for a way back in before creating when there are no recovery codes', async () => {
    app.RecoveryCodeStatus = vi.fn(async () => ({ unused: 0, total: 0, legacy: false, encryption_ready: false }));
    const { utils, onCreated } = await openBlank();
    await fireEvent.input(utils.getByLabelText('Project name'), { target: { value: 'Blank' } });
    await fireEvent.click(utils.getByRole('button', { name: 'Create blank project' }));
    expect(await utils.findByRole('heading', { name: /save a way back in/i })).toBeInTheDocument();
    expect(app.CreateProject).not.toHaveBeenCalled();
    expect(onCreated).not.toHaveBeenCalled();
  });

  it('returns to the guided setup', async () => {
    const { utils } = await openBlank();
    await fireEvent.click(utils.getByRole('button', { name: /Back to the guided setup/ }));
    expect(utils.getByRole('heading', { name: 'What kind of project is this?' })).toBeInTheDocument();
  });
});

describe('ProjectLaunchpad blank project that cannot be opened', () => {
  it('reports the created project and never creates it twice', async () => {
    app.CreateProject = vi.fn(async () => ({ path: '/p/Blank.gopmgr', name: 'Blank', modified: '' }));
    app.OpenProject = vi.fn(async () => {
      throw 'project is locked';
    });
    const onCreated = vi.fn();
    const utils = render(ProjectLaunchpad, { props: { onCreated, onCancel: vi.fn() } });
    await fireEvent.click(utils.getByRole('button', { name: 'Start with a blank project' }));
    await fireEvent.input(utils.getByLabelText('Project name'), { target: { value: 'Blank' } });
    await fireEvent.click(utils.getByRole('button', { name: 'Create blank project' }));
    expect(await utils.findByRole('alert')).toHaveTextContent(
      'Project created, but it could not be opened: project is locked. Open it from the project list.',
    );
    const create = utils.getByRole('button', { name: 'Create blank project' });
    expect(create).toBeDisabled();
    await fireEvent.click(create);
    expect(app.CreateProject).toHaveBeenCalledOnce();
    expect(onCreated).not.toHaveBeenCalled();
  });
});

describe('a typed name or description', () => {
  afterEach(() => {
    autosave.discardAll();
    cancelNavigation();
  });

  it('is not dropped without asking when another page is opened', async () => {
    session.view = 'launchpad';
    const ui = await reachSetup();
    requestNavigation('help');
    expect(session.view).toBe('help'); // nothing typed yet
    session.view = 'launchpad';

    await fireEvent.input(ui.getByLabelText(/description/i), { target: { value: 'Three pages of scope' } });
    requestNavigation('help');
    expect(navigation.pending?.view).toBe('help');
    await saveAndContinueNavigation();
    expect(session.view).toBe('launchpad');
    expect(navigation.error).toBe('Create the project, or discard the name and description typed for it.');
  });

  it('holds nothing once the project is created, or after Cancel', async () => {
    const dirty: boolean[] = [];
    const ui = await reachSetup(vi.fn(() => dirty.push(autosave.hasDirty())));
    await fireEvent.input(ui.getByLabelText(/project name/i), { target: { value: 'Pier' } });
    expect(autosave.hasDirty()).toBe(true);
    await fireEvent.click(ui.getByRole('button', { name: /create project/i }));
    await waitFor(() => expect(dirty).toEqual([false]));
    ui.unmount();

    const again = render(ProjectLaunchpad, { props: { onCreated: vi.fn(), onCancel: vi.fn(() => dirty.push(autosave.hasDirty())) } });
    await fireEvent.click(again.getByRole('button', { name: /start with a blank project/i }));
    await fireEvent.input(again.getByLabelText(/project name/i), { target: { value: 'Pier' } });
    await fireEvent.click(again.getByRole('button', { name: 'Cancel' }));
    expect(dirty).toEqual([false, false]);
  });
});
