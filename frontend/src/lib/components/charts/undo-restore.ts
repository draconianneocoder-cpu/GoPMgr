// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Undo for a chart editor's delete puts back only what the delete removed,
// merged into the chart as it is now, so edits made after the delete (or a
// levelling run) are kept (REL-09). Each helper returns a new value, or
// says why the item cannot go back: its ID is now used by another item
// ('conflict'), or the parent it belonged to is gone ('parentGone'). It
// never overwrites or duplicates.

import { onDestroy } from 'svelte';

import { t } from '../../i18n/i18n.svelte';
import { dismissToast, showToast } from '../../toast.svelte';

export type UndoOutcome = 'restored' | 'conflict' | 'parentGone';

// insertAt puts item back at index, or at the end when the list is now
// shorter.
export function insertAt<T>(list: readonly T[], item: T, index: number): T[] {
  const at = Math.max(0, Math.min(index, list.length));
  return [...list.slice(0, at), item, ...list.slice(at)];
}

type Edge = { from: string; to: string };

// restoreEdges adds back each removed link whose two ends still exist and
// that the chart does not have again already. Two tasks can have two links
// (SS and FF): both come back. A link whose other end is deleted too goes to
// `waiting`, the editor's list of such links, until an Undo puts that back.
export function restoreEdges<E extends Edge>(nodeIDs: ReadonlySet<string>, edges: readonly E[], removed: readonly E[], waiting: E[]): E[] {
  const out = [...edges];
  for (const e of [...removed, ...waiting.splice(0)]) {
    if (!nodeIDs.has(e.from) || !nodeIDs.has(e.to)) {
      waiting.push(e);
      continue;
    }
    if (edges.some((x) => x.from === e.from && x.to === e.to)) continue;
    out.push(e);
  }
  return out;
}

// restoreNode puts a deleted node back at its old place with the links
// that touched it.
export function restoreNode<N extends { id: string }, E extends Edge>(
  nodes: readonly N[],
  edges: readonly E[],
  node: N,
  index: number,
  removedEdges: readonly E[],
  waiting: E[],
): { outcome: 'restored'; nodes: N[]; edges: E[] } | { outcome: 'conflict' } {
  if (nodes.some((n) => n.id === node.id)) return { outcome: 'conflict' };
  const restored = insertAt(nodes, node, index);
  const ids = new Set(restored.map((n) => n.id));
  return { outcome: 'restored', nodes: restored, edges: restoreEdges(ids, edges, removedEdges, waiting) };
}

type TreeNode = { id: string; children?: TreeNode[] };

function collectIDs(node: TreeNode, into: Set<string>): Set<string> {
  into.add(node.id);
  for (const c of node.children ?? []) collectIDs(c, into);
  return into;
}

function findNode<T extends TreeNode>(node: T, id: string): T | null {
  if (node.id === id) return node;
  for (const c of (node.children ?? []) as T[]) {
    const found = findNode(c, id);
    if (found) return found;
  }
  return null;
}

// restoreChild puts a deleted subtree back under its parent, in place. It
// refuses when the parent is gone or an ID in the subtree is in use again.
export function restoreChild<T extends TreeNode>(root: T, parentID: string, child: T, index: number): UndoOutcome {
  const parent = findNode(root, parentID);
  if (!parent) return 'parentGone';
  const inTree = collectIDs(root, new Set());
  for (const id of collectIDs(child, new Set())) {
    if (inTree.has(id)) return 'conflict';
  }
  parent.children = insertAt(parent.children ?? [], child, index);
  return 'restored';
}

// ItemKeys tells the items of a list apart that has no IDs, such as the
// columns of a matrix, so that an Undo finds each one again after it was
// renamed. `count` is the length of the list before the call; items that were
// added since the last call must be at its end.
export class ItemKeys {
  private keys: number[] = [];
  private next = 0;
  now(count: number): readonly number[] {
    while (this.keys.length < count) this.keys.push(this.next++);
    return [...this.keys];
  }
  remove(index: number, count: number): number {
    const key = this.now(count)[index];
    this.keys.splice(index, 1);
    return key;
  }
  insert(key: number, index: number, count: number): void {
    this.keys = insertAt(this.now(count), key, index);
  }
}

// RemovedCells holds the values that the removals of a table's rows and columns
// took, by the key of each. When a row and a column were both removed, the
// value where they cross belongs to both offers, and either Undo can come
// first: the later one finds it here.
export class RemovedCells<V> {
  private cells = new Map<string, V>();
  constructor(private empty: V) {}
  private at = (row: number | string, column: number | string) => JSON.stringify([row, column]);
  put(row: number | string, column: number | string, value: V | undefined): void {
    this.cells.set(this.at(row, column), value === undefined ? this.empty : value);
  }
  // get is `empty` for a row or column added since.
  get(row: number | string, column: number | string): V {
    const at = this.at(row, column);
    return this.cells.has(at) ? (this.cells.get(at) as V) : this.empty;
  }
}

// once wraps an Undo so a second press does nothing: whether it has run is
// the toast's own state, not something read back from the chart, where a
// list of strings may hold the same text twice.
export function once(fn: () => void): () => void {
  let done = false;
  return () => {
    if (done) return;
    done = true;
    fn();
  };
}

// undoToasts returns showToast for an editor's Undo offers, and takes them off
// the screen when the editor closes: an Undo pressed after that has no chart to
// change (REL-113). Call it while the editor is set up.
export function undoToasts(): typeof showToast {
  const shown: number[] = [];
  onDestroy(() => shown.forEach(dismissToast));
  return (message, options) => {
    const id = showToast(message, options);
    shown.push(id);
    return id;
  };
}

// refuseUndo tells the user why an Undo did nothing.
export function refuseUndo(outcome: Exclude<UndoOutcome, 'restored'>): void {
  showToast(t(outcome === 'conflict' ? 'chart.undo.conflict' : 'chart.undo.parentGone'), { type: 'error' });
}
