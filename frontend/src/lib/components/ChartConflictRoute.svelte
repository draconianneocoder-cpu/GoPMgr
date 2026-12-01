<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { onDestroy, untrack, type Component } from 'svelte';
  import { session } from '../session.svelte';
  import { chartConflict, clearChartConflict, leaveChartConflict } from '../chart-conflict.svelte';

  // ChartConflictRoute renders App's current view so the chart conflict
  // prompt (ChartConflictDialog) can act on it: Reload opens the editor
  // again. A conflict belongs to the chart that had it, so opening another
  // view or chart closes the prompt; when App unmounts the route, saves the
  // old editor still has queued are dropped too (chart-conflict.svelte.ts).
  // The epoch changes only when an editor is destroyed: the router can keep
  // one mounted while the chart changes, and its saves must still go out.
  let { component: View, props = {} }: { component: Component<any>; props?: Record<string, unknown> } = $props();

  // A different view component replaces the editor. Whether App passes
  // through its loading state in between depends on when it renders, so the
  // swap itself drops the old editor's queued saves. This runs before the
  // new view is created, so the new editor takes the new epoch; the first
  // run is the route's own mount.
  let shown: Component<any> | null = null;
  $effect.pre(() => {
    const next = View;
    untrack(() => {
      if (shown !== null && shown !== next) leaveChartConflict();
      shown = next;
    });
  });

  $effect(() => {
    void session.view;
    void session.editingId;
    // Closing the prompt is a reset in response to navigation, not
    // derived state.
    untrack(clearChartConflict);
  });
  // App unmounts the route while it loads the next view.
  onDestroy(leaveChartConflict);
</script>

{#key chartConflict.reloads}
  <View {...props} />
{/key}
