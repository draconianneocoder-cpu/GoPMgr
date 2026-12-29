// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect } from 'vitest';
import { render } from '@testing-library/svelte';
import LayeredDiagram from './LayeredDiagram.svelte';

const box = (id: string, x: number, y: number) => ({ id, title: id, depth: 0, x, y, width: 160, height: 80 });

describe('LayeredDiagram', () => {
  it('draws each link between its own two tasks, and none to a task that is not in the layout', () => {
    const nodes = [box('A', 0, 0), box('B', 216, 0), box('C', 216, 108)];
    const edges = [{ from: 'A', to: 'C' }, { from: 'A', to: 'gone' }];
    const { container } = render(LayeredDiagram, {
      props: { layout: { nodes, edges, width: 376, height: 188 }, nodes: nodes.map((n) => ({ id: n.id, label: n.id })) },
    });
    const links = [...container.querySelectorAll('path[marker-end]')].map((p) => p.getAttribute('d'));
    // From the right edge of A (160, 40) to the left edge of C (216, 148).
    expect(links).toEqual(['M 160 40 L 188 40 L 188 148 L 216 148']);
  });
});
