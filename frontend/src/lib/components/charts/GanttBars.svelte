<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  // Bar, milestone and outline colours are mid-tones chosen to keep 3:1
  // against both the dark and the light page (WCAG 1.4.11): critical
  // #ef4444, other tasks #0284c7, milestones #0891b2, over-allocation
  // #ea580c, progress #0f766e.
  // Presentational Gantt bar canvas: pure function of the layout, zoom, and
  // baseline variances (no Wails bridge, no session), so it can be mounted
  // and asserted in component tests. GanttEditor renders through this.
  import {
    GANTT_ROW_H as rowH,
    baselineBar,
    barPieces,
    depBox,
    depPath,
    rowPlaces,
    type GanttLayout,
    type GanttRow,
  } from './gantt_geometry';
  import { DrawnArea } from './drawn-area.svelte';
  import { t } from '../../i18n/i18n.svelte';

  let {
    layout,
    pxPerDay,
    variances = {},
    ariaLabel = 'Gantt schedule bars',
    barTitle,
  }: {
    layout: GanttLayout;
    pxPerDay: number;
    variances?: Record<string, { start_var_days: number; finish_var_days: number }>;
    ariaLabel?: string;
    barTitle?: (r: GanttRow) => string;
  } = $props();

  // The text beside a bar: its dates, and that no duration was entered.
  function note(r: GanttRow): string {
    const parts: string[] = [];
    if (layout.anchored && r.start_date) parts.push(`${r.start_date} → ${r.finish_date}`);
    if (r.no_duration) parts.push(t('chart.noDuration'));
    return parts.join(' · ');
  }
  // A diamond reaches 10 pixels past its day.
  const besideX = (r: GanttRow) => r.ef * pxPerDay + (r.milestone ? 11 : 4);
  const noteX = (r: GanttRow) => besideX(r) + (r.constraint_violated ? 10 : 0);

  // Wide enough for the text of the last task, at up to 6 pixels a character.
  const canvasW = $derived(
    layout.rows.reduce((w, r) => Math.max(w, noteX(r) + note(r).length * 6), Math.max(300, layout.horizon * pxPerDay + 60)),
  );
  const places = $derived(rowPlaces(layout.rows));
  const canvasH = $derived(Math.max(60, layout.rows.length * rowH + 24));

  // Only the rows, links and days in and near the window are drawn (MI-10).
  const area = new DrawnArea();
  const drawnRows = $derived(area.rows(layout.rows.length, rowH));
  // A link is drawn when the box around its path is in the area, also when
  // both its bars are not. Its key is its place in the list, because two tasks
  // can have two links (SS and FF).
  const drawnDeps = $derived(
    layout.deps.flatMap((dep, i) => {
      const box = depBox(dep, places, pxPerDay);
      if (!box || !area.holds(box.left, box.top, box.right, box.bottom)) return [];
      return [{ key: i, from: dep.from, to: dep.to, path: depPath(dep, places, pxPerDay) }];
    }),
  );
  const drawnDays = $derived.by(() => {
    const first = Math.max(0, Math.floor(area.left / pxPerDay));
    const last = Math.min(Math.ceil(layout.horizon), Math.ceil(area.right / pxPerDay));
    return Array.from({ length: Math.max(0, last - first + 1) }, (_, i) => first + i);
  });
</script>

{#if layout.rows.length === 0}
  <p class="text-slate-500 text-sm">No tasks yet. Click <strong>+ Task</strong> to add one.</p>
{:else}
  <svg {@attach area.follow} width={canvasW} height={canvasH} role="img" aria-label={ariaLabel}>
    <!-- day grid -->
    {#each drawnDays as d (d)}
      <line x1={d * pxPerDay} y1="0" x2={d * pxPerDay} y2={layout.rows.length * rowH} class="stroke-slate-800" stroke-width="1" />
      {#if pxPerDay >= 20 || d % 5 === 0}
        <text x={d * pxPerDay + 2} y={layout.rows.length * rowH + 14} font-size="9" class="fill-slate-400">{d}</text>
      {/if}
    {/each}

    <!-- dependency arrows under the bars -->
    {#each drawnDeps as dep (dep.key)}
      <path d={dep.path} data-testid="dep-{dep.from}-{dep.to}" fill="none" class="stroke-slate-500" stroke-width="1.2" />
    {/each}

    {#each drawnRows as i (layout.rows[i].id)}
      {@const r = layout.rows[i]}
      {@const y = i * rowH + 6}
      {@const bb = baselineBar(r, variances[r.id], pxPerDay)}
      <g>
      {#if barTitle}<title>{barTitle(r)}</title>{/if}
      <!-- baseline ghost -->
      {#if bb}
        <rect x={bb.x} y={y + rowH - 16} width={bb.w} height="5" rx="2" class="fill-slate-500" opacity="0.6" />
      {/if}
      {#if r.milestone}
        <rect
          x={r.es * pxPerDay - 7}
          y={y + 2}
          width="14"
          height="14"
          transform="rotate(45 {r.es * pxPerDay} {y + 9})"
          fill="#0891b2"
        />
      {:else}
        {@const split = !!(r.work_segments && r.work_segments.length)}
        {#if split && r.work_segments}
          <!-- split (interrupted) task: a dashed connector spans the gaps
               between the working-day bar pieces below. -->
          <line
            data-testid="split-connector-{r.id}"
            x1={r.work_segments[0].start * pxPerDay}
            y1={y + 7}
            x2={r.work_segments[r.work_segments.length - 1].end * pxPerDay}
            y2={y + 7}
            stroke={r.is_critical ? '#ef4444' : '#0284c7'}
            stroke-width="1"
            stroke-dasharray="2 2"
            opacity="0.5"
          />
        {/if}
        {#each barPieces(r, pxPerDay) as piece (piece.x)}
          <rect
            data-testid={split ? `split-seg-${r.id}` : `bar-${r.id}`}
            x={piece.x}
            y={y}
            width={piece.w}
            height="14"
            rx="3"
            fill={r.is_critical ? '#ef4444' : '#0284c7'}
            stroke={r.overallocated ? '#ea580c' : 'none'}
            stroke-width={r.overallocated ? 2 : 0}
          />
        {/each}
        {#if !split && r.percent_complete > 0}
          <rect
            x={r.es * pxPerDay}
            y={y + 10}
            width={Math.max(0, (r.ef - r.es) * pxPerDay * Math.min(100, r.percent_complete) / 100)}
            height="4"
            rx="2"
            fill="#0f766e"
          />
        {/if}
      {/if}
      {#if r.constraint_violated}
        <text x={besideX(r)} y={y + 12} font-size="11" font-weight="bold" class="fill-amber-400">!</text>
      {/if}
      {#if note(r)}
        <!-- The outline in the page's color keeps a link from crossing out the text. -->
        <text x={noteX(r)} y={y + 12} font-size="9" class="fill-slate-400 stroke-slate-950" stroke-width="3" paint-order="stroke">{note(r)}</text>
      {/if}
      </g>
    {/each}
  </svg>
{/if}
