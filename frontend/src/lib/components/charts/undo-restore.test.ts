// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, expect, it } from 'vitest';

import { insertAt, ItemKeys, once, restoreChild, restoreEdges, restoreNode } from './undo-restore';

describe('insertAt', () => {
  it('puts the item back at its old place', () => {
    expect(insertAt(['a', 'c'], 'b', 1)).toEqual(['a', 'b', 'c']);
    expect(insertAt(['b'], 'a', 0)).toEqual(['a', 'b']);
  });
  it('appends when the list is now shorter, and keeps repeated values', () => {
    expect(insertAt(['a'], 'z', 5)).toEqual(['a', 'z']);
    expect(insertAt(['', ''], '', 1)).toEqual(['', '', '']);
  });
  it('leaves the input untouched', () => {
    const list = ['a'];
    insertAt(list, 'b', 0);
    expect(list).toEqual(['a']);
  });
});

describe('restoreEdges', () => {
  it('adds back links whose ends exist and are not there again', () => {
    const ids = new Set(['a', 'b', 'c']);
    const waiting: { from: string; to: string }[] = [];
    const edges = [{ from: 'a', to: 'b' }];
    const removed = [
      { from: 'a', to: 'b' }, // re-added since: not duplicated
      { from: 'b', to: 'c' },
      { from: 'c', to: 'gone' }, // other end deleted since
    ];
    expect(restoreEdges(ids, edges, removed, waiting)).toEqual([
      { from: 'a', to: 'b' },
      { from: 'b', to: 'c' },
    ]);
    expect(waiting).toEqual([{ from: 'c', to: 'gone' }]);
    // Its other end is put back: the link is too, once.
    expect(restoreEdges(new Set(['c', 'gone']), [], [], waiting)).toEqual([{ from: 'c', to: 'gone' }]);
    expect(waiting).toEqual([]);
  });
  it('adds back both links of two tasks that had two', () => {
    const both = [{ from: 'a', to: 'b', label: 'SS' }, { from: 'a', to: 'b', label: 'FF' }];
    expect(restoreEdges(new Set(['a', 'b']), [], both, [])).toEqual(both);
  });
});

describe('restoreNode', () => {
  const removedEdges = [
    { from: 'a', to: 'x' },
    { from: 'x', to: 'b' },
  ];
  it('restores the node at its place and its links, keeping later changes', () => {
    // Since the delete: a was renamed, c was added, b was deleted.
    const nodes = [{ id: 'a', label: 'A renamed' }, { id: 'c', label: 'C' }];
    const got = restoreNode(nodes, [], { id: 'x', label: 'X' }, 1, removedEdges, []);
    expect(got).toEqual({
      outcome: 'restored',
      nodes: [{ id: 'a', label: 'A renamed' }, { id: 'x', label: 'X' }, { id: 'c', label: 'C' }],
      edges: [{ from: 'a', to: 'x' }],
    });
  });
  it('refuses when a newer node took the ID', () => {
    const nodes = [{ id: 'x', label: 'a new task given the freed ID' }];
    expect(restoreNode(nodes, [], { id: 'x', label: 'old' }, 0, removedEdges, [])).toEqual({ outcome: 'conflict' });
  });
});

describe('restoreChild', () => {
  type N = { id: string; label?: string; children?: N[] };
  const tree = (): N => ({ id: 'r', children: [{ id: 'p', children: [{ id: 'k' }] }, { id: 'q' }] });

  it('puts the subtree back under its parent, in place', () => {
    const root = tree();
    const sub: N = { id: 's', children: [{ id: 's1' }] };
    expect(restoreChild(root, 'p', sub, 0)).toBe('restored');
    expect(root.children![0].children!.map((c) => c.id)).toEqual(['s', 'k']);
  });
  it('refuses when the parent is gone', () => {
    expect(restoreChild(tree(), 'gone', { id: 's' }, 0)).toBe('parentGone');
  });
  it('refuses when an ID in the subtree is in use again', () => {
    const root = tree();
    expect(restoreChild(root, 'p', { id: 's', children: [{ id: 'q' }] }, 0)).toBe('conflict');
    expect(root.children![0].children!.map((c) => c.id)).toEqual(['k']);
  });
});

describe('ItemKeys', () => {
  it('tells the items apart after others were removed, added and put back', () => {
    const keys = new ItemKeys();
    const [a, b, c] = keys.now(3);
    expect(keys.remove(2, 3)).toBe(c);
    expect(keys.remove(0, 2)).toBe(a);
    keys.insert(c, 2, 2); // b, and a new d before c
    const d = keys.now(3)[1];
    expect([a, b, c]).not.toContain(d);
    keys.insert(a, 0, 3);
    expect(keys.now(4)).toEqual([a, b, d, c]);
  });
});

describe('once', () => {
  it('runs its function on the first press only', () => {
    let n = 0;
    const undo = once(() => n++);
    undo();
    undo();
    expect(n).toBe(1);
  });
});
