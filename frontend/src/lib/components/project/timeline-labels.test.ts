// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, expect, it } from 'vitest';

import { placeLabels } from './timeline-labels';

const opts = { right: 1100, fontSize: 11, maxWidth: 200, rows: 8 };
// The average width of a letter of the interface font, not the estimate that
// the placement uses.
const drawnWidth = (text: string) => text.length * 11 * 0.55;

// A small fixed generator, so that a failure can be repeated.
function numbers(seed: number) {
  return () => (seed = (seed * 48271) % 2147483647) / 2147483647;
}

describe('placeLabels', () => {
  it('draws no label over another, past the edge, or across the line of a further one', () => {
    const next = numbers(7);
    for (let trial = 0; trial < 300; trial++) {
      const events = Array.from({ length: 1 + Math.floor(next() * 40) }, () => ({
        x: 60 + Math.round(next() * 900 * (trial % 3 === 0 ? 0.1 : 1)),
        text: 'e'.repeat(1 + Math.floor(next() * 60)),
      }));
      const placed = placeLabels(events, opts).map((label, i) => label && { ...label, x: events[i].x });
      for (const [i, a] of placed.entries()) {
        if (!a) continue;
        expect(a.row).toBeLessThan(opts.rows);
        expect(a.x + 4 + drawnWidth(a.text)).toBeLessThanOrEqual(opts.right);
        for (const [j, b] of placed.entries()) {
          if (!b || i === j || a.side !== b.side) continue;
          if (a.row === b.row) {
            expect(a.x + 4 + drawnWidth(a.text) <= b.x || b.x + 4 + drawnWidth(b.text) <= a.x).toBe(true);
          }
          if (a.row < b.row) {
            expect(a.x < b.x && b.x < a.x + 4 + drawnWidth(a.text)).toBe(false);
          }
        }
      }
    }
  });

  it('shows short labels whole, on both sides of the strip', () => {
    const labels = placeLabels([{ x: 100, text: 'Kickoff' }, { x: 110, text: 'Sprint 1 start' }], opts);
    expect(labels.map((l) => l?.text)).toEqual(['Kickoff', 'Sprint 1 start']);
    expect(new Set(labels.map((l) => l?.side)).size).toBe(2);
    expect(labels.map((l) => l?.row)).toEqual([0, 0]);
  });

  it('leaves out only what has no room', () => {
    const labels = placeLabels(Array.from({ length: 20 }, () => ({ x: 100, text: 'Same day' })), opts);
    expect(labels.filter((l) => l === null)).toHaveLength(4);
  });
});
