<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script module lang="ts">
  // What the test sets before the page opens, and what the page stored.
  export const page = { damaged: false, saved: [] as string[] };
</script>

<script lang="ts">
  // A page with one edited box and a list that Svelte cannot draw when two
  // entries have one key, as the pages of REL-64 to REL-66 had.
  import { onDestroy } from 'svelte';
  import { autosave } from '../../autosave.svelte';

  let entries = $state(page.damaged ? ['same', 'same'] : ['one']);
  let text = $state('');
  const words = { notes: 'Notes', break: 'Break' };
  onDestroy(autosave.register(() => text, () => { page.saved.push(text); }));
</script>

<input aria-label={words.notes} bind:value={text} />
<button onclick={() => (entries = ['same', 'same'])}>{words.break}</button>
<ul>{#each entries as entry (entry)}<li>{entry}</li>{/each}</ul>
