// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, waitFor, fireEvent } from '@testing-library/svelte';

import ReportComposer from './ReportComposer.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

let app: Record<string, ReturnType<typeof vi.fn>>;

beforeEach(() => {
  app = {
    ListDocumentSummaries: vi.fn(async () => []),
    ListReportProfiles: vi.fn(async () => []),
  };
  desktopApiMock.current = app;
});

afterEach(() => {
  vi.restoreAllMocks();
});

// Added 2026-08-19 alongside migrating the header "&larr; Dashboard" nav
// link (previously a raw <button>) to the `nav` Button variant — see
// Button.svelte's `nav` branch comment (tier-3 deferred file, closed this
// cycle). This file previously had zero test coverage entirely, not just
// for this button. Not independently fault-seeded on this file — relies
// on Button.test.ts's single shared seed; this file's own query resolving
// is proven by the assertion passing rather than throwing.
describe('ReportComposer migrated header "&larr; Dashboard" button', () => {
  it('Button variant="nav"', async () => {
    const { getByText } = render(ReportComposer);
    await waitFor(() => expect(app.ListDocumentSummaries).toHaveBeenCalled());

    const btn = getByText('← Dashboard');
    expect(btn.className.split(/\s+/).filter(Boolean).sort()).toEqual(
      'text-xs text-slate-400 hover:text-cyan-400 disabled:opacity-50'.split(/\s+/).sort(),
    );
  });
});

describe('ReportComposer document kinds', () => {
  it('names the kind of a document as the Dashboard does', async () => {
    app.ListDocumentSummaries = vi.fn(async () => [{ id: 'doc-1', title: 'Kickoff', kind: 'charter_word', version: 1, status: 'draft' }]);
    app.ListDocumentKinds = vi.fn(async () => [{ kind: 'charter_word', name: 'Project Charter' }]);
    const { findByText } = render(ReportComposer);
    expect(await findByText(/^Project Charter · v1 · draft$/)).toBeInTheDocument();
  });
});

describe('ReportComposer schedule audits', () => {
  it('exports an audit section with no document ID, and allows signing it', async () => {
    app.ListChartSummaries = vi.fn(async () => [{ id: 'chart-1', title: 'Master schedule', kind: 'cpm' }]);
    app.ListDocumentSummaries = vi.fn(async () => [{ id: 'doc-1', title: 'Charter', kind: 'charter_word', version: 1, status: 'draft' }]);
    app.ExportCombinedReportWithOptions = vi.fn(async () => '/tmp/report.pdf');
    const { getByRole, findByRole, getByLabelText } = render(ReportComposer);

    await fireEvent.click(await findByRole('button', { name: 'Add a schedule audit of Master schedule' }));
    await fireEvent.change(getByLabelText('Thresholds'), { target: { value: 'dcma-style' } });
    await fireEvent.input(getByLabelText('Status date'), { target: { value: '2026-06-15' } });
    // Signed exports include schedule audits since 2026-11-18.
    expect((getByRole('button', { name: 'Signature Options' }) as HTMLButtonElement).disabled).toBe(false);

    await fireEvent.click(getByRole('button', { name: 'Export PDF' }));
    await waitFor(() => expect(app.ExportCombinedReportWithOptions).toHaveBeenCalled());
    const sections = app.ExportCombinedReportWithOptions.mock.calls[0][2];
    expect(sections).toEqual([{
      document_id: '',
      title: 'Schedule audit: Master schedule',
      description: '',
      schedule_audit: { chart_id: 'chart-1', reporting_date: '2026-06-15', profile: 'dcma-style' },
    }]);
  });
});

describe('ReportComposer preflight', () => {
  // The check gives one finding per recommended document that is missing: the
  // same code, without an ID. As list keys they stopped the page from updating.
  it('lists every finding and lets the report be exported', async () => {
    app.ListDocumentSummaries = vi.fn(async () => [{ id: 'doc-1', title: 'Charter', kind: 'charter_word', version: 1, status: 'draft' }]);
    app.PreflightCombinedReport = vi.fn(async () => ({
      ready: true,
      profile: { id: 'industry', name: 'Construction', required_documents: [], recommended_documents: [], recommended_charts: [] },
      issues: [
        { severity: 'warning', code: 'recommended_document_missing', message: 'Recommended profile document is not included: risk_register' },
        { severity: 'warning', code: 'recommended_document_missing', message: 'Recommended profile document is not included: wbs' },
      ],
    }));
    const { getByRole, findByRole, findByText, queryByText } = render(ReportComposer);
    await fireEvent.click(await findByRole('button', { name: 'Add →' }));
    await fireEvent.click(getByRole('button', { name: 'Run preflight' }));

    expect(await findByText(/not included: risk_register/)).toBeInTheDocument();
    expect(await findByText(/not included: wbs/)).toBeInTheDocument();
    expect(getByRole('button', { name: 'Export PDF' })).toBeEnabled();

    // A check that was refused does not leave the findings of the last one.
    app.PreflightCombinedReport = vi.fn(async () => { throw new Error('the report was not checked'); });
    await fireEvent.click(getByRole('button', { name: 'Run preflight' }));
    expect(await findByRole('alert')).toHaveTextContent('the report was not checked');
    expect(queryByText(/not included: wbs/)).toBeNull();
  });
});

describe('ReportComposer refusals', () => {
  // The check and the export can wait a long time for another large task and
  // can then be refused, for example for lack of memory.
  it('checks one report at a time and announces why a check or an export was refused', async () => {
    let refuse!: (reason: Error) => void;
    app.ListDocumentSummaries = vi.fn(async () => [{ id: 'doc-1', title: 'Charter', kind: 'charter_word', version: 1, status: 'draft' }]);
    app.PreflightCombinedReport = vi.fn(() => new Promise((_, reject) => (refuse = reject)));
    app.ExportCombinedReportWithOptions = vi.fn(async () => { throw new Error('the report was not made: too large'); });
    const { getByRole, findByRole, queryByRole } = render(ReportComposer);
    await fireEvent.click(await findByRole('button', { name: 'Add →' }));

    await fireEvent.click(getByRole('button', { name: 'Run preflight' }));
    expect(getByRole('button', { name: 'Run preflight' })).toBeDisabled();
    expect(getByRole('button', { name: 'Export PDF' })).toBeDisabled();
    refuse(new Error('the report was not checked: too large'));
    expect(await findByRole('alert')).toHaveTextContent('the report was not checked: too large');

    await fireEvent.click(getByRole('button', { name: 'Export PDF' }));
    await waitFor(() => expect(getByRole('alert')).toHaveTextContent('the report was not made: too large'));

    app.ExportCombinedReportWithOptions = vi.fn(async () => '/tmp/report.pdf');
    await fireEvent.click(getByRole('button', { name: 'Export PDF' }));
    expect(await findByRole('status')).toHaveTextContent('Report exported to /tmp/report.pdf');
    expect(queryByRole('alert')).toBeNull();
  });
});

it('keeps edited sections through queue refusals and only announces readiness for the current inputs', async () => {
  app.ListDocumentSummaries = vi.fn(async () => [{ id: 'doc-1', title: 'Charter', kind: 'charter_word' }]);
  const ready = { ready: true, profile: { name: 'Construction' }, issues: [] };
  let finish!: (value: typeof ready) => void;
  const busy = 'Waiting tasks would exceed the 8 MiB input limit. Try again after another task starts or is cancelled.';
  const oversized = 'This request exceeds the 8 MiB input limit. Reduce its size and try again.';
  app.PreflightCombinedReport = vi.fn()
    .mockImplementationOnce(() => new Promise((resolve) => (finish = resolve)))
    .mockRejectedValueOnce(new Error(busy))
    .mockRejectedValueOnce(new Error(oversized))
    .mockResolvedValue(ready);
  const { getByRole, findByRole, queryByRole, getByPlaceholderText, queryByText } = render(ReportComposer);
  await fireEvent.click(await findByRole('button', { name: 'Add →' }));
  const check = getByRole('button', { name: 'Run preflight' });
  const intro = getByPlaceholderText(/Section intro/);
  await fireEvent.click(check);
  await fireEvent.input(intro, { target: { value: 'Updated scope' } });
  finish(ready);
  await waitFor(() => expect(check).toBeEnabled());
  expect(queryByText(/Preflight complete/)).toBeNull();
  expect(getByRole('status')).toHaveTextContent(/run preflight again/i);

  for (const reason of [busy, oversized]) {
    await fireEvent.click(check);
    expect(await findByRole('alert')).toHaveTextContent(reason);
    expect(intro).toHaveValue('Updated scope');
    expect(check).toBeEnabled();
  }
  await fireEvent.input(intro, { target: { value: 'Scope' } });
  await fireEvent.click(check);
  expect(await findByRole('status')).toHaveTextContent(/Preflight complete/);
  expect(queryByRole('alert')).toBeNull();
  expect(app.PreflightCombinedReport.mock.lastCall?.[0]).toEqual([
    { document_id: 'doc-1', title: 'Charter', description: 'Scope' },
  ]);
  await fireEvent.change(getByRole('combobox', { name: /Release readiness/ }), { target: { value: 'certified' } });
  expect(queryByText(/Preflight complete/)).toBeNull();
  expect(queryByText('Construction preflight')).toBeNull();
  let refuse!: (error: Error) => void;
  app.PreflightCombinedReport.mockImplementationOnce(() => new Promise((_, reject) => (refuse = reject)));
  await fireEvent.click(check);
  await fireEvent.input(intro, { target: { value: 'Revised' } });
  expect(check).toBeDisabled();
  refuse(new Error(busy));
  await waitFor(() => expect(check).toBeEnabled());
  expect(queryByRole('alert')).toBeNull();
  await fireEvent.click(getByRole('button', { name: 'Remove' }));
  expect(queryByRole('status')).toBeNull();
});
