<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  // What a chart editor says about its last action: news in the usual colour,
  // and a failure as an alert, so a failed save never looks like a success.
  let { status = '', failure }: { status?: string; failure: string } = $props();
</script>

{#if failure}
  <p class="text-xs text-red-400 mb-2" role="alert">{failure}</p>
{/if}
{#if status}
  <p class="text-xs text-cyan-400 mb-2" role="status" aria-live="polite">{status}</p>
{/if}
