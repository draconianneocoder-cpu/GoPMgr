// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, describe, it, expect, vi } from 'vitest';
import { fireEvent, render } from '@testing-library/svelte';
import LayeredDiagram from './LayeredDiagram.svelte';

const box = (id: string, x: number, y: number) => ({ id, title: id, depth: 0, x, y, width: 160, height: 80 });
type Box = ReturnType<typeof box>;

function mount(nodes: Box[], edges: { from: string; to: string; lane_y?: number }[], selectedId: string | null = null) {
  const props = { layout: { nodes, edges, width: 40_000, height: 40_000 }, nodes: nodes.map((n) => ({ id: n.id, label: n.id })), selectedId };
  const { container, rerender } = render(LayeredDiagram, { props });
  return {
    rerender: (next: Partial<typeof props>) => rerender(next),
    tasks: () => [...container.querySelectorAll<SVGGElement>('[role="button"]')],
    drawn: () => [...container.querySelectorAll('[role="button"]')].map((g) => g.getAttribute('aria-label')),
    links: () => [...container.querySelectorAll('path[marker-end]')].map((p) => p.getAttribute('d')),
  };
}

// jsdom does no layout: this stands for a user who scrolled that far. A scroll
// event of an element inside the page does not bubble.
async function scrollTo(left: number, top: number) {
  vi.spyOn(SVGElement.prototype, 'getBoundingClientRect').mockReturnValue(new DOMRect(-left, -top, 40_000, 40_000));
  await fireEvent(document.body, new Event('scroll', { bubbles: false }));
}

afterEach(() => vi.restoreAllMocks());

describe('LayeredDiagram', () => {
  it('draws each link between its own two tasks, and none to a task that is not in the layout', () => {
    const { links } = mount([box('A', 0, 0), box('B', 216, 0), box('C', 216, 108)], [{ from: 'A', to: 'C' }, { from: 'A', to: 'gone' }]);
    // From the right edge of A (160, 40) to the left edge of C (216, 148).
    expect(links()).toEqual(['M 160 40 L 188 40 L 188 148 L 216 148']);
  });

  // A→C lay behind B: the layout says at which height it passes B's column.
  it('takes a link past the tasks between its ends', async () => {
    const { links } = mount([box('A', 0, 0), box('B', 216, 0), box('C', 432, 0)], [{ from: 'A', to: 'C', lane_y: 94 }]);
    expect(links()).toEqual(['M 160 40 L 188 40 L 188 94 L 404 94 L 404 40 L 432 40']);
  });

  it('draws a link whose lane alone crosses the window', async () => {
    const { links } = mount([box('A', 0, 0), box('B', 20_000, 0), box('C', 40_000, 0)], [{ from: 'A', to: 'C', lane_y: 15_000 }]);
    await scrollTo(10_000, 14_800);
    expect(links()).toHaveLength(1);
  });

  // An imported schedule can link two tasks twice, as start-to-start and
  // finish-to-finish. As list keys the pair stopped the whole drawing.
  it('draws the tasks when two of them have two links', () => {
    const { drawn, links } = mount([box('A', 0, 0), box('B', 216, 0)], [{ from: 'A', to: 'B' }, { from: 'A', to: 'B' }]);
    expect(drawn()).toEqual(['A', 'B']);
    expect(links()).toHaveLength(2);
  });

  // Drawing every task took more than 1 GB for 10,000 (MI-9).
  it('draws the tasks near the window, and others when they are scrolled to', async () => {
    const { drawn, rerender } = mount([box('first', 0, 0), box('near', 500, 300), box('right', 20_000, 0), box('below', 20_000, 20_000), box('last', 30_000, 30_000)], []);
    expect(drawn()).toEqual(['first', 'near', 'last']);
    await scrollTo(19_800, 0);
    expect(drawn()).toEqual(['first', 'right', 'last']);
    await scrollTo(19_800, 19_800);
    expect(drawn()).toEqual(['first', 'below', 'last']);
    // A new layout moves the tasks, not the window.
    await rerender({ layout: { nodes: [box('first', 0, 0), box('near', 20_000, 20_000), box('last', 30_000, 30_000)], edges: [], width: 40_000, height: 40_000 } });
    expect(drawn()).toEqual(['first', 'near', 'last']);
  });

  it('draws more when the window grows', async () => {
    const { drawn } = mount([box('first', 0, 0), box('low', 0, 2_500), box('last', 30_000, 30_000)], []);
    expect(drawn()).toEqual(['first', 'last']);
    vi.spyOn(window, 'innerHeight', 'get').mockReturnValue(1_600);
    await fireEvent(window, new Event('resize'));
    expect(drawn()).toEqual(['first', 'low', 'last']);
  });

  it('draws a link that crosses the window although both its tasks are out of view', async () => {
    const { links } = mount([box('A', 0, 0), box('B', 216, 30_000), box('C', 20_000, 0), box('D', 20_216, 0)], [{ from: 'A', to: 'B' }, { from: 'C', to: 'D' }]);
    await scrollTo(0, 15_000);
    expect(links()).toEqual(['M 160 40 L 188 40 L 188 30040 L 216 30040']);
  });

  it('keeps every task in the Tab order, both ways', async () => {
    const ids = ['T0', 'T1', 'T2', 'T3', 'T4', 'T5', 'T6'];
    const { tasks } = mount(ids.map((id, i) => box(id, (i % 2) * 20_000, i * 5_000)), []);
    // Tab goes to the next task in the document. No scrolling here, so that
    // only what the diagram keeps for the keyboard is there.
    const walk = async (from: SVGGElement, step: 1 | -1) => {
      const seen: (string | null)[] = [];
      for (let at: SVGGElement | undefined = from; at; at = tasks()[tasks().indexOf(at) + step]) {
        await fireEvent.focusIn(at);
        seen.push(at.getAttribute('aria-label'));
      }
      return seen;
    };
    expect(await walk(tasks()[0], 1)).toEqual(ids);
    expect(await walk(tasks().at(-1)!, -1)).toEqual([...ids].reverse());
  });

  it('keeps the selected task and marks it', () => {
    const { tasks } = mount([box('first', 0, 0), box('chosen', 20_000, 20_000), box('last', 30_000, 30_000)], [], 'chosen');
    expect(tasks().filter((g) => g.getAttribute('aria-pressed') === 'true').map((g) => g.getAttribute('aria-label'))).toEqual(['chosen']);
  });
});
