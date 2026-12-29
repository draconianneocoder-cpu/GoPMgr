// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, describe, it, expect, vi } from 'vitest';
import { fireEvent, render } from '@testing-library/svelte';
import GanttBars from './GanttBars.svelte';
import type { GanttLayout } from './gantt_geometry';

function mount(layout: GanttLayout, pxPerDay = 10) {
  return render(GanttBars, { props: { layout, pxPerDay } });
}

// jsdom does no layout: this stands for a user who scrolled that far. A scroll
// event of an element inside the page does not bubble.
async function scrollTo(left: number, top: number) {
  vi.spyOn(SVGElement.prototype, 'getBoundingClientRect').mockReturnValue(new DOMRect(-left, -top, 40_000, 40_000));
  await fireEvent(document.body, new Event('scroll', { bubbles: false }));
}

afterEach(() => vi.restoreAllMocks());

describe('GanttBars', () => {
  it('renders an empty-state message with no rows', () => {
    const { getByText } = mount({ rows: [], deps: [], horizon: 0 });
    expect(getByText(/No tasks yet/i)).toBeInTheDocument();
  });

  it('draws a single bar for a contiguous task', () => {
    const layout: GanttLayout = {
      rows: [{ id: 'A', label: 'A', es: 1, ef: 4, percent_complete: 0 }],
      deps: [],
      horizon: 4,
    };
    const { container } = mount(layout);
    const bar = container.querySelector('[data-testid="bar-A"]');
    expect(bar).not.toBeNull();
    // ES=1 -> x=10, width=(4-1)*10=30. No split segments present.
    expect(bar!.getAttribute('x')).toBe('10');
    expect(bar!.getAttribute('width')).toBe('30');
    expect(container.querySelector('[data-testid^="split-seg"]')).toBeNull();
  });

  // The text beside the last task was cut off at the edge of the drawing.
  it('leaves room for the text beside the last task', () => {
    const { container, getByText } = mount({
      rows: [{ id: 'A', label: 'A', es: 40, ef: 40, percent_complete: 0, milestone: true, start_date: '2026-06-01', finish_date: '2026-06-01' }],
      deps: [], horizon: 40, anchored: true,
    });
    const note = getByText('2026-06-01 → 2026-06-01');
    // The diamond reaches 10 pixels to the right of its day.
    expect(Number(note.getAttribute('x'))).toBeGreaterThanOrEqual(40 * 10 + 10);
    // 23 characters of 9-pixel text are at least 90 pixels wide.
    expect(Number(note.getAttribute('x')) + 90).toBeLessThanOrEqual(Number(container.querySelector('svg')!.getAttribute('width')));
  });

  it('draws one interrupted bar piece per split segment plus a connector', () => {
    const layout: GanttLayout = {
      rows: [
        {
          id: 'S',
          label: 'Split',
          es: 0,
          ef: 3,
          percent_complete: 0,
          work_segments: [
            { start: 0, end: 1 },
            { start: 2, end: 3 },
            { start: 4, end: 5 },
          ],
        },
      ],
      deps: [],
      horizon: 5,
    };
    const { container } = mount(layout);
    const segs = container.querySelectorAll('[data-testid="split-seg-S"]');
    expect(segs).toHaveLength(3);
    // Absolute segment x-positions at pxPerDay=10: 0, 20, 40.
    expect(Array.from(segs).map((s) => s.getAttribute('x'))).toEqual(['0', '20', '40']);
    // A dashed connector spans the whole interrupted range (0 -> 5*10=50).
    const conn = container.querySelector('[data-testid="split-connector-S"]');
    expect(conn).not.toBeNull();
    expect(conn!.getAttribute('x1')).toBe('0');
    expect(conn!.getAttribute('x2')).toBe('50');
    // The single-bar path must not also render for a split task.
    expect(container.querySelector('[data-testid="bar-S"]')).toBeNull();
  });

  it('starts a dependency arrow at a split predecessor’s real finish', () => {
    const layout: GanttLayout = {
      rows: [
        { id: 'A', label: 'A', es: 0, ef: 3, percent_complete: 0,
          work_segments: [{ start: 0, end: 1 }, { start: 2, end: 3 }, { start: 4, end: 5 }] },
        { id: 'B', label: 'B', es: 6, ef: 8, percent_complete: 0 },
      ],
      deps: [{ from: 'A', to: 'B' }],
      horizon: 8,
    };
    const { container } = mount(layout);
    const arrow = container.querySelector('[data-testid="dep-A-B"]');
    expect(arrow).not.toBeNull();
    // Path must originate at rowEnd(A)=5 -> x=50, not EF(3)=30.
    expect(arrow!.getAttribute('d')!.startsWith('M 50 ')).toBe(true);
  });

  // Drawing every row, link and day took over 2 GB for 10,000 tasks (MI-10).
  // The window is 1024 by 768 pixels here, a row 30 and a day 10.
  it('draws the bars, links and days near the window, and others when they are scrolled to', async () => {
    const rows = Array.from({ length: 1000 }, (_, i) => ({ id: `T${i}`, label: `T${i}`, es: i, ef: i + 1, percent_complete: 0 }));
    const { container } = mount({
      rows,
      deps: [{ from: 'T0', to: 'T1' }, { from: 'T600', to: 'T601' }, { from: 'T2', to: 'T999' }, { from: 'T0', to: 'gone' }],
      horizon: 1000,
    });
    const ids = (prefix: string) => [...container.querySelectorAll(`[data-testid^="${prefix}"]`)].map((e) => e.getAttribute('data-testid')!.slice(prefix.length));
    const days = () => [...container.querySelectorAll('line')].map((l) => Number(l.getAttribute('x1')) / 10);
    const size = () => ['width', 'height'].map((a) => container.querySelector('svg')!.getAttribute(a));

    expect(ids('bar-')).toContain('T0');
    expect(ids('bar-')).toContain('T30');
    expect(ids('bar-').length).toBeLessThan(80);
    // The last one crosses the window although its second task is far away.
    expect(ids('dep-')).toEqual(['T0-T1', 'T2-T999']);
    expect(days()[0]).toBe(0);
    expect(days().length).toBeLessThan(260);
    const whole = size();

    await scrollTo(6_000, 18_000); // to task 600, on day 600
    expect(ids('bar-')).not.toContain('T0');
    // Every row that is in the window, from 600 to 625, has its bar.
    expect(ids('bar-')).toEqual(expect.arrayContaining(rows.slice(600, 626).map((r) => r.id)));
    expect(ids('bar-').length).toBeLessThan(110);
    expect(ids('dep-')).toEqual(['T600-T601', 'T2-T999']);
    expect(days()).toEqual(expect.arrayContaining([600, 702]));
    expect(days()).not.toContain(0);
    // The drawing keeps its size, so that nothing jumps.
    expect(size()).toEqual(whole);
    const bar = container.querySelector('[data-testid="bar-T600"]')!;
    expect([bar.getAttribute('x'), bar.getAttribute('y')]).toEqual(['6000', '18006']);

    await scrollTo(9_000, 29_500);
    expect(ids('bar-').at(-1)).toBe('T999');
    expect(days().at(-1)).toBe(1000);
  });
});
