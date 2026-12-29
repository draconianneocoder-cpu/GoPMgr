<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { t } from '../../i18n/i18n.svelte';
  import { phaseIndex, sigmaPhases } from './phases';

  // `phase` is where the project is, `viewed` is the phase on screen. Only the
  // tollgate moves the project; the bar opens a phase it has reached.
  let {
    phase,
    viewed,
    onview,
  }: {
    phase: string;
    viewed: string;
    onview: (id: string) => void;
  } = $props();

  let reached = $derived(phaseIndex(phase));
</script>

<nav class="w-full bg-slate-900 border-b border-slate-800 px-6 py-3" aria-label={t('sigma.phases')}>
  <ol class="flex items-center max-w-5xl mx-auto">
    {#each sigmaPhases as step, index (step.id)}
      {@const finished = index < reached}
      {@const current = index === reached}
      <li class={['flex items-center', index > 0 && 'flex-1']}>
        {#if index > 0}
          <span class={['flex-1 h-0.5 mx-2', index <= reached ? 'bg-emerald-600' : 'bg-slate-800']} aria-hidden="true"></span>
        {/if}
        <button
          type="button"
          disabled={index > reached}
          aria-current={step.id === viewed ? 'step' : undefined}
          onclick={() => onview(step.id)}
          class={[
            'flex items-center gap-2 rounded px-2 py-1.5 text-xs font-bold uppercase tracking-wider border-b-2',
            step.id === viewed ? 'border-cyan-500' : 'border-transparent enabled:hover:bg-slate-800',
            finished ? 'text-emerald-400' : current ? 'text-cyan-400' : 'text-slate-500',
          ]}
        >
          <span
            class={[
              'w-6 h-6 rounded-full flex items-center justify-center font-mono',
              finished ? 'bg-emerald-700 text-white' : current ? 'bg-cyan-700 text-white' : 'border border-slate-700',
            ]}
            aria-hidden="true"
          >{finished ? '✓' : index + 1}</span>
          {step.label}
          <span class="sr-only">
            {finished ? t('sigma.phase.finished') : current ? t('sigma.phase.current') : t('sigma.phase.notReached')}
          </span>
        </button>
      </li>
    {/each}
  </ol>
</nav>
