<!--
SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
SPDX-License-Identifier: GPL-3.0-or-later
-->
<script lang="ts">
  import UnsavedChangesDialog from './lib/components/UnsavedChangesDialog.svelte';
  import ChartConflictDialog from './lib/components/ChartConflictDialog.svelte';
  import ChartConflictRoute from './lib/components/ChartConflictRoute.svelte';
  import { desktopApi } from './lib/desktop-api';
  import { desktopRuntime } from './lib/desktop-runtime';
  import { onMount, type Component } from 'svelte';
  import {
    session,
    navigation,
    goto,
    leaveProject,
    lockPage,
    cancelNavigation,
  } from './lib/session.svelte';
  import { NativeCloseController, installNativeCloseGuard } from './lib/native-close';
  import { applyTheme, readCachedTheme, rememberTheme } from './lib/theme';
  import { autosave } from './lib/autosave.svelte';
  import { keepTypedText } from './lib/exact-typing';
  import { heavyWork } from './lib/heavy-work.svelte';
  import { pageExit, pageFailure } from './lib/page-failure.svelte';
  import { t } from './lib/i18n/i18n.svelte';
  import { showToast } from './lib/toast.svelte';
  import { shouldAutoCheckForUpdates } from './lib/update-gate';

  import ToastContainer from './lib/components/ToastContainer.svelte';
  import HeavyWorkNotice from './lib/components/HeavyWorkNotice.svelte';
  import PageFailureNotice from './lib/components/PageFailureNotice.svelte';
  import Button from './lib/components/Button.svelte';

  // Set once an automatic update check has run since the user signed in, so
  // that it runs once per sign-in. Signing out clears it with
  // session.updateStatus: the next user has their own setting.
  let autoUpdateCheckedThisSession = false;

  // On sign-in, load the user's app settings to apply the UI theme and the
  // auto-save interval; on sign-out, revert to the dark default and stop
  // auto-save (the login screen is always dark with no editors open).
  $effect(() => {
    if (session.user) {
      const cachedTheme = readCachedTheme(session.user.username);
      if (cachedTheme) applyTheme(cachedTheme);

      desktopApi.GetAppInfo().then((info) => {
        const theme = applyTheme(info?.settings?.app_theme);
        rememberTheme(theme, session.user?.username);
        autosave.setInterval(info?.settings?.auto_save_seconds ?? 0);

        // Opt-in only (see AppSettings.svelte's toggle); a fresh
        // install/settings file defaults this to false. This check
        // itself never downloads or installs anything -- it only
        // populates session.updateStatus so a small notice can point
        // the user at Settings, where the actual download is always a
        // separate, explicit click.
        if (shouldAutoCheckForUpdates(info?.settings, autoUpdateCheckedThisSession)) {
          autoUpdateCheckedThisSession = true;
          desktopApi.CheckLatestVersion()
            .then((status) => {
              session.updateStatus = status;
              if (status?.update_available && !status.error) {
                showToast(`GoPMgr ${status.latest} is available — see Application Settings to update.`, 'info');
              }
            })
            .catch(() => {
              // Silent: matches update.CheckLatest's own fail-closed,
              // non-blocking design -- a network hiccup on launch must
              // never interrupt the user.
            });
        }
      }).catch(() => {});
    } else {
      applyTheme('dark');
      autosave.setInterval(0);
      autoUpdateCheckedThisSession = false;
    }
  });

  type RouteComponentModule = { default: Component<any> };
  type RouteLoader = () => Promise<RouteComponentModule>;

  const routeLoaders: Record<string, RouteLoader> = {
    login: () => import('./lib/components/auth/Login.svelte'),
    create_account: () => import('./lib/components/auth/CreateAccount.svelte'),
    recovery_reset: () => import('./lib/components/auth/RecoveryReset.svelte'),
    project_picker: () => import('./lib/components/project/ProjectPicker.svelte'),
    portfolio: () => import('./lib/components/project/Portfolio.svelte'),
    app_settings: () => import('./lib/components/AppSettings.svelte'),
    admin_panel: () => import('./lib/components/admin/AdminPanel.svelte'),
    help: () => import('./lib/components/HelpGuide.svelte'),
    dashboard: () => import('./lib/components/project/Dashboard.svelte'),
    charts: () => import('./lib/components/project/ChartFallback.svelte'),
    wbs: () => import('./lib/components/charts/WBSEditor.svelte'),
    network: () => import('./lib/components/charts/NetworkEditor.svelte'),
    pert: () => import('./lib/components/charts/PERTEditor.svelte'),
    cpm: () => import('./lib/components/charts/CPMEditor.svelte'),
    gantt: () => import('./lib/components/charts/GanttEditor.svelte'),
    fishbone: () => import('./lib/components/charts/FishboneEditor.svelte'),
    cause_effect: () => import('./lib/components/charts/CauseEffectEditor.svelte'),
    workflow: () => import('./lib/components/charts/WorkflowEditor.svelte'),
    activity: () => import('./lib/components/charts/ActivityEditor.svelte'),
    raci: () => import('./lib/components/charts/RACIEditor.svelte'),
    swot: () => import('./lib/components/charts/SWOTEditor.svelte'),
    stakeholder: () => import('./lib/components/charts/StakeholderEditor.svelte'),
    matrix: () => import('./lib/components/charts/MatrixEditor.svelte'),
    risk_matrix: () => import('./lib/components/charts/RiskMatrixEditor.svelte'),
    line: () => import('./lib/components/charts/LineEditor.svelte'),
    bar: () => import('./lib/components/charts/BarEditor.svelte'),
    pie: () => import('./lib/components/charts/PieEditor.svelte'),
    pareto: () => import('./lib/components/charts/ParetoEditor.svelte'),
    burnup: () => import('./lib/components/charts/BurnUpEditor.svelte'),
    burndown: () => import('./lib/components/charts/BurnDownEditor.svelte'),
    cumulative_flow: () => import('./lib/components/charts/CumulativeFlowEditor.svelte'),
    control: () => import('./lib/components/charts/ControlChartEditor.svelte'),
    charter: () => import('./lib/components/documents/CharterEditor.svelte'),
    documents: () => import('./lib/components/documents/CharterEditor.svelte'),
    report_composer: () => import('./lib/components/documents/ReportComposer.svelte'),
    kanban: () => import('./lib/components/agile/KanbanBoard.svelte'),
    backlog: () => import('./lib/components/agile/Backlog.svelte'),
    sprints: () => import('./lib/components/agile/SprintList.svelte'),
    dora: () => import('./lib/components/agile/DORADashboard.svelte'),
    sigma_dashboard: () => import('./lib/components/sigma/SigmaWorkspace.svelte'),
    sigma_project: () => import('./lib/components/sigma/SigmaProjectView.svelte'),
    launchpad: () => import('./lib/components/project/ProjectLaunchpad.svelte'),
    stakeholders: () => import('./lib/components/project/StakeholderManager.svelte'),
    catalog: () => import('./lib/components/project/ProcurementCatalog.svelte'),
    timeline: () => import('./lib/components/project/TimelineView.svelte'),
    project_settings: () => import('./lib/components/project/ProjectSettings.svelte'),
    scenario_chart: () => import('./lib/components/project/ScenarioChartEditor.svelte'),
  };

  let RouteComponent = $state<Component<any> | null>(null);
  let routeProps = $state<Record<string, unknown>>({});
  // Set only when the page itself could not be loaded: its message takes the
  // page's place, which would drop the unsaved text of a page that works.
  let routeError = $state('');
  const exit = $derived(pageExit());
  let routeToken = 0;
  let nativeClose: NativeCloseController | null = null;
  let nativeCloseLocked = $state(false);
  let unlockPage: (() => void) | null = null;

  // For a failure of the app, not the page. It waits to be dismissed, though
  // five newer messages push it out: without the close guard, for example,
  // closing the window asks nothing.
  const UNTIL_DISMISSED = 24 * 60 * 60 * 1000;
  function reportAppFailure(message: string): void {
    showToast(message, { type: 'error', duration: UNTIL_DISMISSED });
  }

  function cancelPendingNavigation(): void {
    if (nativeClose) {
      nativeClose.cancel();
      return;
    }
    cancelNavigation();
  }

  function setNativeCloseInteractionLocked(locked: boolean): void {
    nativeCloseLocked = locked;
    unlockPage?.();
    unlockPage = locked ? lockPage() : null;
  }

  // Human-readable names for each view, used by the screen-reader route
  // announcer below. Navigation swaps the whole screen with no page reload,
  // so without this a screen-reader user gets no signal that the view changed.
  const VIEW_LABELS: Record<string, string> = {
    login: 'Sign in',
    create_account: 'Create account',
    recovery_reset: 'Recovery reset',
    project_picker: 'Open project',
    portfolio: 'Portfolio',
    app_settings: 'App settings',
    admin_panel: 'Admin panel',
    help: 'Help',
    dashboard: 'Project dashboard',
    charts: 'Chart saved',
    launchpad: 'New project',
    wbs: 'Work breakdown structure',
    network: 'Network diagram',
    pert: 'PERT chart',
    cpm: 'Critical path',
    gantt: 'Gantt chart',
    fishbone: 'Fishbone diagram',
    cause_effect: 'Cause and effect diagram',
    workflow: 'Workflow diagram',
    activity: 'Activity diagram',
    raci: 'RACI matrix',
    swot: 'SWOT matrix',
    stakeholder: 'Stakeholder chart',
    matrix: 'Matrix diagram',
    risk_matrix: 'Risk matrix',
    line: 'Line chart',
    bar: 'Bar chart',
    pareto: 'Pareto chart',
    pie: 'Pie chart',
    burnup: 'Burn-up chart',
    burndown: 'Burn-down chart',
    cumulative_flow: 'Cumulative flow diagram',
    control: 'Control chart',
    charter: 'Project charter',
    documents: 'Documents',
    report_composer: 'Report composer',
    kanban: 'Kanban board',
    backlog: 'Backlog',
    sprints: 'Sprints',
    dora: 'DORA metrics',
    sigma_dashboard: 'Six Sigma workspace',
    sigma_project: 'Six Sigma project',
    stakeholders: 'Stakeholder manager',
    catalog: 'Reusable suppliers and items',
    timeline: 'Timeline',
    project_settings: 'Project settings',
    scenario_chart: 'Scenario chart',
  };

  function viewLabel(view: string): string {
    return VIEW_LABELS[view] ?? view.replace(/_/g, ' ');
  }

  // An aria-live region only announces *subsequent* mutations, not its
  // initial content, so this stays silent on first paint and speaks the
  // destination on every navigation — without stealing focus from views
  // that autofocus their own first field (Login, Create account).
  const routeAnnouncement = $derived(viewLabel(session.view));

  function propsForView(view: string): Record<string, unknown> {
    if (view === 'launchpad') {
      return {
        onCreated: (p: ProjectMeta, projectPath?: string) => {
          session.project = p;
          session.projectPath = projectPath ?? null;
          goto('dashboard');
        },
        onCancel: () => goto('project_picker'),
      };
    }
    return {};
  }

  $effect(() => {
    const view = session.view;
    const loader = routeLoaders[view];
    void pageFailure.reopened;
    routeProps = propsForView(view);
    routeError = '';
    // The message was about the page that closes here.
    pageFailure.clear();

    if (!loader) {
      RouteComponent = null;
      return;
    }

    const token = ++routeToken;
    RouteComponent = null;
    loader()
      .then((mod) => {
        if (token === routeToken) {
          RouteComponent = mod.default;
        }
      })
      .catch((err) => {
        if (token === routeToken) {
          routeError = String(err?.message ?? err);
          RouteComponent = null;
        }
      });
  });

  // On first mount, wire the native menu and check whether a user is already
  // signed in (the Go side keeps state across `wails dev` HMR cycles).
  onMount(() => {
    // Native menu items (built in Go) emit these events; turn them into
    // navigation through the typed Wails event adapter.
    const rt = desktopRuntime;
    const stopEvents: Array<() => void> = [];
    stopEvents.push(rt.EventsOn('menu:new-project', () => {
      if (session.user) goto('launchpad');
    }));
    stopEvents.push(rt.EventsOn('menu:open-project', () => {
      if (session.user) goto('project_picker');
    }));
    stopEvents.push(rt.EventsOn('menu:settings', () => {
      if (session.user && session.project) goto('project_settings');
    }));
    stopEvents.push(rt.EventsOn('menu:close-project', async () => {
      if (!session.project) return;
      leaveProject('portfolio', async () => {
        try {
          await desktopApi.CloseProject();
          session.project = null;
          session.projectPath = null;
          return true;
        } catch (err: any) {
          reportAppFailure(`Could not close project: ${err?.message ?? err}`);
          return false;
        }
      });
    }));
    stopEvents.push(rt.EventsOn('menu:dashboard', () => {
      if (session.user) goto('portfolio');
    }));
    stopEvents.push(rt.EventsOn('menu:app-settings', () => {
      if (session.user) goto('app_settings');
    }));
    stopEvents.push(rt.EventsOn('menu:help', () => {
      if (session.user) goto('help');
    }));
    const app = desktopApi;
    nativeClose = new NativeCloseController({
      app,
      reportError: reportAppFailure,
      setInteractionLocked: setNativeCloseInteractionLocked,
    });
    stopEvents.push(installNativeCloseGuard(rt, app, nativeClose, reportAppFailure));

    void desktopApi.CurrentUser().then((u) => {
      if (u) {
        session.user = u;
        goto('portfolio');
      }
    }).catch(() => {
      // No active session — stay on login.
    });

    return () => {
      setNativeCloseInteractionLocked(false);
      stopEvents.forEach((stop) => stop());
    };
  });
</script>

<svelte:document onfocusincapture={keepTypedText} />

{#if routeError}
  <div class="min-h-screen bg-slate-950 text-slate-200 flex items-center justify-center p-4">
    <div class="text-center space-y-4">
      <p class="text-sm text-red-400 break-words" role="alert">{t('pageFailure.loadFailed', { error: routeError })}</p>
      <div class="flex flex-wrap justify-center gap-2">
        <Button variant="primary" size="compact" onclick={() => (pageFailure.reopened += 1)}>{t('common.tryAgain')}</Button>
        {#if exit}
          <Button variant="secondary" size="compact" onclick={() => goto(exit)}>{t(`pageFailure.exit.${exit}`)}</Button>
        {/if}
      </div>
    </div>
  </div>
{:else if RouteComponent}
  <ChartConflictRoute component={RouteComponent} props={routeProps} />
{:else if routeLoaders[session.view]}
  <div class="min-h-screen bg-slate-950 text-slate-400 flex items-center justify-center">
    <div class="flex items-center gap-3" role="status" aria-live="polite">
      <span
        class="h-4 w-4 rounded-full border-2 border-slate-700 border-t-cyan-400 animate-spin"
        aria-hidden="true"
      ></span>
      <p class="text-xs uppercase tracking-widest">Loading</p>
    </div>
  </div>
{:else}
  <!-- Safety fallback: all known views are in routeLoaders above. This
       branch is only reached if session.view is set to an unrecognised
       string, which should not happen in normal operation. -->
  <div class="min-h-screen bg-slate-950 text-slate-200 flex items-center justify-center">
    <div class="text-center space-y-4">
      <p class="text-sm text-slate-500" role="alert">
        Unknown view. Please navigate back to the dashboard.
      </p>
      <button
        onclick={() => goto('dashboard')}
        class="text-xs bg-cyan-700 hover:bg-cyan-800 text-white font-bold uppercase px-3 py-2 rounded"
      >
        Back to dashboard
      </button>
    </div>
  </div>
  {/if}

<!-- Screen-reader route announcer: names the current view on navigation. -->
<div class="sr-only" role="status" aria-live="polite" aria-atomic="true">
  {routeAnnouncement}
</div>

<ToastContainer />

<!-- The notices stay at the bottom of the window but have their own place at the
     end of the page, so that whatever they cover can be scrolled clear of them.
     The unsaved-changes prompt covers a page failure, but not a waiting task:
     its save may be what waits. -->
<div class={['pointer-events-none sticky bottom-0 w-fit max-w-sm', navigation.pending && !heavyWork.shown ? 'z-40' : 'z-[9998]']}>
  <PageFailureNotice />
  <HeavyWorkNotice />
</div>

{#if nativeCloseLocked}
  <div class="fixed inset-0 z-[60] bg-slate-950/75" aria-hidden="true"></div>
{/if}

<UnsavedChangesDialog onCancel={cancelPendingNavigation} />
<ChartConflictDialog />
