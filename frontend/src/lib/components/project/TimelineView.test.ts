// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, waitFor, fireEvent } from '@testing-library/svelte';

import TimelineView from './TimelineView.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

const milestoneEntry: TimelineEntry = {
  kind: 'milestone',
  title: 'Kickoff',
  date: '2026-01-10T00:00:00Z',
  source_id: 'charter-1-0',
  editable: false,
  // milestone_source deliberately omitted: pins the "undefined source reads
  // as charter" default (matches every real backend response before this
  // field existed, and any future entry the backend fails to populate).
};

const chartMilestoneEntry: TimelineEntry = {
  kind: 'milestone',
  title: 'Delivery plan: Ship',
  date: '2026-01-09T00:00:00Z',
  source_id: 'chart:gantt-1:task:2:ship',
  editable: false,
  milestone_source: 'chart',
};

const editableEntry: TimelineEntry = {
  kind: 'project_start',
  title: 'Project start',
  date: '2026-01-15T00:00:00Z',
  source_id: 'p1',
  editable: true,
  edit_field: 'start_date',
};

const deploymentEntry: TimelineEntry = {
  kind: 'deployment',
  title: 'Deploy v1.0',
  date: '2026-01-20T00:00:00Z',
  source_id: 'd1',
};

let app: Record<string, ReturnType<typeof vi.fn>>;

beforeEach(() => {
  app = {
    BuildTimeline: vi.fn(async () => []),
    ListHolidays: vi.fn(async () => []),
  };
  desktopApiMock.current = app;
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('dates on the strip', () => {
  const zone = process.env.TZ;
  afterEach(() => {
    if (zone === undefined) delete process.env.TZ;
    else process.env.TZ = zone;
  });

  it('are the days of the project west of Greenwich too', async () => {
    process.env.TZ = 'America/New_York';
    app.BuildTimeline = vi.fn(async () => [editableEntry]);
    const { findAllByText, queryByText } = render(TimelineView);
    // The list and the backend both say 15 January.
    expect(await findAllByText('Jan 15')).not.toHaveLength(0);
    expect(queryByText('Jan 14')).toBeNull();
  });
});

describe('calendar export', () => {
  it('announces why the calendar was not exported', async () => {
    app.ExportProjectICS = vi.fn(async () => { throw new Error('the calendar was not exported: too large'); });
    const { findByRole } = render(TimelineView);
    await fireEvent.click(await findByRole('button', { name: 'Export iCal' }));
    expect(await findByRole('alert')).toHaveTextContent('the calendar was not exported: too large');
  });
});

describe('milestone entries', () => {
  it('render read-only: listed, colored distinctly, not draggable', async () => {
    app.BuildTimeline = vi.fn(async () => [milestoneEntry]);
    const { getAllByText, getByText, container } = render(TimelineView);

    // Shown twice: once as the SVG tick label, once in the detail list below
    // the strip.
    await waitFor(() => expect(getAllByText('Kickoff').length).toBe(2));
    // "milestone · charter": the label is not optional, and an entry with
    // no milestone_source (this fixture) is pinned to read as charter --
    // see the fixture's own comment.
    expect(getByText('milestone · charter')).toBeInTheDocument();

    // No date <input> for it (editable=false means no drag/edit affordance) --
    // only a plain text span with the ISO date.
    expect(container.querySelector('input[type="date"]')).not.toBeInTheDocument();

    // Uses its own distinct color, not the generic-kind fallback (#94a3b8)
    // or any other kind's color.
    const dot = container.querySelector('.rounded-full') as HTMLElement | null;
    expect(dot).toBeTruthy();
    expect(dot?.style.background).toBe('rgb(168, 85, 247)'); // #a855f7

    // A charter-sourced milestone is a plain circle in the strip, not the
    // chart-sourced diamond (see the next test).
    expect(container.querySelector('svg polygon')).not.toBeInTheDocument();

    // The SVG tick for a non-editable entry has no role="button" (only
    // draggable entries get pointer/keyboard handlers).
    expect(container.querySelector('svg [role="button"]')).not.toBeInTheDocument();
  });

  it('chart-sourced milestone renders with a distinct color, shape, and label', async () => {
    app.BuildTimeline = vi.fn(async () => [chartMilestoneEntry]);
    const { getByText, container } = render(TimelineView);

    await waitFor(() => expect(getByText('milestone · chart')).toBeInTheDocument());

    // Distinct color from the charter case above: the rose theme token,
    // which steps darker in the light theme, not the fixed #a855f7.
    const dot = container.querySelector('.rounded-full') as HTMLElement | null;
    expect(dot?.getAttribute('style')).toContain('rgb(var(--rose-300))');

    // Distinct marker shape in the strip: a diamond (polygon), not the
    // charter case's circle -- the distinction doesn't rely on color alone.
    // The colour is bound through style: a fill= attribute cannot resolve
    // var(), so the marker would draw black.
    const marker = container.querySelector('svg polygon');
    expect(marker).toBeTruthy();
    expect(marker?.getAttribute('style')).toContain('fill: rgb(var(--rose-300))');
    expect(marker?.hasAttribute('fill')).toBe(false);
    expect(container.querySelector('svg circle[style*="--rose-300"]')).not.toBeInTheDocument();
  });
});

// Covers the fix for a real production bug: a point-in-time entry's
// unset end_date leaked as the Go zero value "0001-01-01T00:00:00Z"
// (json's `omitempty` is a no-op on non-pointer struct fields), and the
// old refreshHolidays computed its own independent min/max over both
// date and end_date, so that ancient value corrupted the holiday-lookup
// range into a ~2000-year window (confirmed via a reproduction: a US
// calendar over that exact range returns 22,572 holidays, matching a
// real user report of "22573 holidays" almost exactly). The backend fix
// (Entry.EndDate is now *time.Time) means a poisoned end_date should no
// longer reach the frontend at all -- but this suite tests the
// frontend's own defense-in-depth independently of that backend
// guarantee, since a future regression anywhere in the pipeline should
// not be able to reproduce the same corrupted query.
describe('refreshHolidays date range (regression coverage for the corrupted-range bug)', () => {
  it('stays within days of the real entry dates for ordinary entries', async () => {
    app.BuildTimeline = vi.fn(async () => [
      { kind: 'project_start', title: 'P start', date: '2026-01-01T00:00:00Z', source_id: 'p1', editable: true },
      { kind: 'project_end', title: 'P end', date: '2026-01-31T00:00:00Z', source_id: 'p1', editable: true },
    ]);
    render(TimelineView);
    await waitFor(() => expect(app.ListHolidays).toHaveBeenCalled());

    const [from, to] = app.ListHolidays.mock.calls[0];
    // minMS = 2026-01-01, padded -30d; maxMS = 2026-01-31, padded +30d.
    expect(from).toBe('2025-12-02');
    expect(to).toBe('2026-03-02');
  });

  it('a single entry with end_date earlier than its own date cannot drag the range back centuries', async () => {
    // Simulates a hypothetical future regression reintroducing a
    // corrupted end_date (e.g. the Go zero value), not the current
    // backend's actual behavior -- proving the frontend guard holds on
    // its own. With only one entry, nothing else could out-rank the
    // corrupted value in Math.max, which is exactly why the naive
    // "it never wins Math.max" reasoning doesn't generalize.
    app.BuildTimeline = vi.fn(async () => [
      {
        kind: 'sprint_start',
        title: 'Sprint 1 starts',
        date: '2026-02-01T00:00:00Z',
        end_date: '0001-01-01T00:00:00Z',
        source_id: 's1',
        editable: true,
        edit_field: 'start_date',
      },
    ]);
    render(TimelineView);
    await waitFor(() => expect(app.ListHolidays).toHaveBeenCalled());

    const [from, to] = app.ListHolidays.mock.calls[0];
    expect(from).toBe('2026-01-02'); // 2026-02-01 - 30d
    expect(to).toBe('2026-03-03'); // 2026-02-01 + 30d (end_date ignored: 0001 < date)
    expect(from.startsWith('0000') || from.startsWith('0001')).toBe(false);
    expect(to.startsWith('0000') || to.startsWith('0001')).toBe(false);
  });
});

// Pins the strip background to the theme token, not a literal hex --
// the original bug report ("time line is extremely dark, almost
// black"): the strip used fill="#1e293b" (slate-800's dark-theme value
// as a raw SVG presentation attribute), which never inverted for light
// theme regardless of data-theme. A future edit reverting the fill back
// to a literal hex would render correctly by coincidence in dark theme
// (the default) and only break in light theme, which nothing else in
// this suite would catch.
describe('timeline strip background', () => {
  it('binds to the slate-800 theme token, not a hardcoded hex', async () => {
    app.BuildTimeline = vi.fn(async () => [milestoneEntry]);
    const { container, getAllByText } = render(TimelineView);
    await waitFor(() => expect(getAllByText('Kickoff').length).toBe(2));

    const strip = container.querySelector('svg rect');
    expect(strip).toBeTruthy();
    expect(strip?.getAttribute('style')).toContain('fill: rgb(var(--slate-800))');
    expect(strip?.getAttribute('style')).toContain('stroke: rgb(var(--slate-700))');
    expect(strip?.getAttribute('fill')).toBeNull();
  });
});

// The strip background's own token-binding test (above, "timeline strip
// background") covers the #1 named complaint directly. These cover the
// rest of TimelineView's SVG presentation attributes that were converted
// from hardcoded hex to CSS custom-property tokens in the same fix, so a
// future edit can't silently revert any of them back to a literal hex
// (which renders identically in dark theme -- the app default -- and
// only breaks, invisibly to a dark-theme-only glance, in light theme).
//
// Drag-preview (the line + date label shown while an entry is being
// pointer-dragged) is deliberately NOT covered here: it binds to the
// same --amber-400 token the "drag-affordance ring" test below already
// pins via a path that needs no pointer simulation, and jsdom has no
// setPointerCapture -- this suite has no existing pointer-drag harness,
// and building one to cover a second call site of an already-pinned
// token isn't worth the new test infrastructure.
describe('SVG token bindings (regression coverage for hardcoded-color reversion)', () => {
  it('axis tick line and label bind to slate-500 / slate-400', async () => {
    app.BuildTimeline = vi.fn(async () => [editableEntry]);
    const { container, getAllByText } = render(TimelineView);
    await waitFor(() => expect(getAllByText('Project start')[0]).toBeInTheDocument());

    // stroke-width="0.5" is unique to tick lines among every <line> in the
    // strip (kindColor lines are 2/1.5, holiday stripes 1, drag preview 1).
    const tickLine = container.querySelector('svg line[stroke-width="0.5"]');
    expect(tickLine).toBeTruthy();
    expect(tickLine?.getAttribute('style')).toContain('stroke: rgb(var(--slate-500))');

    const tickLabels = Array.from(container.querySelectorAll('svg text')).filter(
      (t) => t.getAttribute('text-anchor') === 'middle',
    );
    expect(tickLabels.length).toBeGreaterThan(0);
    expect(tickLabels[0].getAttribute('style')).toContain('fill: rgb(var(--slate-400))');
  });

  it('holiday stripe and legend swatch bind to orange-300', async () => {
    app.BuildTimeline = vi.fn(async () => [editableEntry]);
    app.ListHolidays = vi.fn(async () => [{ date: '2026-01-16T00:00:00Z', name: 'Test Holiday' }]);
    const { container, getByText } = render(TimelineView);
    await waitFor(() => expect(getByText(/public holiday/)).toBeInTheDocument());

    // stroke-dasharray="2 2" is unique to holiday stripes (drag preview
    // uses "4 3").
    const stripe = container.querySelector('svg line[stroke-dasharray="2 2"]');
    expect(stripe).toBeTruthy();
    expect(stripe?.getAttribute('style')).toContain('stroke: rgb(var(--orange-300))');

    const swatch = container.querySelector('.inline-block.w-2.h-2');
    expect(swatch?.getAttribute('style')).toContain('rgb(var(--orange-300))');
  });

  it('marker outlines bind to slate-900 across editable, non-editable, and chart-milestone shapes', async () => {
    app.BuildTimeline = vi.fn(async () => [editableEntry, deploymentEntry, chartMilestoneEntry]);
    const { container, getAllByText } = render(TimelineView);
    await waitFor(() => expect(getAllByText('Project start')[0]).toBeInTheDocument());

    const editableCircle = container.querySelector('svg circle[r="5"]'); // editable branch
    expect(editableCircle?.getAttribute('style')).toContain('stroke: rgb(var(--slate-900))');

    const nonEditableCircle = container.querySelector('svg circle[r="3.5"]'); // non-editable, non-chart-milestone
    expect(nonEditableCircle?.getAttribute('style')).toContain('stroke: rgb(var(--slate-900))');

    const diamond = container.querySelector('svg polygon'); // chart-sourced milestone
    expect(diamond?.getAttribute('style')).toContain('stroke: rgb(var(--slate-900))');
  });

  it('entry title labels bind to slate-300', async () => {
    app.BuildTimeline = vi.fn(async () => [editableEntry]);
    const { container, getAllByText } = render(TimelineView);
    await waitFor(() => expect(getAllByText('Project start')[0]).toBeInTheDocument());

    // Entry labels are the <text> elements WITHOUT text-anchor (tick
    // labels are the only ones that set it, to "middle").
    const entryLabels = Array.from(container.querySelectorAll('svg text')).filter(
      (t) => t.getAttribute('text-anchor') === null,
    );
    expect(entryLabels.length).toBeGreaterThan(0);
    expect(entryLabels[0].getAttribute('style')).toContain('fill: rgb(var(--slate-300))');
  });

  it('the draggable-entry affordance ring is cyan-300 at rest', async () => {
    app.BuildTimeline = vi.fn(async () => [editableEntry]);
    const { container, getAllByText } = render(TimelineView);
    await waitFor(() => expect(getAllByText('Project start')[0]).toBeInTheDocument());

    const ring = container.querySelector('svg circle[r="8"]');
    expect(ring?.getAttribute('style')).toContain('stroke: rgb(var(--cyan-300))');
  });

  it('the affordance ring switches to amber-400 while a move is in flight', async () => {
    app.BuildTimeline = vi.fn(async () => [editableEntry]);
    let resolveMove!: (v: TimelineEntry[]) => void;
    app.MoveTimelineEntry = vi.fn(
      () => new Promise<TimelineEntry[]>((resolve) => { resolveMove = resolve; }),
    );
    const { container, getAllByText, getByLabelText } = render(TimelineView);
    await waitFor(() => expect(getAllByText('Project start')[0]).toBeInTheDocument());

    await fireEvent.change(getByLabelText('Project start date'), { target: { value: '2026-01-16' } });

    await waitFor(() => {
      const ring = container.querySelector('svg circle[r="8"]');
      expect(ring?.getAttribute('style')).toContain('stroke: rgb(var(--amber-400))');
    });

    // Let the pending move resolve so the test doesn't leak a dangling
    // update into the next test.
    resolveMove(await app.BuildTimeline());
  });
});

// Added 2026-08-19 alongside migrating the header "&larr; Dashboard" nav
// link (previously a raw <button>) to the `nav` Button variant — see
// Button.svelte's `nav` branch comment (tier-3 deferred file, closed this
// cycle). Not independently fault-seeded on this file — relies on
// Button.test.ts's single shared seed; this file's own query resolving is
// proven by the assertion passing rather than throwing.
describe('TimelineView migrated header "&larr; Dashboard" button', () => {
  it('Button variant="nav"', async () => {
    const { getByText } = render(TimelineView);
    await waitFor(() => expect(app.BuildTimeline).toHaveBeenCalled());

    const btn = getByText('← Dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

describe('holidays that cannot be listed', () => {
  it('names the holidays as what failed and still shows the timeline', async () => {
    app.BuildTimeline = vi.fn(async () => [milestoneEntry]);
    app.ListHolidays = vi.fn(async () => {
      throw new Error("holidays from 0202-01-10 to 2026-01-10: more than 200 years; check the project's dates");
    });
    const { findByRole, getAllByText } = render(TimelineView);

    expect((await findByRole('alert')).textContent).toMatch(/^Could not load holidays: .*check the project's dates$/);
    expect(getAllByText('Kickoff').length).toBe(2);
  });

  it('says that a move was saved when only the holidays fail after it', async () => {
    app.BuildTimeline = vi.fn(async () => [editableEntry]);
    app.MoveTimelineEntry = vi.fn(async () => [{ ...editableEntry, date: '0202-01-16T00:00:00Z' }]);
    const { findByRole, findByText, container } = render(TimelineView);
    await waitFor(() => expect(app.ListHolidays).toHaveBeenCalledTimes(1));
    app.ListHolidays = vi.fn(async () => {
      throw new Error('more than 200 years');
    });

    const date = container.querySelector('input[type="date"]') as HTMLInputElement;
    await fireEvent.change(date, { target: { value: '0202-01-16' } });

    expect(await findByText('Saved 0202-01-16.')).toBeInTheDocument();
    expect(await findByRole('alert')).toHaveTextContent('Could not load holidays: more than 200 years');
  });
});

describe('a timeline that cannot be loaded', () => {
  it('shows only the error, not that the project has no dated events', async () => {
    app.BuildTimeline = vi.fn(async () => { throw new Error('two tasks have the same ID'); });
    const { findByRole, queryByText } = render(TimelineView);
    expect(await findByRole('alert')).toHaveTextContent('Could not load timeline: Error: two tasks have the same ID');
    await waitFor(() => expect(queryByText('Loading timeline…')).toBeNull());
    expect(queryByText(/No dated events yet/)).toBeNull();
    expect(queryByText('0 events')).toBeNull();
  });

  it('keeps the events it has when a reload fails, and drops the error once a move works', async () => {
    app.BuildTimeline = vi.fn(async () => { throw new Error('busy'); }).mockResolvedValueOnce([editableEntry]);
    app.MoveTimelineEntry = vi.fn(async () => [editableEntry]).mockRejectedValueOnce(new Error('busy'));
    const { findByLabelText, findByText, getByText, queryByRole } = render(TimelineView);
    const date = await findByLabelText(/Project start/, { selector: 'input[type="date"]' });
    await fireEvent.change(date, { target: { value: '2026-01-16' } });
    expect(await findByText(/Could not load timeline/)).toHaveAttribute('role', 'alert');
    expect(getByText(/Move failed/)).toHaveAttribute('role', 'alert');
    expect(getByText('1 event')).toBeInTheDocument();
    await fireEvent.change(date, { target: { value: '2026-01-17' } });
    await findByText('Saved 2026-01-17.');
    expect(queryByRole('alert')).toBeNull();
    expect(getByText('1 event')).toBeInTheDocument();
  });
});

describe('moving an event', () => {
  const end: TimelineEntry = { ...editableEntry, kind: 'project_end', title: 'Project end', date: '2026-04-15T00:00:00Z', edit_field: 'end_date' };

  // jsdom has neither layout nor pointer capture. The strip is 1100 units wide,
  // so one unit is one pixel here, and 90 days take 0.9 * 890 = 801 of them.
  async function strip(last = end) {
    app.BuildTimeline = vi.fn(async () => [editableEntry, last]);
    app.MoveTimelineEntry = vi.fn(async () => [editableEntry, end]);
    const ui = render(TimelineView);
    const marker = await ui.findByRole('button', { name: 'Project start 2026-01-15' });
    const svg = ui.getByRole('application') as unknown as SVGSVGElement;
    Object.assign(svg, { setPointerCapture: vi.fn(), releasePointerCapture: vi.fn() });
    svg.getBoundingClientRect = () => ({ left: 0, width: 1100 }) as DOMRect;
    const drag = async (from: number, to: number) => {
      await fireEvent.pointerDown(marker, { clientX: from, pointerId: 1 });
      await fireEvent.pointerMove(svg, { clientX: to, pointerId: 1 });
      await fireEvent.pointerUp(svg, { clientX: to, pointerId: 1 });
    };
    return { ui, marker, drag };
  }

  it('by dragging moves it as many days as the pointer travelled, wherever it was grabbed', async () => {
    const { drag } = await strip();
    // The label, far to the right of the marker, can be grabbed too.
    await drag(300, 389);
    expect(app.MoveTimelineEntry).toHaveBeenCalledExactlyOnceWith('project_start', 'p1', '2026-01-25');
  });

  it('does not happen on a click that did not move the pointer', async () => {
    // Ten years, so two pixels are more than a week.
    const { drag } = await strip({ ...end, date: '2036-01-15T00:00:00Z' });
    await drag(300, 300);
    await drag(300, 302);
    expect(app.MoveTimelineEntry).not.toHaveBeenCalled();
  });

  it('with a held arrow key waits for each move, so none starts from an old date', async () => {
    const { ui, marker } = await strip();
    let moved!: (entries: TimelineEntry[]) => void;
    app.MoveTimelineEntry = vi.fn(() => new Promise((resolve) => { moved = resolve; }));
    await fireEvent.keyDown(marker, { key: 'ArrowRight' });
    await fireEvent.keyDown(marker, { key: 'ArrowRight' });
    expect(app.MoveTimelineEntry).toHaveBeenCalledOnce();
    expect(ui.getByLabelText('Project end date')).toBeDisabled();
    moved([{ ...editableEntry, date: '2026-01-16T00:00:00Z' }, end]);
    await waitFor(() => expect(ui.getByLabelText('Project end date')).toBeEnabled());
  });

  it('shows the stored date again when the typed one was refused or cleared', async () => {
    const { ui } = await strip();
    app.MoveTimelineEntry = vi.fn(async () => { throw new Error('start is after the end'); });
    const box = ui.getByLabelText('Project start date');
    await fireEvent.change(box, { target: { value: '2026-09-01' } });
    await ui.findByText(/Move failed/);
    await waitFor(() => expect(box).toHaveValue('2026-01-15'));
    await fireEvent.change(box, { target: { value: '' } });
    await waitFor(() => expect(box).toHaveValue('2026-01-15'));
  });
});
