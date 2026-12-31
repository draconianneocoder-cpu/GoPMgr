<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { normaliseReportPreflight, normaliseReportProfile, reportOptionsPayload, signatureMethodValue } from '../../desktop-dtos';
  import { desktopApi, type ChartSummary, type DocumentSummary } from '../../desktop-api';
  // ReportComposer lets a user assemble multiple documents into one
  // PDF "Project Plan" / "Status Pack" / etc. The user names the
  // report, picks which documents to include from the project, drags
  // them into the desired order, and clicks Export.
  //
  // Drag-and-drop is implemented with native HTML drag events rather
  // than a library — the list is small (typically < 25 entries) and
  // we don't need fancy animation.

  import { onMount } from 'svelte';
  import { goto } from '../../session.svelte';
  import { showToast } from '../../toast.svelte';
  import SignCertificateModal from '../SignCertificateModal.svelte';
  import Button from '../Button.svelte';
  import { t } from '../../i18n/i18n.svelte';
  import { localDateString } from '../../local-date';

  // A report section: a saved document (keyed by its ID) or a schedule
  // audit of one CPM chart (keyed "audit:<chart ID>"), which the report runs
  // when it is exported.
  interface ComposerItem {
    id: string;
    title: string;
    kind: string;
    audit?: ScheduleAuditSection;
  }

  let reportTitle = $state('Project Report');
  let subtitle = $state('');
  let available = $state<DocumentSummary[]>([]);
  let included = $state<ComposerItem[]>([]);
  let cpmCharts = $state<ChartSummary[]>([]);
  // The names of document kinds. Without them the stored kind is shown.
  let kindNames = $state.raw(new Map<string, string>());
  let descriptions = $state<Record<string, string>>({});
  let status = $state('');
  let failure = $state('');
  let checking = $state(false);
  let exporting = $state(false);
  let dragIndex = $state<number | null>(null);
  let showSignModal = $state(false);
  let pendingSignCertPath = $state('');
  let pendingGPGKeyID = $state('');
  let pendingSignatureMethod = $state<SignatureMethod>('pades');
  let profiles = $state<ReportProfile[]>([]);
  let profileID = $state('');
  let reportMode = $state<ReportMode>('draft');
  let preflight = $state<ReportPreflight | null>(null);

  onMount(async () => {
    try {
      const all = (await desktopApi.ListDocumentSummaries('')) ?? [];
      available = all;
	  profiles = ((await desktopApi.ListReportProfiles() ?? []).map(normaliseReportProfile)) ?? [];
    } catch (err: any) {
      status = `Could not load documents: ${err}`;
    }
    try {
      cpmCharts = (await desktopApi.ListChartSummaries('cpm')) ?? [];
    } catch {
      // Schedule audits are optional sections; documents stay usable.
      cpmCharts = [];
    }
    try {
      kindNames = new Map(((await desktopApi.ListDocumentKinds()) ?? []).map((d) => [d.kind, d.name]));
    } catch {
      // The stored kind is shown instead.
    }
  });

  // Only one check can be in flight. Edits invalidate its feedback but
  // cannot release the busy state until the backend call settles.
  let checkState: 'none' | 'current' | 'changed' = 'none';

  function inputsChanged() {
    preflight = null;
    if (checkState === 'none') return;
    checkState = included.length ? 'changed' : 'none';
    failure = '';
    status = included.length ? 'Report changed. Run preflight again.' : '';
  }

  function include(d: DocumentSummary) {
    if (included.find((x) => x.id === d.id)) return;
    included = [...included, { id: d.id, title: d.title, kind: d.kind }];
    inputsChanged();
  }

  function includeAudit(c: ChartSummary) {
    const id = `audit:${c.id}`;
    if (included.find((x) => x.id === id)) return;
    included = [...included, {
      id,
      title: t('composer.audit.title', { title: c.title }),
      kind: t('composer.audit.kind'),
      audit: { chart_id: c.id, reporting_date: localDateString(), profile: 'default' },
    }];
    inputsChanged();
  }

  function exclude(id: string) {
    included = included.filter((d) => d.id !== id);
    delete descriptions[id];
    inputsChanged();
  }

  function move(id: string, delta: -1 | 1) {
    const i = included.findIndex((d) => d.id === id);
    const j = i + delta;
    if (i < 0 || j < 0 || j >= included.length) return;
    const next = [...included];
    [next[i], next[j]] = [next[j], next[i]];
    included = next;
    inputsChanged();
  }

  function onDragStart(e: DragEvent, i: number) {
    dragIndex = i;
    e.dataTransfer?.setData('text/plain', String(i));
  }

  function onDragOver(e: DragEvent) {
    e.preventDefault();
  }

  function onDrop(e: DragEvent, target: number) {
    e.preventDefault();
    const src = dragIndex;
    dragIndex = null;
    if (src === null || src === target) return;
    const next = [...included];
    const [moved] = next.splice(src, 1);
    next.splice(target, 0, moved);
    included = next;
    inputsChanged();
  }

  function buildSections(): ReportSection[] {
    return included.map((d) => d.audit
      ? {
          document_id: '',
          title: d.title,
          description: descriptions[d.id] ?? '',
          schedule_audit: { ...d.audit },
        }
      : {
          document_id: d.id,
          title: d.title,
          description: descriptions[d.id] ?? '',
        });
  }

  function reportOptions() {
    return reportOptionsPayload({ profile_id: profileID, mode: reportMode });
  }

  async function runPreflight() {
    if (included.length === 0) {
      status = 'Add at least one section before preflight.';
      return;
    }
    checking = true;
    checkState = 'current';
    status = failure = '';
    preflight = null;
    try {
      const result = await desktopApi.PreflightCombinedReport(buildSections(), reportOptions());
      if (checkState !== 'current') return;
      preflight = normaliseReportPreflight(result);
      status = preflight.ready
        ? 'Preflight complete. No blocking findings for this report mode.'
        : 'Preflight found blocking findings. Review them before a certified export.';
    } catch (err: any) {
      if (checkState === 'current') failure = `Preflight failed: ${err}`;
    } finally {
      checking = false;
    }
  }

  async function exportReport() {
    if (included.length === 0) {
      status = 'Add at least one section before exporting.';
      return;
    }
    checkState = 'none';
    exporting = true;
    status = failure = '';
    try {
      const path = await desktopApi.ExportCombinedReportWithOptions(
        reportTitle,
        subtitle,
        buildSections(),
		reportOptions(),
      );
      status = `Report exported to ${path}`;
    } catch (err: any) {
      if (String(err).includes('export cancelled')) return;
      failure = `Export failed: ${err}`;
    } finally {
      exporting = false;
    }
  }

  async function exportSignedReport() {
    if (included.length === 0) {
      status = 'Add at least one section before exporting.';
      return;
    }
    let certPath = '';
    let gpgKeyID = '';
    let method: SignatureMethod = 'pades';
    try {
      const s = await desktopApi.GetSettings();
      if (s?.cert_path) certPath = s.cert_path;
      if (s?.gpg_key_id) gpgKeyID = s.gpg_key_id;
      if (s?.signature_method) method = signatureMethodValue(s.signature_method);
    } catch {}
    pendingSignCertPath = certPath;
    pendingGPGKeyID = gpgKeyID;
    pendingSignatureMethod = method;
    showSignModal = true;
  }

  async function handleSignedConfirm(options: SignatureExportOptions) {
    showSignModal = false;

    checkState = 'none';
    exporting = true;
    status = failure = '';
    try {
      if (options.method === 'pades') {
        const path = await desktopApi.ExportCombinedReportSigned(
          reportTitle,
          subtitle,
          buildSections(),
          options.cert_path,
          options.cert_password,
        );
        status = `PAdES signed report exported to ${path}`;
        showToast('PAdES signed combined report exported successfully', 'success');
      } else if (options.method === 'gpg') {
        const result = await desktopApi.ExportCombinedReportGnuPG(
          reportTitle,
          subtitle,
          buildSections(),
          options.gpg_key_id,
        );
        status = `Report exported to ${result.pdf_path}; GnuPG signature exported to ${result.signature_path}`;
        showToast('GnuPG detached report signature exported successfully', 'success');
      } else {
        const path = await desktopApi.ExportCombinedReport(
          reportTitle,
          subtitle,
          buildSections(),
        );
        status = `Report exported without digital signature to ${path}`;
        showToast('Combined report exported without digital signature', 'success');
      }
    } catch (err: any) {
      if (String(err).includes('export cancelled')) return;
      failure = `Export failed: ${err}`;
      showToast(`Export failed: ${err}`, 'error');
    } finally {
      exporting = false;
      pendingSignCertPath = '';
      pendingGPGKeyID = '';
    }
  }

  // Documents not yet in the report (so the picker only shows new ones).
  let remaining = $derived(
    available.filter((d) => !included.find((x) => x.id === d.id)),
  );
  let remainingAudits = $derived(
    cpmCharts.filter((c) => !included.find((x) => x.id === `audit:${c.id}`)),
  );
</script>

<div class="min-h-screen bg-slate-950 text-slate-200">
  <header class="border-b border-slate-800 px-6 py-3 flex items-center justify-between">
    <div class="flex items-center gap-4">
      <Button variant="nav" onclick={() => goto('dashboard')}>
        &larr; Dashboard
      </Button>
      <h1 class="text-sm font-bold tracking-widest uppercase text-slate-50">Combined Report</h1>
    </div>
    <div class="flex items-center gap-2">
      <button
        onclick={exportReport}
        disabled={exporting || checking || showSignModal || included.length === 0}
        class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-3 py-1 rounded"
      >
        {exporting ? 'Exporting...' : 'Export PDF'}
      </button>
      <button
        onclick={exportSignedReport}
        disabled={exporting || checking || showSignModal || included.length === 0}
        class="text-xs bg-emerald-800 hover:bg-emerald-700 disabled:opacity-50 text-white font-bold uppercase px-3 py-1 rounded"
        title="Choose PAdES, GnuPG, or no digital signature"
      >
        {exporting ? 'Exporting...' : 'Signature Options'}
      </button>
    </div>
  </header>

  <main class="p-6 space-y-6">
    {#if status}
      <p class="text-xs text-cyan-400" role="status">{status}</p>
    {/if}
    {#if failure}
      <p class="text-xs text-red-400 break-words" role="alert">{failure}</p>
    {/if}

    <section class="grid grid-cols-1 md:grid-cols-2 gap-4 max-w-3xl">
      <label class="block">
        <span class="text-xs font-semibold text-slate-500 uppercase">Report Title</span>
        <input
          bind:value={reportTitle}
          class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
        />
      </label>
      <label class="block">
        <span class="text-xs font-semibold text-slate-500 uppercase">Subtitle</span>
        <input
          bind:value={subtitle}
          placeholder="e.g. Q3 2026 Status Pack"
          class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
        />
      </label>
	  <label class="block">
		<span class="text-xs font-semibold text-slate-500 uppercase">Report profile</span>
		<select bind:value={profileID} onchange={inputsChanged} class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded">
		  <option value="">Use project industry baseline</option>
		  {#each profiles as profile (profile.id)}
			<option value={profile.id}>{profile.name}</option>
		  {/each}
		</select>
	  </label>
	  <label class="block">
		<span class="text-xs font-semibold text-slate-500 uppercase">Release readiness</span>
		<select bind:value={reportMode} onchange={inputsChanged} class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded">
		  <option value="draft">Draft (findings retained in report)</option>
		  <option value="management">Management review</option>
		  <option value="certified">Certified (block errors)</option>
		</select>
	  </label>
    </section>

	<div class="max-w-3xl flex items-center gap-3">
	  <button onclick={runPreflight} disabled={exporting || checking || included.length === 0} class="text-xs bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-3 py-2 rounded">Run preflight</button>
	  <p class="text-xs text-slate-500">Profiles are editable through the Custom selection option: include the documents and charts appropriate to your organization.</p>
	</div>
	{#if preflight}
	  <section class="max-w-3xl border border-slate-800 bg-slate-900 rounded p-3">
		<div class="text-xs font-bold text-slate-200">{preflight.profile.name} preflight</div>
		{#if preflight.issues.length === 0}
		  <p class="text-xs text-emerald-300 mt-2">No findings.</p>
		{:else}
		  <ul class="mt-2 space-y-1 text-xs">
			{#each preflight.issues as issue (issue)}
			  <li class={issue.severity === 'error' ? 'text-red-300' : 'text-amber-300'}>{issue.severity}: {issue.message}{issue.entity_id ? ` (${issue.entity_id})` : ''}</li>
			{/each}
		  </ul>
		{/if}
	  </section>
	{/if}

    <div class="grid grid-cols-1 lg:grid-cols-2 gap-6">
      <!-- Picker -->
      <section>
        <h2 class="text-xs font-bold tracking-widest uppercase text-slate-500 mb-3">
          Available documents ({remaining.length})
        </h2>
        {#if remaining.length === 0}
          <p class="text-xs text-slate-500">
            Every document in this project is already in the report, or the
            project has no documents yet.
          </p>
        {:else}
          <ul class="space-y-2">
            {#each remaining as d (d.id)}
              <li class="flex items-center justify-between p-3 bg-slate-900 border border-slate-800 rounded">
                <div>
                  <div class="font-bold text-slate-50 text-sm">{d.title}</div>
                  <div class="text-xs text-slate-500">{kindNames.get(d.kind) ?? d.kind} · v{d.version} · {d.status}</div>
                </div>
                <button
                  onclick={() => include(d)}
                  class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-1 rounded"
                >
                  Add →
                </button>
              </li>
            {/each}
          </ul>
        {/if}
      </section>

      <section>
        <h2 class="text-xs font-bold tracking-widest uppercase text-slate-500 mb-3">
          {t('composer.audits.title', { count: remainingAudits.length })}
        </h2>
        <p class="text-xs text-slate-500 mb-2">{t('composer.audits.help')}</p>
        {#if remainingAudits.length === 0}
          <p class="text-xs text-slate-500">{t('composer.audits.empty')}</p>
        {:else}
          <ul class="space-y-2">
            {#each remainingAudits as c (c.id)}
              <li class="flex items-center justify-between p-3 bg-slate-900 border border-slate-800 rounded">
                <div class="font-bold text-slate-50 text-sm">{t('composer.audit.title', { title: c.title })}</div>
                <button
                  onclick={() => includeAudit(c)}
                  aria-label={t('composer.audit.add', { title: c.title })}
                  class="text-xs bg-slate-800 hover:bg-slate-700 px-3 py-1 rounded"
                >
                  {t('composer.add')}
                </button>
              </li>
            {/each}
          </ul>
        {/if}
      </section>

      <!-- Included with drag-and-drop ordering -->
      <section>
        <h2 class="text-xs font-bold tracking-widest uppercase text-slate-500 mb-3">
          Sections in report ({included.length})
        </h2>
        {#if included.length === 0}
          <p class="text-xs text-slate-500">
            Add documents from the left. Drag handles to reorder.
          </p>
        {:else}
          <ol class="space-y-2">
            {#each included as d, i (d.id)}
              <li
                draggable="true"
                ondragstart={(e) => onDragStart(e, i)}
                ondragover={onDragOver}
                ondrop={(e) => onDrop(e, i)}
                class="p-3 bg-slate-900 border border-slate-800 rounded cursor-move"
              >
                <div class="flex items-start justify-between gap-2">
                  <div class="flex-1 min-w-0">
                    <div class="font-bold text-slate-50 text-sm">
                      <span class="text-cyan-400 mr-2">{i + 1}.</span>
                      {d.title}
                    </div>
                    <div class="text-xs text-slate-500 mb-2">{kindNames.get(d.kind) ?? d.kind}</div>
                    {#if d.audit}
                      <div class="grid grid-cols-2 gap-2 mb-2">
                        <label class="text-xs text-slate-500">
                          {t('audit.profile')}
                          <select bind:value={d.audit.profile} onchange={inputsChanged} class="w-full mt-1 bg-slate-950 border border-slate-800 p-1 text-xs rounded">
                            <option value="default">{t('audit.profile.default')}</option>
                            <option value="dcma-style">{t('audit.profile.dcma')}</option>
                          </select>
                        </label>
                        <label class="text-xs text-slate-500">
                          {t('audit.statusDate')}
                          <input type="date" bind:value={d.audit.reporting_date} oninput={inputsChanged} title={t('audit.statusDate.hint')} class="w-full mt-1 bg-slate-950 border border-slate-800 p-1 text-xs rounded" />
                        </label>
                      </div>
                    {/if}
                    <input
                      placeholder="Section intro (optional, one line)"
                      aria-label={t('report.sectionIntro', { section: d.title })}
                      value={descriptions[d.id] ?? ''}
                      oninput={(e) => {
                        descriptions[d.id] = e.currentTarget.value;
                        inputsChanged();
                      }}
                      class="w-full bg-slate-950 border border-slate-800 p-1 text-xs rounded focus:border-cyan-500 outline-none"
                    />
                  </div>
                  <div class="flex flex-col gap-1 items-end">
                    <button onclick={() => move(d.id, -1)} class="text-slate-500 hover:text-cyan-400 text-xs px-2" aria-label="Move up">▲</button>
                    <button onclick={() => move(d.id, 1)} class="text-slate-500 hover:text-cyan-400 text-xs px-2" aria-label="Move down">▼</button>
                    <Button variant="remove" class="text-xs px-2" onclick={() => exclude(d.id)} aria-label="Remove">×</Button>
                  </div>
                </div>
              </li>
            {/each}
          </ol>
        {/if}
      </section>
    </div>
  </main>

  <SignCertificateModal
    bind:open={showSignModal}
    certPath={pendingSignCertPath}
    method={pendingSignatureMethod}
    gpgKeyID={pendingGPGKeyID}
    onConfirm={handleSignedConfirm}
  />
</div>
