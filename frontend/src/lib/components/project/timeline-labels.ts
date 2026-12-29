// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { fitText, textWidth } from '../../text-fit';

export type PlacedLabel = { text: string; side: 'above' | 'below'; row: number };

export const LABEL_GAP = 4;

// placeLabels gives each event's text a row above or below the strip. A text
// starts at its event and runs to the right. Going from right to left, each
// takes a row beyond every text that it would touch, so neither a text nor the
// line from an event to its text crosses another text. An event for which no
// row is left gets null.
export function placeLabels(
  events: readonly { x: number; text: string }[],
  opts: { right: number; fontSize: number; maxWidth: number; rows: number },
): (PlacedLabel | null)[] {
  const placed: (PlacedLabel | null)[] = events.map(() => null);
  const taken: Record<PlacedLabel['side'], { x: number; row: number }[]> = { above: [], below: [] };
  const order = events.map((_, i) => i).sort((a, b) => events[b].x - events[a].x || b - a);
  for (const i of order) {
    const x = events[i].x;
    const text = fitText(events[i].text, Math.min(opts.maxWidth, opts.right - x - LABEL_GAP), opts.fontSize);
    const end = x + LABEL_GAP + textWidth(text, opts.fontSize) + LABEL_GAP;
    const rowOn = (side: PlacedLabel['side']) =>
      taken[side].reduce((row, other) => (other.x < end ? Math.max(row, other.row + 1) : row), 0);
    const above = rowOn('above');
    const below = rowOn('below');
    const side = below < above ? 'below' : 'above';
    const row = Math.min(above, below);
    if (row >= opts.rows) continue;
    taken[side].push({ x, row });
    placed[i] = { text, side, row };
  }
  return placed;
}
