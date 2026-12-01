<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  // Test-only view: a chart editor reduced to one save through a chart
  // writer, so a test can swap it in for another view and check that the
  // new editor's saves still go out (ChartConflictDialog.test.ts).
  import { createChartWriter } from '../charts/chart-document';

  // read returns the stored chart when the save runs, as an editor that
  // opened it then would hold.
  // label is the button text, passed in so this harness holds no interface
  // text of its own (hardcoded-text.test.ts).
  let { read, label }: { read: () => ChartRecord; label: string } = $props();
  const writer = createChartWriter();
  let result = $state('');

  async function save() {
    try {
      await writer.saveChart(() => ({ ...read(), data: '{"probe":true}' }));
      result = 'saved';
    } catch (err) {
      result = `failed: ${err}`;
    }
  }
</script>

<button onclick={save}>{label}</button>
<p>{result}</p>
