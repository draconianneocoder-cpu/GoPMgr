<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { desktopApi } from '../../desktop-api';
  // TimelineView renders the project's chronological event stream
  // (timeline.Build) as a horizontal SVG strip. Holiday markers
  // come from rickar/cal via the calendar wrapper.
  //
  // The strip auto-scales: x = (date − minDate) / (maxDate − minDate).
  // Sprint ranges render as a band; point events render as a tick
  // with a label in a row of its own above or below the strip.

  import { onMount } from 'svelte';
  import { goto } from '../../session.svelte';
  import Button from '../Button.svelte';
  import { formatDate, t } from '../../i18n/i18n.svelte';
  import { LABEL_GAP, placeLabels, type PlacedLabel } from './timeline-labels';

  let entries = $state<TimelineEntry[]>([]);
  let holidays = $state<HolidayEvent[]>([]);
  let loading = $state(true);
  let error = $state('');
  // Set when there are no entries because they could not be read, so the view
  // does not say that there are none.
  let loadFailed = $state(false);
  let holidayError = $state('');
  let exporting = $state(false);
  let exportStatus = $state('');
  let exportError = $state('');
  let moveStatus = $state('');
  let moveError = $state('');
  let movingKey = $state('');
  let timelineSvg = $state<SVGSVGElement | null>(null);

  type DragState = {
    key: string;
    kind: TimelineKind;
    sourceID: string;
    originalISO: string;
    previewISO: string;
    // Where the pointer took hold, which can be anywhere on the marker or its
    // label.
    grabX: number;
  };
  let dragging = $state<DragState | null>(null);

  // Pixel dimensions of the SVG band; the strip itself is the inner
  // rectangle.
  const W = 1100;
  const H = 320;
  const PAD_L = 60;
  // Room for the text of the last event.
  const PAD_R = 150;
  const STRIP_Y = 150;
  const STRIP_H = 24;
  const innerW = W - PAD_L - PAD_R;
  const LABEL_SIZE = 11;
  const LABEL_ROW_H = 14;
  const LABEL_ROWS = 8;

  onMount(async () => {
    await loadTimeline(true);
  });

  async function loadTimeline(showLoading: boolean) {
    if (showLoading) loading = true;
    try {
      entries = ((await desktopApi.BuildTimeline()) ?? []).map((entry) => ({ ...entry, end_date: entry.end_date ?? undefined }));
      loadFailed = false;
      error = '';
      await refreshHolidays(entries);
    } catch (err: any) {
      error = `Could not load timeline: ${err}`;
      loadFailed = entries.length === 0;
    } finally {
      if (showLoading) loading = false;
    }
  }

  // Reports its own failure: the timeline is shown, and a move is saved,
  // whether or not the holidays can be listed.
  async function refreshHolidays(nextEntries: TimelineEntry[]) {
    holidayError = '';
    if (nextEntries.length === 0) {
      holidays = [];
      return;
    }
    // Reuse the same domain-bound logic the strip itself renders with
    // (timelineMin only reads e.date; timelineMax's zero-value end_date
    // fallback never wins its Math.max) instead of an independent
    // flatMap/Math.min over both date and end_date -- that independent
    // computation let an unset end_date's Go zero-value ("0001-01-01",
    // which survives JSON's `omitempty` on struct-typed fields) win
    // Math.min and blow the query out to a ~2000-year window.
    const minDateMS = timelineMin(nextEntries);
    const maxDateMS = timelineMax(nextEntries);
    const from = new Date(minDateMS - 30 * 86400 * 1000).toISOString().slice(0, 10);
    const to = new Date(maxDateMS + 30 * 86400 * 1000).toISOString().slice(0, 10);
    try {
      holidays = (await desktopApi.ListHolidays(from, to)) ?? [];
    } catch (err: any) {
      holidays = [];
      holidayError = `Could not load holidays: ${err?.message ?? err}`;
    }
  }

  // Domain bounds. Pad 5% each side so events don't kiss the edge.
  let minMS = $derived(timelineMin(entries));
  let maxMS = $derived(timelineMax(entries));
  let span = $derived(Math.max(maxMS - minMS, 86400 * 1000));

  function timelineMin(es: TimelineEntry[]): number {
    if (es.length === 0) return Date.now() - 30 * 86400 * 1000;
    return Math.min(...es.map((e) => new Date(e.date).getTime()));
  }
  function timelineMax(es: TimelineEntry[]): number {
    if (es.length === 0) return Date.now() + 30 * 86400 * 1000;
    const ends = es.map((e) => {
      const startMS = new Date(e.date).getTime();
      const endMS = e.end_date ? new Date(e.end_date).getTime() : startMS;
      // An end date earlier than its own entry's start date is
      // nonsensical (a range can't end before it begins) -- ignoring it
      // in favor of startMS means a single corrupted end_date can't drag
      // the whole domain (and refreshHolidays' lookup range, which reuses
      // this function) backward, even with no other entry around to
      // outrank it in the Math.max below.
      return endMS > startMS ? endMS : startMS;
    });
    return Math.max(...ends);
  }

  function xFor(iso: string): number {
    const t = new Date(iso).getTime();
    const pad = 0.05;
    const x = ((t - minMS) / span) * (1 - 2 * pad) + pad;
    return PAD_L + x * innerW;
  }

  function isoDate(iso: string): string {
    return new Date(iso).toISOString().slice(0, 10);
  }

  function entryKey(e: TimelineEntry): string {
    return `${e.kind}:${e.source_id ?? ''}`;
  }

  function canMove(e: TimelineEntry): boolean {
    return Boolean(e.editable && e.source_id);
  }

  function entryDisplayDate(e: TimelineEntry): string {
    const drag = dragging;
    return drag && drag.key === entryKey(e) ? drag.previewISO : e.date;
  }

  function entryDisplayEndDate(e: TimelineEntry): string | undefined {
    const drag = dragging;
    if (drag && drag.kind === 'sprint_end' && drag.sourceID === e.source_id) {
      return drag.previewISO;
    }
    return e.end_date;
  }

  // A pointer that moved less than this, in pixels, was clicked and not
  // dragged. On a long timeline one pixel is several days.
  const DRAG_START = 4;

  function isoForDrag(drag: DragState, clientX: number): string {
    const moved = clientX - drag.grabX;
    if (!timelineSvg || Math.abs(moved) < DRAG_START) return drag.originalISO;
    const width = Math.max(timelineSvg.getBoundingClientRect().width, 1);
    const fraction = ((moved / width) * W) / (innerW * 0.9);
    const days = Math.round((fraction * span) / (86400 * 1000));
    const to = addDays(drag.originalISO, days);
    // Not past the ends of the strip.
    const first = new Date(minMS).toISOString().slice(0, 10);
    const last = new Date(maxMS).toISOString().slice(0, 10);
    return to < first ? first : to > last ? last : to;
  }

  function addDays(dateISO: string, days: number): string {
    const date = new Date(`${dateISO}T00:00:00Z`);
    date.setUTCDate(date.getUTCDate() + days);
    return date.toISOString().slice(0, 10);
  }

  function beginDrag(e: TimelineEntry, event: PointerEvent) {
    if (!canMove(e) || !e.source_id || movingKey) return;
    event.preventDefault();
    const key = entryKey(e);
    timelineSvg?.setPointerCapture(event.pointerId);
    dragging = {
      key,
      kind: e.kind,
      sourceID: e.source_id,
      originalISO: isoDate(e.date),
      previewISO: isoDate(e.date),
      grabX: event.clientX,
    };
  }

  function updateDrag(event: PointerEvent) {
    if (!dragging) return;
    dragging = { ...dragging, previewISO: isoForDrag(dragging, event.clientX) };
  }

  function cancelDrag(event: PointerEvent) {
    if (!dragging) return;
    timelineSvg?.releasePointerCapture(event.pointerId);
    dragging = null;
  }

  async function finishDrag(event: PointerEvent) {
    const drag = dragging;
    if (!drag) return;
    timelineSvg?.releasePointerCapture(event.pointerId);
    dragging = null;
    if (drag.previewISO === drag.originalISO) return;
    await moveTimelineEntry(drag.kind, drag.sourceID, drag.previewISO, drag.key);
  }

  async function moveEntryDate(e: TimelineEntry, dateISO: string): Promise<boolean> {
    if (!canMove(e) || !e.source_id || !dateISO) return false;
    return moveTimelineEntry(e.kind, e.source_id, dateISO, entryKey(e));
  }

  // The box keeps what was typed in it, so a date that was not stored is taken
  // out again.
  async function moveToTypedDate(e: TimelineEntry, box: HTMLInputElement) {
    if (!(await moveEntryDate(e, box.value))) box.value = isoDate(e.date);
  }

  async function moveTimelineEntry(kind: TimelineKind, sourceID: string, dateISO: string, key: string): Promise<boolean> {
    // Each move answers with every date, and the next one starts from those.
    if (movingKey) return false;
    movingKey = key;
    moveStatus = '';
    moveError = '';
    try {
      entries = ((await desktopApi.MoveTimelineEntry(kind, sourceID, dateISO)) ?? []).map((entry) => ({ ...entry, end_date: entry.end_date ?? undefined }));
      error = '';
      await refreshHolidays(entries);
      moveStatus = `Saved ${dateISO}.`;
      return true;
    } catch (err: any) {
      moveError = `Move failed: ${err}`;
      await loadTimeline(false);
      return false;
    } finally {
      movingKey = '';
    }
  }

  function handleEntryKey(e: TimelineEntry, event: KeyboardEvent) {
    if (!canMove(e)) return;
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
    event.preventDefault();
    const delta = event.key === 'ArrowLeft' ? -1 : 1;
    void moveEntryDate(e, addDays(isoDate(e.date), delta));
  }

  // Charter-sourced milestones keep the original purple; chart-sourced
  // milestones get a distinct hue. Color alone is not a sufficient cue
  // (WCAG 1.4.1) -- see milestoneSourceLabel below for the paired text
  // label, and the diamond-vs-circle marker shape in the strip itself.
  // Markers sit on the slate-800 strip, so each colour needs 3:1 against it
  // in both themes (WCAG 1.4.11). Theme tokens step darker in the light
  // theme; the fixed dark-theme hexes measured 1.5-2.0:1 there. Purple has
  // no token and clears 3:1 on both strips as a fixed value (3.7 / 3.2:1).
  // The value is CSS, so the SVG binds it through `style`: presentation
  // attributes such as fill= do not resolve var().
  function kindColor(e: TimelineEntry): string {
    switch (e.kind) {
      case 'sprint_start':   return 'rgb(var(--cyan-400))';
      case 'sprint_end':     return 'rgb(var(--sky-300))';
      case 'deployment':     return 'rgb(var(--emerald-400))';
      case 'milestone':      return e.milestone_source === 'chart' ? 'rgb(var(--rose-300))' : '#a855f7';
      case 'project_start':  return 'rgb(var(--amber-400))';
      case 'project_end':    return 'rgb(var(--red-400))';
      default:               return 'rgb(var(--slate-500))';
    }
  }

  const KIND_LABELS = {
    sprint_start: 'timeline.kind.sprintStart',
    sprint_end: 'timeline.kind.sprintEnd',
    deployment: 'timeline.kind.deployment',
    milestone: 'timeline.kind.milestone',
    project_start: 'timeline.kind.projectStart',
    project_end: 'timeline.kind.projectEnd',
  } as const;

  // Non-color, non-shape cue for the same distinction, shown in the
  // detail list below the strip. Undefined milestone_source (e.g. a
  // stale cached response) reads as "charter", matching kindColor's
  // default branch above.
  function milestoneSourceLabel(e: TimelineEntry): string {
    if (e.kind !== 'milestone') return '';
    return e.milestone_source === 'chart' ? ' · chart' : ' · charter';
  }

  let labels = $derived(
    placeLabels(
      entries.map((e) => ({ x: xFor(entryDisplayDate(e)), text: e.title })),
      { right: W, fontSize: LABEL_SIZE, maxWidth: 200, rows: LABEL_ROWS },
    ),
  );
  // The holidays reach a month past the events, which can be past the strip.
  let stripHolidays = $derived(
    holidays.filter((h) => {
      const x = xFor(h.date);
      return x >= PAD_L && x <= PAD_L + innerW;
    }),
  );
  let hiddenLabels = $derived(labels.filter((label) => label === null).length);

  function labelY(label: PlacedLabel): number {
    return label.side === 'above'
      ? STRIP_Y - 14 - label.row * LABEL_ROW_H
      : STRIP_Y + STRIP_H + 30 + label.row * LABEL_ROW_H;
  }

  // Generate a small number of x-axis ticks evenly spaced across
  // the timeline span. The labels are dates in `MMM d` form. A project's days
  // are kept as midnight UTC, which is the day before in the Americas.
  function ticks(): { x: number; label: string }[] {
    const out: { x: number; label: string }[] = [];
    const n = 6;
    for (let i = 0; i <= n; i++) {
      const ms = minMS + (i / n) * span;
      const label = formatDate(ms, { month: 'short', day: 'numeric', timeZone: 'UTC' });
      out.push({ x: PAD_L + ((i / n) * (1 - 0.1) + 0.05) * innerW, label });
    }
    return out;
  }

  async function exportICS(includeHolidays: boolean) {
    exporting = true;
    exportStatus = '';
    exportError = '';
    try {
      const path = await desktopApi.ExportProjectICS(includeHolidays);
      exportStatus = `Exported to ${path}`;
    } catch (err: any) {
      if (!String(err).includes('export cancelled')) exportError = `Export failed: ${err}`;
    } finally {
      exporting = false;
    }
  }

</script>

<div class="min-h-screen bg-slate-950 text-slate-200">
  <header class="border-b border-slate-800 px-6 py-3 flex items-center justify-between">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('dashboard')}>
        &larr; Dashboard
      </Button>
      <h1 class="text-sm font-bold tracking-widest uppercase text-slate-50">Timeline</h1>
      {#if !loadFailed}
        <span class="text-xs text-slate-500">{t('timeline.events', { count: entries.length })}</span>
      {/if}
    </div>
    <div class="flex gap-2">
      <button
        onclick={() => exportICS(false)}
        disabled={exporting}
        class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-3 py-1 rounded"
      >
        Export iCal
      </button>
      <button
        onclick={() => exportICS(true)}
        disabled={exporting}
        class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-3 py-1 rounded"
      >
        Export iCal + holidays
      </button>
    </div>
  </header>

  <main class="p-6">
    {#if error}
      <p class="text-xs text-red-400 mb-3" role="alert">{error}</p>
    {/if}
    {#if holidayError}
      <p class="text-xs text-red-400 mb-3" role="alert">{holidayError}</p>
    {/if}
    {#if exportStatus}
      <p class="text-xs text-cyan-400 mb-3" role="status">{exportStatus}</p>
    {/if}
    {#if exportError}
      <p class="text-xs text-red-400 mb-3" role="alert">{exportError}</p>
    {/if}
    {#if moveStatus}
      <p class="text-xs text-cyan-400 mb-3" role="status">{moveStatus}</p>
    {/if}
    {#if moveError}
      <p class="text-xs text-red-400 mb-3" role="alert">{moveError}</p>
    {/if}

    {#if loading}
      <p class="text-sm text-slate-500">Loading timeline…</p>
    {:else if entries.length === 0}
      {#if !loadFailed}
        <p class="text-sm text-slate-500 text-center py-12">
          No dated events yet. Set project start/end dates, plan a sprint, or record a deployment to populate this view.
        </p>
      {/if}
    {:else}
      <div class="overflow-x-auto bg-slate-900 border border-slate-800 rounded p-3">
        {#snippet eventLabel(e: TimelineEntry, x: number, label: PlacedLabel | null)}
          <title>{e.title}, {isoDate(e.date)}</title>
          {#if label}
            {@const y = labelY(label)}
            {#if label.row > 0}
              <line x1={x} y1={label.side === 'above' ? STRIP_Y - 8 : STRIP_Y + STRIP_H + 8} x2={x} y2={y - 4}
                    style="stroke: rgb(var(--slate-600))" stroke-width="0.75" />
            {/if}
            <text x={x + LABEL_GAP} {y} font-size={LABEL_SIZE} style="fill: rgb(var(--slate-300))">{label.text}</text>
          {/if}
        {/snippet}
        <svg
          bind:this={timelineSvg}
          width={W}
          height={H}
          class="block"
          role="application"
          aria-label="Project timeline"
          onpointermove={updateDrag}
          onpointerup={finishDrag}
          onpointercancel={cancelDrag}
        >
          <!-- Strip background -->
          <rect x={PAD_L} y={STRIP_Y} width={innerW} height={STRIP_H}
                style="fill: rgb(var(--slate-800)); stroke: rgb(var(--slate-700))" stroke-width="0.5" />

          <!-- Axis ticks -->
          {#each ticks() as tick (tick.x)}
            <line x1={tick.x} y1={STRIP_Y - 4} x2={tick.x} y2={STRIP_Y + STRIP_H + 4}
                  style="stroke: rgb(var(--slate-500))" stroke-width="0.5" />
            <text x={tick.x} y={STRIP_Y + STRIP_H + 16}
                  font-size="9" style="fill: rgb(var(--slate-400))" text-anchor="middle">
              {tick.label}
            </text>
          {/each}

          <!-- Holidays: faint vertical stripes -->
          {#each stripHolidays as h (h.date)}
            {@const hx = xFor(h.date)}
            <line x1={hx} y1={STRIP_Y} x2={hx} y2={STRIP_Y + STRIP_H}
                  style="stroke: rgb(var(--orange-300))" stroke-width="1" stroke-dasharray="2 2" opacity="0.7" />
          {/each}

          <!-- Sprint ranges as bands -->
          {#each entries.filter((e) => e.kind === 'sprint_start' && e.end_date) as e (e.source_id + 'band')}
            {@const x1 = xFor(entryDisplayDate(e))}
            {@const x2 = xFor(entryDisplayEndDate(e)!)}
            <rect x={x1} y={STRIP_Y + 2} width={Math.max(2, x2 - x1)} height={STRIP_H - 4}
                  fill="#0e7490" opacity="0.45" rx="2" />
          {/each}

          <!-- Point events as ticks + alternating labels -->
          {#each entries as e, i (e.source_id + e.kind + e.date)}
            {@const key = entryKey(e)}
            {@const x = xFor(entryDisplayDate(e))}
            {@const editable = canMove(e)}
            {#if editable}
              <g
                role="button"
                tabindex="0"
                aria-label={`${e.title} ${isoDate(e.date)}`}
                style="cursor: {movingKey === key ? 'progress' : 'grab'}"
                onpointerdown={(event) => beginDrag(e, event)}
                onkeydown={(event) => handleEntryKey(e, event)}
              >
                <!-- No diamond-vs-circle branch here (unlike the non-editable
                     branch below): milestones are never Editable
                     (internal/timeline's tests pin this), so
                     this branch never actually renders one. If that ever
                     changes, a chart-sourced milestone would silently render
                     as a circle here -- add the same shape branch then. -->
                <line x1={x} y1={STRIP_Y - 8} x2={x} y2={STRIP_Y + STRIP_H + 8}
                      style="stroke: {kindColor(e)}" stroke-width="2" />
                <circle cx={x} cy={STRIP_Y + STRIP_H / 2} r="5"
                        style="fill: {kindColor(e)}; stroke: rgb(var(--slate-900))" stroke-width="1" />
                <circle cx={x} cy={STRIP_Y + STRIP_H / 2} r="8"
                        fill="transparent"
                        style="stroke: {movingKey === key ? 'rgb(var(--amber-400))' : 'rgb(var(--cyan-300))'}"
                        stroke-width="1" opacity="0.65" />
                {@render eventLabel(e, x, labels[i])}
              </g>
            {:else}
              <g>
                <line x1={x} y1={STRIP_Y - 8} x2={x} y2={STRIP_Y + STRIP_H + 8}
                      style="stroke: {kindColor(e)}" stroke-width="1.5" />
                {#if e.kind === 'milestone' && e.milestone_source === 'chart'}
                  <!-- Chart-sourced milestone: diamond, not the default circle,
                       so the distinction doesn't rely on color alone. -->
                  <polygon
                    points="{x},{STRIP_Y + STRIP_H / 2 - 4.5} {x + 4.5},{STRIP_Y + STRIP_H / 2} {x},{STRIP_Y + STRIP_H / 2 + 4.5} {x - 4.5},{STRIP_Y + STRIP_H / 2}"
                    style="fill: {kindColor(e)}; stroke: rgb(var(--slate-900))" stroke-width="1" />
                {:else}
                  <circle cx={x} cy={STRIP_Y + STRIP_H / 2} r="3.5"
                          style="fill: {kindColor(e)}; stroke: rgb(var(--slate-900))" stroke-width="1" />
                {/if}
                {@render eventLabel(e, x, labels[i])}
              </g>
              {/if}
          {/each}

          {#if dragging}
            {@const previewX = xFor(dragging.previewISO)}
            <line x1={previewX} y1={16} x2={previewX} y2={STRIP_Y + STRIP_H + 38}
                  style="stroke: rgb(var(--amber-400))" stroke-width="1" stroke-dasharray="4 3" />
            <text x={previewX + 5} y={14}
                  font-size="10" style="fill: rgb(var(--amber-400))">{dragging.previewISO}</text>
          {/if}
        </svg>
      </div>

      {#if hiddenLabels > 0}
        <p class="mt-3 text-xs text-slate-400">{t('timeline.hiddenLabels', { count: hiddenLabels })}</p>
      {/if}

      <!-- Holiday legend -->
      {#if stripHolidays.length > 0}
        <p class="mt-3 text-[10px] text-slate-500">
          <span class="inline-block w-2 h-2 align-middle"
                style="background: repeating-linear-gradient(0deg, rgb(var(--orange-300)) 0 2px, transparent 2px 4px)"></span>
          Dashed lines mark {stripHolidays.length} public holiday{stripHolidays.length === 1 ? '' : 's'} near this project's dates, for the project's country (set in Project Settings).
        </p>
      {/if}

      <!-- Detailed list below the strip -->
      <ul class="mt-6 divide-y divide-slate-800 border border-slate-800 rounded">
        {#each entries as e (e.source_id + e.kind + e.date)}
          <li class="px-3 py-2 flex items-center gap-3">
            {#if canMove(e)}
              <input
                type="date"
                value={isoDate(e.date)}
                disabled={movingKey !== ''}
                aria-label={`${e.title} date`}
                class="w-32 bg-slate-950 border border-slate-800 rounded px-2 py-1 text-[10px] font-mono text-slate-300 disabled:opacity-50"
                onchange={(event) => moveToTypedDate(e, event.currentTarget)}
              />
            {:else}
              <span class="text-[10px] font-mono text-slate-500 w-32">
                {isoDate(e.date)}
              </span>
            {/if}
            <span class="inline-block w-2 h-2 rounded-full" style="background:{kindColor(e)}"></span>
            <span class="text-xs text-slate-200 flex-1">{e.title}</span>
            <span class="text-[10px] text-slate-500 uppercase tracking-widest">{e.kind ? t(KIND_LABELS[e.kind]) : ''}{milestoneSourceLabel(e)}</span>
          </li>
        {/each}
      </ul>
    {/if}
  </main>
</div>
