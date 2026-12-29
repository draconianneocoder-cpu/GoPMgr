<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  // The heading of a chart editor: the kind of chart, and the name under which
  // the Dashboard lists this one.
  let { kind, name }: { kind: string; name?: string } = $props();
</script>

<h1 class="text-sm font-bold tracking-widest uppercase text-slate-50">{kind}</h1>
{#if name && name !== kind}
  <span class="max-w-64 truncate text-sm text-slate-300" title={name}>{name}</span>
{/if}
