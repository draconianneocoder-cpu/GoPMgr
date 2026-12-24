<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->

<!-- Stands in for a form whose stored data could not be read. A blank form
     would replace that data when saved. -->
<script lang="ts">
  import Button from '../Button.svelte';
  import { t } from '../../i18n/i18n.svelte';

  let { what, error, onretry }: { what: string; error: string; onretry: () => void } = $props();
</script>

<div class="rounded border border-red-900/70 bg-red-950/30 p-3 text-xs text-red-200" role="alert">
  <p class="mb-2">{t('sigma.load.failed', { what, error })}</p>
  <Button variant="secondary" size="sm" onclick={onretry}>{t('sigma.load.retry')}</Button>
</div>
