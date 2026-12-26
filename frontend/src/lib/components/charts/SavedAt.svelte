<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later

When the chart was last saved. It keeps its space while it is empty: if the
toolbar moved after the first save, "Delete node" would stand where Save was,
and the second click of a double-click would hit it.
-->
<script lang="ts">
  let { at }: { at: Date | null } = $props();
</script>

<span
  class="inline-block min-w-28 whitespace-nowrap text-right text-[10px] text-slate-500 tabular-nums"
  title="Charts save automatically as you edit"
>
  {#if at}Saved {at.toLocaleTimeString()}{/if}
</span>
