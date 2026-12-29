<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  // LayeredDiagram is the shared SVG renderer for Network/PERT/CPM
  // charts. It draws the layered DAG geometry that the backend computed
  // and, via a `nodeContent` snippet, lets the caller decorate each
  // node with kind-specific text (PERT durations, CPM floats, etc.).
  //
  // Props
  // -----
  //   layout       — Layout returned by dag.LayoutLayered (Go side).
  //   nodes        — The LayeredNode array (so the snippet can read
  //                  the kind-specific fields like ES/EF/Float).
  //   selectedId   — The selected node's ID. It is marked.
  //   onselect     — Called with the ID of a node that was clicked.
  //   nodeContent  — Snippet that renders inside each node rectangle.
  //                  Receives (node, nodeLayout) as arguments.
  //
  // Only the part in and near the window is drawn, because a large diagram
  // took more than a gigabyte (MI-9). See `drawnNodes` for what else stays.

  interface LayoutNode {
    id: string;
    title: string;
    note?: string;
    owner?: string;
    depth: number;
    x: number;
    y: number;
    width: number;
    height: number;
  }
  interface LayoutEdge {
    from: string;
    to: string;
  }
  interface Layout {
    nodes: LayoutNode[];
    edges: LayoutEdge[];
    width: number;
    height: number;
  }
  interface LayeredNode {
    id: string;
    label: string;
    [k: string]: unknown;
  }

  import { untrack, type Snippet } from 'svelte';

  let {
    layout,
    nodes,
    selectedId = null,
    onselect,
    nodeContent,
  }: {
    layout: Layout;
    nodes: LayeredNode[];
    selectedId?: string | null;
    onselect?: (id: string) => void;
    nodeContent?: Snippet<[LayeredNode, LayoutNode]>;
  } = $props();

  // Found by ID and not by searching: the lists can be $state, and then each
  // link and task that searches one follows every entry it passes (MI-9).
  const nodeById = $derived(new Map(nodes.map((n) => [n.id, n])));
  const indexById = $derived(new Map(layout.nodes.map((n, i) => [n.id, i])));
  const placeOf = (id: string): LayoutNode | undefined => layout.nodes[indexById.get(id) ?? -1];

  // The part of the drawing to show: the window and as much again on each
  // side, so that ordinary scrolling does not reach the edge. It moves in
  // steps of half a window, not with every pixel.
  interface Area { left: number; top: number; right: number; bottom: number }
  function areaAround(left: number, top: number): Area {
    const w = Math.max(1, window.innerWidth), h = Math.max(1, window.innerHeight);
    const x = (Math.round((left / w) * 2) * w) / 2, y = (Math.round((top / h) * 2) * h) / 2;
    return { left: x - w, top: y - h, right: x + 2 * w, bottom: y + 2 * h };
  }
  let area = $state.raw(areaAround(0, 0));
  const inArea = (left: number, top: number, right: number, bottom: number) =>
    left < area.right && right > area.left && top < area.bottom && bottom > area.top;

  // follow keeps the area up to date. The page scrolls down in the window and
  // sideways in an element around the diagram, whose events do not bubble.
  function follow(svg: SVGSVGElement) {
    const look = () => {
      const box = svg.getBoundingClientRect();
      const next = areaAround(-box.left, -box.top);
      if (next.left !== area.left || next.top !== area.top || next.right !== area.right || next.bottom !== area.bottom) area = next;
    };
    untrack(look);
    window.addEventListener('scroll', look, { capture: true, passive: true });
    window.addEventListener('resize', look);
    return () => {
      window.removeEventListener('scroll', look, { capture: true });
      window.removeEventListener('resize', look);
    };
  }

  // Every node is a tab stop. The first and the last, and the neighbours of
  // the focused one, are always there, so Tab reaches each node in turn
  // although most are not drawn. The browser scrolls to the one it focuses.
  let focusedId = $state<string | null>(null);
  const drawnNodes = $derived.by(() => {
    const focused = indexById.get(focusedId ?? '') ?? -2;
    const last = layout.nodes.length - 1;
    return layout.nodes.filter(
      (n, i) =>
        i === 0 || i === last || Math.abs(i - focused) <= 1 || n.id === selectedId ||
        inArea(n.x, n.y, n.x + n.width, n.y + n.height),
    );
  });
  // A link is drawn when the box around its path is in the area, also when
  // both its nodes are not.
  const drawnEdges = $derived(
    layout.edges.flatMap((e) => {
      const from = placeOf(e.from), to = placeOf(e.to);
      if (!from || !to) return [];
      const near = inArea(
        Math.min(from.x, to.x), Math.min(from.y, to.y),
        Math.max(from.x + from.width, to.x + to.width), Math.max(from.y + from.height, to.y + to.height),
      );
      return near ? [{ key: e.from + '-' + e.to, path: edgePath(from, to) }] : [];
    }),
  );

  // Edge routing: orthogonal path with a midpoint elbow. Simple but
  // legible and avoids overlap with adjacent nodes.
  function edgePath(from: LayoutNode, to: LayoutNode): string {
    const x1 = from.x + from.width;
    const y1 = from.y + from.height / 2;
    const x2 = to.x;
    const y2 = to.y + to.height / 2;
    const midX = (x1 + x2) / 2;
    return `M ${x1} ${y1} L ${midX} ${y1} L ${midX} ${y2} L ${x2} ${y2}`;
  }
</script>

<svg
  {@attach follow}
  role="application"
  aria-label="Layered DAG diagram"
  width={Math.max(layout.width + 40, 600)}
  height={Math.max(layout.height + 60, 400)}
  class="bg-slate-900 border border-slate-800 rounded"
>
  <!-- Arrowhead marker -->
  <defs>
    <marker id="arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
      <path d="M 0 0 L 10 5 L 0 10 z" fill="#64748b" />
    </marker>
  </defs>

  <!-- Edges -->
  <g transform="translate(20,30)">
    {#each drawnEdges as e (e.key)}
      <path d={e.path} stroke="#64748b" stroke-width="1.5" fill="none" marker-end="url(#arrow)" />
    {/each}

    <!-- Nodes -->
    {#each drawnNodes as n (n.id)}
      {@const data = nodeById.get(n.id)}
      <g
        transform={`translate(${n.x},${n.y})`}
        onclick={() => onselect?.(n.id)}
        onfocusin={() => (focusedId = n.id)}
        onkeydown={(e) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault();
            onselect?.(n.id);
          }
        }}
        role="button"
        tabindex="0"
        aria-label={n.title}
        aria-pressed={selectedId === n.id}
        class="cursor-pointer"
      >
        <rect
          width={n.width}
          height={n.height}
          rx="6"
          fill={selectedId === n.id ? '#0e7490' : '#1e293b'}
          stroke={selectedId === n.id ? '#22d3ee' : '#334155'}
          stroke-width="1.5"
        />
        {#if nodeContent && data}
          {@render nodeContent(data, n)}
        {:else}
          <text x="8" y="20" font-size="12" fill="#f1f5f9" font-weight="bold">
            {n.title.length > 22 ? n.title.slice(0, 21) + '…' : n.title}
          </text>
        {/if}
      </g>
    {/each}
  </g>
</svg>
