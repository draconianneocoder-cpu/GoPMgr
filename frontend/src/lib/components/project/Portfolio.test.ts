// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, waitFor } from '@testing-library/svelte';

import Portfolio from './Portfolio.svelte';
import { session } from '../../session.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

afterEach(() => {
  cleanup();
  session.user = null;
});

function setApp(overrides: Record<string, ReturnType<typeof vi.fn>> = {}) {
  const app = {
    ProjectsOverview: vi.fn(async () => []),
    RecoveryCodeStatus: vi.fn(async () => ({ unused: 8, total: 8, legacy: false, encryption_ready: true })),
    ...overrides,
  };
  desktopApiMock.current = app;
  return app;
}

// Regression test for the portfolio/dashboard naming collision (design
// critique, 2026-08-17): this screen's own heading used to read "Portfolio
// dashboard" -- the same word ("dashboard") the nav tab pointing to it
// used, while a completely separate per-project view was also informally
// called "dashboard". This is the heading half of that collision;
// AppHeader.test.ts covers the nav label half.
describe('Portfolio', () => {
  // Every sign-in lands here, so this is where users are told that an
  // administrator opened their data (ADR-004).
  it('shows the notice of administrator access first', async () => {
    session.user = { username: 'bob', display_name: 'Bob', data_dir: '', created_at: '', last_login: '', is_admin: false };
    setApp({
      MyDataAccessNotices: vi.fn(async () => [
        { id: 3, occurred_at: '2026-10-02T10:00:00Z', actor: 'alice', username: 'bob', action: 'admin_access', detail: 'Ticket 3' },
      ]),
    });
    const { findByRole } = render(Portfolio);
    const notice = await findByRole('region', { name: 'An administrator opened your data' });
    expect(notice.textContent).toContain('Reason: Ticket 3');
  });

  it('headings the screen "Portfolio", not "Portfolio dashboard"', async () => {
    session.user = { username: 'alice', display_name: 'Alice', data_dir: '', created_at: '', last_login: '', is_admin: false };
    const app = setApp();
    const { getByRole, queryByText } = render(Portfolio);
    await waitFor(() => expect(app.ProjectsOverview).toHaveBeenCalled());
    expect(getByRole('heading', { name: 'Portfolio', level: 1 })).toBeTruthy();
    expect(queryByText('Portfolio dashboard')).toBeNull();
  });

  it('renders exact portfolio money strings without JavaScript arithmetic', async () => {
    session.user = { username: 'alice', display_name: 'Alice', data_dir: '', created_at: '', last_login: '', is_admin: false };
    const app = setApp({
      RunPortfolioAnalytics: vi.fn(async () => ({
        project_count: 2,
        evm_project_count: 1,
        evm_unavailable_project_count: 1,
        as_of_date: '2026-08-21',
		currency_code: 'USD',
        total_budgeted_cost: '92233720368547758.07',
        total_committed_cost: '92233720368547758.08',
        total_actual_cost: '-92233720368547758.08',
        total_earned_value: '0.01',
        total_planned_value: '0.01',
        remaining: '-0.01',
        schedule_performance_index: 1,
        cost_performance_index: -0.5,
        schedule_performance_index_defined: true,
        cost_performance_index_defined: true,
      })),
    });
    const { getByRole, getByText } = render(Portfolio);
    await waitFor(() => expect(app.ProjectsOverview).toHaveBeenCalled());
    await fireEvent.click(getByRole('button', { name: 'Run rollup' }));

    await waitFor(() => expect(app.RunPortfolioAnalytics).toHaveBeenCalledOnce());
    expect(getByText('92,233,720,368,547,758.07')).toBeTruthy();
    expect(getByText('92,233,720,368,547,758.08')).toBeTruthy();
    expect(getByText('-0.01')).toBeTruthy();
    expect(getByText('-92,233,720,368,547,758.08')).toBeTruthy();
		expect(getByText('Reporting currency: USD')).toBeTruthy();
    // The status date counts through the end of that day.
    expect(getByText(/Through the end of 2026-08-21 \(UTC\)/)).toBeTruthy();
  });

	// REL-89. Also when nothing else is left to add up.
	it.each([
		[2, 1, '1 project could not be read, so no total here includes it.'],
		[0, 3, '3 projects could not be read, so no total here includes them.'],
		[2, 0, null],
	])('with %i projects read and %i unreadable, the rollup says %s', async (read, unreadable, notice) => {
		session.user = { username: 'alice', display_name: 'Alice', data_dir: '', created_at: '', last_login: '', is_admin: false };
		const app = setApp({
			RunPortfolioAnalytics: vi.fn(async () => ({
				project_count: read,
				unreadable_project_count: unreadable,
				evm_project_count: 0,
				evm_unavailable_project_count: read,
				as_of_date: '2026-08-21',
				currency_code: read ? 'USD' : '',
				total_budgeted_cost: '100.00',
				total_committed_cost: '0.00',
				total_actual_cost: '0.00',
				total_earned_value: '0.00',
				total_planned_value: '0.00',
				remaining: '100.00',
				schedule_performance_index: 0,
				cost_performance_index: 0,
				schedule_performance_index_defined: false,
				cost_performance_index_defined: false,
			})),
		});
		const { findByText, getByRole, queryByText } = render(Portfolio);
		await waitFor(() => expect(app.ProjectsOverview).toHaveBeenCalled());
		await fireEvent.click(getByRole('button', { name: 'Run rollup' }));
		await findByText('Remaining');
		if (notice) expect(queryByText(notice)).toBeTruthy();
		else expect(queryByText(/could not be read/)).toBeNull();
	});

	it('uses the index flag, so a zero SPI with a positive plan is 0.00 and an undefined CPI is n/a', async () => {
		session.user = { username: 'alice', display_name: 'Alice', data_dir: '', created_at: '', last_login: '', is_admin: false };
		const app = setApp({
			RunPortfolioAnalytics: vi.fn(async () => ({
				project_count: 1,
				evm_project_count: 1,
				evm_unavailable_project_count: 0,
				as_of_date: '2026-08-21',
				currency_code: 'USD',
				total_budgeted_cost: '100.00',
				total_committed_cost: '0.00',
				total_actual_cost: '40.00',
				total_earned_value: '0.00',
				total_planned_value: '100.00',
				remaining: '100.00',
				schedule_performance_index: 0,
				cost_performance_index: 0,
				schedule_performance_index_defined: true,
				cost_performance_index_defined: false,
			})),
		});
		const { getByRole, getByText } = render(Portfolio);
		await waitFor(() => expect(app.ProjectsOverview).toHaveBeenCalled());
		await fireEvent.click(getByRole('button', { name: 'Run rollup' }));
		await waitFor(() => expect(app.RunPortfolioAnalytics).toHaveBeenCalledOnce());
		expect(getByText('SPI').parentElement?.textContent).toContain('0.00');
		expect(getByText('CPI').parentElement?.textContent).toContain('n/a');
	});

	it('shows a mixed-currency refusal without retaining a prior rollup', async () => {
		session.user = { username: 'alice', display_name: 'Alice', data_dir: '', created_at: '', last_login: '', is_admin: false };
		const app = setApp({
			RunPortfolioAnalytics: vi.fn(async () => {
				throw new Error('portfolio analytics cannot combine EUR and USD reporting currencies because foreign exchange conversion is not implemented');
			}),
		});
		const { getByRole, getByText, queryByText } = render(Portfolio);
		await waitFor(() => expect(app.ProjectsOverview).toHaveBeenCalled());
		await fireEvent.click(getByRole('button', { name: 'Run rollup' }));

		await waitFor(() => expect(getByText(/cannot combine EUR and USD reporting currencies/)).toBeTruthy());
		expect(queryByText('Reporting currency: USD')).toBeNull();
	});

  // The import keeps at most 10,000 rows; a larger file must say so rather
  // than present the first rows as the whole file.
  it.each([
    [true, true],
    [false, false],
  ])('shows the truncation notice only for a truncated import (truncated=%s)', async (truncated, shown) => {
    session.user = { username: 'alice', display_name: 'Alice', data_dir: '', created_at: '', last_login: '', is_admin: false };
    const app = setApp({
      ImportDatasetForAnalysis: vi.fn(async () => ({ columns: ['a'], rows: [[1], [2]], truncated })),
    });
    const { getByRole, findByRole, queryByText } = render(Portfolio);
    await waitFor(() => expect(app.ProjectsOverview).toHaveBeenCalled());
    await fireEvent.click(getByRole('button', { name: 'Import data file' }));

    await findByRole('table', { name: 'Imported data preview' });
    expect(queryByText('The file has more rows than this. Only the first 2 were read.') !== null).toBe(shown);
  });

  it('shows an import error with no stale preview', async () => {
    session.user = { username: 'alice', display_name: 'Alice', data_dir: '', created_at: '', last_login: '', is_admin: false };
    const app = setApp({
      ImportDatasetForAnalysis: vi.fn(async () => {
        throw new Error('analytics: line 3 has 3 fields, but the first line has 2');
      }),
    });
    const { getByRole, findByText, queryByRole } = render(Portfolio);
    await waitFor(() => expect(app.ProjectsOverview).toHaveBeenCalled());
    await fireEvent.click(getByRole('button', { name: 'Import data file' }));

    await findByText('Import failed: analytics: line 3 has 3 fields, but the first line has 2');
    expect(queryByRole('table', { name: 'Imported data preview' })).toBeNull();
  });

  it('opens one project at a time and offers to encrypt one that is not', async () => {
    const summary = (path: string, name: string) => ({ path, name, status: '', phase: '', start_date: '', end_date: '', modified: '', charts: 0, documents: 0, readable: true });
    let refuse!: (err: Error) => void;
    const app = setApp({
      ProjectsOverview: vi.fn(async () => [summary('/p/a', 'Alpha'), summary('/p/b', 'Beta')]),
      OpenProject: vi.fn(() => new Promise((_, reject) => { refuse = reject; })),
    });
    const ui = render(Portfolio);
    await fireEvent.click(await ui.findByText('Alpha'));
    await fireEvent.click(ui.getByText('Beta'));
    expect(app.OpenProject).toHaveBeenCalledExactlyOnceWith('/p/a');
    refuse(new Error('project requires encryption migration'));
    expect(await ui.findByRole('region', { name: 'Alpha is not encrypted' })).toBeTruthy();
  });
});
