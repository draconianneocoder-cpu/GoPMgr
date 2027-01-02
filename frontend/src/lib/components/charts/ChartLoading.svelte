<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { t } from '../../i18n/i18n.svelte';
  import { goto } from '../../session.svelte';
  import Button from '../Button.svelte';
  import ChartHeading from './ChartHeading.svelte';

  // Shown in place of a chart editor until its chart is read: an edit made
  // before that would go into an empty chart that the real one replaces
  // (REL-115).
  let { kind }: { kind: string } = $props();
</script>

<div class="min-h-screen bg-slate-950 text-slate-200">
  <header class="border-b border-slate-800 px-6 py-3 flex items-center gap-4">
    <Button variant="nav" onclick={() => goto('dashboard')}>{t('chart.dashboard')}</Button>
    <ChartHeading {kind} />
  </header>
  <p class="text-sm text-slate-500 text-center mt-12" role="status">{t('common.loading')}</p>
</div>
