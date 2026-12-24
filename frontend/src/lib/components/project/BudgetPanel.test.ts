// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { cleanup, render } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

import BudgetPanel from './BudgetPanel.svelte';

const desktopApiMock = vi.hoisted(() => {
  const state: { current: Record<string, ReturnType<typeof vi.fn>> } = { current: {} };
  return state;
});
vi.mock('../../desktop-api', () => ({ get desktopApi() { return desktopApiMock.current; } }));

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function installBudget(summary: BudgetSummary) {
  const app = { ComputeBudget: vi.fn(async () => summary) };
  desktopApiMock.current = app;
  return app;
}

describe('BudgetPanel', () => {
  it('renders large and negative monetary values without number coercion', async () => {
    installBudget({
      budget: '92233720368547758.07',
      contract_value: '92233720368547758.07',
      labour_estimate: '0.00',
      committed: '92233720368547758.07',
      remaining: '-0.01',
      by_category: { vendor: '92233720368547758.07' },
    });
    const { findAllByText, findByText } = render(BudgetPanel);

    const amounts = await findAllByText('92233720368547758.07');
    // Budget (tile and end of the bar), committed, contracts and the vendor category.
    expect(amounts).toHaveLength(5);
    // A narrow tile cuts the amount short, so the tooltip holds it in full.
    for (const amount of amounts) expect(amount).toHaveAttribute('title', '92233720368547758.07');
    expect(await findByText('Remaining: -0.01')).toBeInTheDocument();
  });

  it('uses an approximate value only for display progress', async () => {
    installBudget({
      budget: '100.00',
      contract_value: '125.00',
      labour_estimate: '0.00',
      committed: '125.00',
      remaining: '-25.00',
      by_category: {},
    });
    const { findByText, container } = render(BudgetPanel);

    expect(await findByText('125% committed')).toBeInTheDocument();
    expect(container.querySelector('[style*="width: 100"]')).toBeInTheDocument();
  });
});
