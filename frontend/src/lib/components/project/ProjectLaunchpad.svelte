<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import { desktopApi } from '../../desktop-api';
  // ProjectLaunchpad replaces the old "name + description" inline
  // form in ProjectPicker. Four-step wizard:
  //
  //   1. Industry tile selection      (Business / Admin / Engineering / Software / Construction / Custom)
  //   2. Sub-category (industry-aware list)
  //   3. Methodology (recommended set for the industry; user can override)
  //   4. Name + description + calendar policy + seed-artifact checkboxes
  //
  // On submit calls CreateProjectFromLaunchpad. The seed list shown
  // in step 4 comes from the backend's zen-go evaluation, so adding
  // a new industry/methodology row to the JDM auto-extends the GUI
  // suggestions.

  import { onDestroy, onMount, tick } from 'svelte';
  import { createDraftGuard } from '../../draft-guard';
  import { t } from '../../i18n/i18n.svelte';
  import { METHODOLOGIES } from '../../methodologies';
  import Button from '../Button.svelte';
  import { holdPage, session } from '../../session.svelte';
  import RecoveryCodesGate from '../auth/RecoveryCodesGate.svelte';
  import { recoveryGateNeeded, type RecoveryGate } from '../../recovery-gate';

  // Props — Launchpad can be opened from ProjectPicker; on close we
  // notify the parent so it can refresh its list.
  let {
    onCreated,
    onCancel,
  }: {
    onCreated: (project: ProjectMeta, projectPath?: string) => void;
    onCancel: () => void;
  } = $props();

  type Step = 1 | 2 | 3 | 4;
  const STEPS: { id: Step; label: string }[] = [
    { id: 1, label: 'Industry' },
    { id: 2, label: 'Focus' },
    { id: 3, label: 'Method' },
    { id: 4, label: 'Setup' },
  ];
  let step = $state<Step>(1);

  // Focus management: each step swaps out its content, which would otherwise
  // strand keyboard / screen-reader focus on <body>. On every step change we
  // move focus to the new step's heading so the change is announced and Tab
  // resumes from a sensible place. Skip the very first render so opening the
  // wizard does not yank focus unexpectedly.
  let headingEl = $state<HTMLElement>();
  let stepInitialised = false;
  $effect(() => {
    void step;
    void blank;
    if (!stepInitialised) {
      stepInitialised = true;
      return;
    }
    tick().then(() => headingEl?.focus());
  });

  // Selections
  let industry = $state('');
  let subCategory = $state('');
  let methodology = $state('');
  let name = $state('');
  let description = $state('');
  // Used as they are when the policies cannot be loaded, so they must be a
  // pair the backend accepts.
  let countryCode = $state('US');
  let timeZone = $state('America/New_York');
  let calendarPolicies = $state<CalendarPolicy[]>([]);
  let calendarsChecked = $state(false);
  const computerZone = Intl.DateTimeFormat().resolvedOptions().timeZone;

  // Seed picker state
  let suggestedSeeds = $state<string[]>([]);
  let seedsChecked = $state<Record<string, boolean>>({});

  let busy = $state(false);
  let error = $state('');
  // "Start with a blank project" skips the wizard: name and description
  // only, created by CreateProject with the calendar and time zone below, and
  // no starter artifacts.
  let blank = $state(false);
  let created = $state(false);
  // Saving would mean creating the project, which the leave prompt cannot do:
  // it may need choices and recovery codes first.
  const draftGuard = createDraftGuard(
    () => (created ? '' : name + description).trim(),
    async () => false,
    () => t('launchpad.leave'),
    () => busy,
  );
  onDestroy(() => draftGuard.close());
  // Set when creating needs recovery codes (or acceptance) first.
  let gate = $state<RecoveryGate | null>(null);
  let calendarError = $state('');

  let canContinue = $derived(
    (step === 1 && industry !== '') ||
      (step === 2 && subCategory !== '') ||
      (step === 3 && methodology !== ''),
  );

  const INDUSTRIES = [
    { id: 'business',       label: 'Business',       blurb: 'Marketing, sales, finance, HR, operations.' },
    { id: 'administration', label: 'Administration', blurb: 'Legal, public sector, executive support, facilities.' },
    { id: 'engineering',    label: 'Engineering',    blurb: 'R&D, civil, mechanical, electrical, manufacturing.' },
    { id: 'software',       label: 'Software',       blurb: 'Web, mobile, AI/ML, DevOps, game dev.' },
    { id: 'construction',   label: 'Construction',   blurb: 'Residential, commercial, infrastructure, renovation.' },
    { id: 'custom',         label: 'Custom',         blurb: 'Blank slate — pick everything yourself.' },
  ];

  const SUB_CATEGORIES: Record<string, string[]> = {
    business:       ['Marketing', 'Sales', 'Finance', 'HR', 'Operations'],
    administration: ['Legal', 'Public Sector', 'Executive Support', 'Facility Management'],
    engineering:    ['R&D', 'Civil', 'Mechanical', 'Electrical', 'Manufacturing'],
    software:       ['Web Dev', 'Mobile App', 'AI/ML', 'DevOps', 'Game Dev'],
    construction:   ['Residential', 'Commercial', 'Infrastructure', 'Renovation'],
    custom:         ['General'],
  };

  onMount(async () => {
    draftGuard.arm();
    try {
      calendarPolicies = ((await desktopApi.ListCalendarPolicies()) ?? []).map((policy) => ({ ...policy, time_zones: policy.time_zones ?? [] }));
      // A time zone belongs to one country's policy, so the computer's zone
      // chooses the calendar too.
      const start =
        calendarPolicies.find((policy) => policy.time_zones.includes(computerZone)) ??
        calendarPolicies.find((policy) => policy.country_code === countryCode) ??
        calendarPolicies[0];
      if (start) {
        countryCode = start.country_code;
        timeZone = startingZone(start.time_zones);
      } else {
        calendarError = 'No business-calendar policies are available.';
      }
    } catch (err: any) {
      calendarError = `Could not load business-calendar policies: ${err}`;
    } finally {
      calendarsChecked = true;
    }
  });

  function timeZonesFor(country: string): string[] {
    return calendarPolicies.find((policy) => policy.country_code === country)?.time_zones ?? [];
  }

  // The computer's own zone when the country offers it, otherwise the
  // policy's first zone, which is also its documented default.
  function startingZone(zones: string[]): string {
    return zones.includes(computerZone) ? computerZone : (zones[0] ?? '');
  }

  function updateCalendarPolicy() {
    const allowed = timeZonesFor(countryCode);
    // Preserve an explicit choice when it remains valid.
    if (!allowed.includes(timeZone)) timeZone = startingZone(allowed);
  }

  function calendarName(): string {
    return calendarPolicies.find((policy) => policy.country_code === countryCode)?.name ?? countryCode;
  }

  // When the user finishes step 3, ask the backend (zen-go) for the
  // recommended seed list and check them all by default.
  async function loadSeeds() {
    busy = true;
    error = '';
    try {
      const seeds = (await desktopApi.LaunchpadEvaluate(industry, methodology)) ?? [];
      suggestedSeeds = seeds;
      const next: Record<string, boolean> = {};
      for (const s of seeds) next[s] = true;
      seedsChecked = next;
    } catch (err: any) {
      error = `Could not load seed suggestions: ${err}`;
      suggestedSeeds = [];
    } finally {
      busy = false;
    }
  }

  // The created project and its file, for the parent to show.
  type Created = { project: ProjectMeta; path: string };

  // Creating a project also opens it, so the page is held until the session
  // can name it: after Cancel, the dashboard would open by itself later.
  async function createWith(work: () => Promise<Created | null>) {
    if (busy) return;
    const made = await holdPage(work);
    if (!made) return;
    draftGuard.disarm();
    onCreated(made.project, made.path);
  }

  async function createFromSetup(): Promise<Created | null> {
    busy = true;
    error = '';
    gate = await recoveryGateNeeded();
    if (gate) {
      busy = false;
      return null;
    }
    try {
      const seeds = suggestedSeeds.filter((s) => seedsChecked[s]);
      const res = await desktopApi.CreateProjectFromLaunchpad(
        name,
        description,
        industry,
        subCategory,
        methodology,
        countryCode,
        timeZone,
        seeds,
      );
      return { project: res.project, path: res.path };
    } catch (err: any) {
      // The backend can fail after it made the project. A retry would then
      // make a second copy.
      const made = /project created but (.*)/s.exec(String(err?.message ?? err));
      if (made) {
        created = true;
        error = `Project created, but ${made[1]}. Open it from the project list.`;
        // The backend may have opened it in place of the project that the
        // session names. Close it, so nothing is saved into the wrong one.
        session.project = null;
        session.projectPath = null;
        await desktopApi.CloseProject();
        return null;
      }
      // The backend refuses when codes changed since the check; ask again.
      gate = await recoveryGateNeeded();
      if (!gate) error = `Create failed: ${err}`;
      return null;
    } finally {
      busy = false;
    }
  }

  function next() {
    if (step === 3) {
      void loadSeeds();
    }
    if (step < 4) step = (step + 1) as Step;
  }

  async function createBlankProject(): Promise<Created | null> {
    busy = true;
    error = '';
    gate = await recoveryGateNeeded();
    if (gate) {
      busy = false;
      return null;
    }
    let file: ProjectFile;
    try {
      file = await desktopApi.CreateProject(name.trim(), description, countryCode, timeZone);
    } catch (err: any) {
      // The backend refuses when codes changed since the check; ask again.
      gate = await recoveryGateNeeded();
      if (!gate) error = `Create failed: ${err}`;
      busy = false;
      return null;
    }
    // The project exists now, so a failure from here on must not offer to
    // create it again (a retry would make a second copy).
    try {
      return { project: await desktopApi.OpenProject(file.path), path: file.path };
    } catch (err: any) {
      created = true;
      error = `Project created, but it could not be opened: ${err}. Open it from the project list.`;
      return null;
    } finally {
      busy = false;
    }
  }

  function prev() {
    if (step > 1) step = (step - 1) as Step;
  }

  function selectIndustry(id: string) {
    if (industry === id) return;
    industry = id;
    subCategory = '';
    methodology = '';
  }

  function methodologyLabel(): string {
    return METHODOLOGIES[industry]?.find((item) => item.id === methodology)?.label ?? methodology;
  }

  function industryLabel(): string {
    return INDUSTRIES.find((item) => item.id === industry)?.label ?? industry;
  }

  // Pretty labels for seed strings the backend returns.
  const SEED_LABELS: Record<string, string> = {
    kanban:                   'Kanban board (default 4 columns)',
    backlog:                  '3 placeholder backlog items',
    sprint1:                  'Sprint 1 in planning state',
    wbs:                      'Work Breakdown Structure (empty root)',
    cpm:                      'CPM schedule (empty)',
    fishbone:                 'Fishbone (root-cause) diagram',
    control:                  'Control chart',
    pareto:                   'Pareto chart',
    cumulative_flow:          'Cumulative Flow diagram',
    swot:                     'SWOT matrix',
    charter:                  'Project Charter document',
    plan_word:                'Project Plan document',
    statement_of_work:        'Statement of Work',
    scope_statement:          'Scope Statement',
    risk_register:            'Risk Register',
    communication_plan:       'Communication Plan',
    status_report:            'Initial Status Report',
    stakeholder_analysis_doc: 'Stakeholder Analysis',
  };
  function seedLabel(s: string): string {
    return SEED_LABELS[s] ?? s;
  }

</script>

<div class="min-h-screen bg-slate-950 text-slate-200 flex flex-col">
  <header class="border-b border-slate-800 px-6 py-3 flex items-center justify-between">
    <h1 class="text-sm font-bold tracking-widest uppercase text-slate-50">
      {blank ? 'New Blank Project' : `New Project · Step ${step} of 4`}
    </h1>
    <Button variant="nav" onclick={() => { draftGuard.disarm(); onCancel(); }}>
      Cancel
    </Button>
  </header>

  {#if !blank}
  <ol
    aria-label="Project creation progress"
    class="grid grid-cols-4 border-b border-slate-800 bg-slate-950"
  >
    {#each STEPS as item (item.id)}
      <li
        aria-current={item.id === step ? 'step' : undefined}
        class="border-t-2 px-3 py-2 text-center text-[11px] font-semibold uppercase tracking-wider
          {item.id <= step ? 'border-cyan-500 text-slate-200' : 'border-slate-800 text-slate-500'}"
      >
        <span class="mr-1 text-slate-500">{item.id}.</span>{item.label}
      </li>
    {/each}
  </ol>
  {/if}

  <main class="flex-1 p-8 max-w-5xl mx-auto w-full">
    {#if error}
      <p class="text-xs text-red-400 mb-3" role="alert">{error}</p>
    {/if}
    {#if calendarError}
      <p class="text-xs text-red-400 mb-3" role="alert">{calendarError}</p>
    {/if}

    {#if blank}
      <h2 bind:this={headingEl} tabindex="-1" class="text-lg font-bold mb-2 outline-none">Start with a blank project</h2>
      <p class="text-xs text-slate-400 mb-6">
        No starter charts or documents.
        {#if calendarsChecked}
          It uses the {calendarName()} business calendar and the {timeZone} time zone.
        {/if}
        You can change the calendar, time zone, industry, and method later in Project Settings.
      </p>
      <form
        class="max-w-xl space-y-4"
        onsubmit={(e) => {
          e.preventDefault();
          if (name.trim() && !busy && !created && calendarsChecked) void createWith(createBlankProject);
        }}
      >
        <label class="block">
          <span class="text-xs text-slate-500 uppercase">Project name</span>
          <input
            bind:value={name}
            required
            class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
          />
        </label>
        <label class="block">
          <span class="text-xs text-slate-500 uppercase">Description</span>
          <textarea
            bind:value={description}
            rows="2"
            class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
          ></textarea>
        </label>
        <div class="flex items-center justify-between">
          <Button variant="nav" onclick={() => (blank = false)}>← Back to the guided setup</Button>
          <button
            type="submit"
            disabled={busy || created || !calendarsChecked || !name.trim()}
            class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-4 py-2 rounded"
          >{busy ? 'Creating…' : 'Create blank project'}</button>
        </div>
      </form>
      {#if gate}
        <div class="mt-4">
          <RecoveryCodesGate
            variant={gate}
            onready={() => { gate = null; void createWith(createBlankProject); }}
            oncancel={() => (gate = null)}
          />
        </div>
      {/if}
    {:else if step === 1}
      <h2 bind:this={headingEl} tabindex="-1" class="text-lg font-bold mb-6 outline-none">What kind of project is this?</h2>
      <div class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
        {#each INDUSTRIES as ind (ind.id)}
          <button
            onclick={() => selectIndustry(ind.id)}
            aria-pressed={industry === ind.id}
            class="p-5 bg-slate-900 hover:bg-slate-800 border rounded-lg text-left
              {industry === ind.id ? 'border-cyan-500 ring-1 ring-cyan-500/30' : 'border-slate-800'}"
          >
            <div class="text-base font-bold text-slate-50">{ind.label}</div>
            <p class="text-xs text-slate-500 mt-1">{ind.blurb}</p>
          </button>
        {/each}
      </div>
      <p class="mt-6 text-xs text-slate-500">
        Want an empty project instead?
        <button type="button" onclick={() => (blank = true)} class="text-cyan-400 hover:text-cyan-300 underline">Start with a blank project</button>
      </p>
    {:else if step === 2}
      <h2 bind:this={headingEl} tabindex="-1" class="text-lg font-bold mb-6 outline-none">
        Narrow it down (<span class="text-cyan-400">{industryLabel()}</span>)
      </h2>
      <div class="grid grid-cols-2 md:grid-cols-3 gap-3">
        {#each SUB_CATEGORIES[industry] ?? [] as sub (sub)}
          <button
            onclick={() => { subCategory = sub; }}
            aria-pressed={subCategory === sub}
            class="p-4 bg-slate-900 hover:bg-slate-800 border rounded text-left text-sm
              {subCategory === sub ? 'border-cyan-500 ring-1 ring-cyan-500/30' : 'border-slate-800'}"
          >
            {sub}
          </button>
        {/each}
      </div>
    {:else if step === 3}
      <h2 bind:this={headingEl} tabindex="-1" class="text-lg font-bold mb-6 outline-none">
        Which methodology fits best?
      </h2>
      <div class="grid grid-cols-1 md:grid-cols-3 gap-4">
        {#each METHODOLOGIES[industry] ?? [] as m (m.id)}
          <button
            onclick={() => { methodology = m.id; }}
            aria-pressed={methodology === m.id}
            class="p-5 bg-slate-900 hover:bg-slate-800 border rounded-lg text-left
              {methodology === m.id ? 'border-cyan-500 ring-1 ring-cyan-500/30' : 'border-slate-800'}"
          >
            <div class="text-base font-bold text-slate-50">{m.label}</div>
            <p class="text-xs text-slate-500 mt-1">{m.blurb}</p>
          </button>
        {/each}
      </div>
    {:else}
      <h2 bind:this={headingEl} tabindex="-1" class="text-lg font-bold mb-6 outline-none">Project details &amp; starter artifacts</h2>

      <section class="mb-6 rounded-lg border border-slate-800 bg-slate-900/60 p-4" aria-labelledby="blueprint-heading">
        <h3 id="blueprint-heading" class="text-xs font-bold uppercase tracking-widest text-slate-500 mb-3">
          Project blueprint
        </h3>
        <dl class="grid grid-cols-1 gap-3 text-sm sm:grid-cols-3">
          <div>
            <dt class="text-[11px] uppercase text-slate-500">Industry</dt>
            <dd class="mt-1 text-slate-100">{industryLabel()}</dd>
          </div>
          <div>
            <dt class="text-[11px] uppercase text-slate-500">Focus</dt>
            <dd class="mt-1 text-slate-100">{subCategory}</dd>
          </div>
          <div>
            <dt class="text-[11px] uppercase text-slate-500">Method</dt>
            <dd class="mt-1 text-slate-100">{methodologyLabel()}</dd>
          </div>
        </dl>
      </section>

      <div class="grid grid-cols-1 md:grid-cols-3 gap-4 mb-6">
        <label class="block">
          <span class="text-xs text-slate-500 uppercase">Project name</span>
          <input
            bind:value={name}
            class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
            required
          />
        </label>
        <label class="block">
          <span class="text-xs text-slate-500 uppercase">Business calendar policy</span>
          <select
            bind:value={countryCode}
            onchange={updateCalendarPolicy}
            class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded"
          >
            {#each calendarPolicies as policy (policy.country_code)}
              <option value={policy.country_code}>{policy.name}</option>
            {/each}
          </select>
        </label>
        <label class="block">
          <span class="text-xs text-slate-500 uppercase">Schedule and chart time zone</span>
          <select
            bind:value={timeZone}
            class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded"
          >
            {#each timeZonesFor(countryCode) as zone (zone)}
              <option value={zone}>{zone}</option>
            {/each}
          </select>
        </label>
      </div>
      <label class="block mb-6">
        <span class="text-xs text-slate-500 uppercase">Description</span>
        <textarea
          bind:value={description}
          rows="2"
          class="w-full mt-1 bg-slate-900 border border-slate-800 p-2 rounded focus:border-cyan-500 outline-none"
        ></textarea>
      </label>

      <div class="mb-6">
        <h3 class="text-xs font-bold uppercase tracking-widest text-slate-500 mb-2">
          Starter artifacts (suggested for {industryLabel()} + {methodologyLabel()})
        </h3>
        {#if busy && suggestedSeeds.length === 0}
          <p class="text-xs text-slate-500" role="status" aria-live="polite">Loading recommendations…</p>
        {:else if suggestedSeeds.length === 0}
          <p class="text-xs text-slate-500">
            No suggestions for this combination — you'll start with an empty project.
          </p>
        {:else}
          <ul class="space-y-1">
            {#each suggestedSeeds as s (s)}
              <li>
                <label class="flex items-center gap-2 text-sm">
                  <input
                    type="checkbox"
                    bind:checked={seedsChecked[s]}
                    class="accent-cyan-500"
                  />
                  <span>{seedLabel(s)}</span>
                </label>
              </li>
            {/each}
          </ul>
        {/if}
      </div>

      <div class="flex items-center justify-between">
        <Button variant="nav" onclick={prev}>
          ← Back
        </Button>
        <button
          onclick={() => createWith(createFromSetup)}
          disabled={busy || created || !name || !countryCode || !timeZone}
          class="text-xs bg-cyan-700 hover:bg-cyan-800 disabled:opacity-50 text-white font-bold uppercase px-4 py-2 rounded"
        >
          {busy ? 'Creating…' : 'Create project'}
        </button>
      </div>
      {#if gate}
        <div class="mt-4">
          <RecoveryCodesGate
            variant={gate}
            onready={() => { gate = null; void createWith(createFromSetup); }}
            oncancel={() => (gate = null)}
          />
        </div>
      {/if}
    {/if}

    {#if step < 4 && !blank}
      <div class="mt-8 flex items-center justify-between border-t border-slate-800 pt-5">
        {#if step > 1}
          <Button variant="nav" onclick={prev}>
            ← Back
          </Button>
        {:else}
          <span></span>
        {/if}
        <button
          onclick={next}
          disabled={!canContinue || busy}
          class="rounded bg-cyan-700 px-4 py-2 text-xs font-bold uppercase text-white
            hover:bg-cyan-800 disabled:cursor-not-allowed disabled:opacity-50"
        >
          {step === 3 && busy ? 'Loading…' : 'Continue'}
        </button>
      </div>
    {/if}
  </main>
</div>
