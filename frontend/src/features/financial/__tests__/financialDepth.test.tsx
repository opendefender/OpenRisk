// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// #1111 — the financial screens read the entitlement DEPTH and the
// organisation's currency. The gate is the real one (GET /entitlements through
// useFeatureAtLeast); the API is stubbed at its HTTP boundary, with the bodies
// the backend of #613 sends.

import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';

import { useUIStore } from '../../../store/uiStore';
import type { Amount, FinancialAssessment } from '../financialService';
import type { UiRisk } from '../../risks/riskMap';
import { M } from './fixtures';

type Feat = { enabled: boolean; level: string; required_plan: string };

const state = vi.hoisted(() => ({
  feature: { enabled: true, level: 'on', required_plan: 'free' } as Feat,
  bodies: {} as Record<string, unknown>,
  refusals: {} as Record<string, unknown>,
}));
const calls = vi.hoisted(() => [] as string[]);

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock('../../../lib/api', () => ({
  api: {
    get: (url: string) => {
      calls.push(url);
      if (url === '/entitlements')
        return Promise.resolve({
          data: { plan: 'free', features: { financial_quantification: state.feature } },
        });
      if (url in state.refusals) return Promise.reject(state.refusals[url]);
      return Promise.resolve({ data: state.bodies[url] ?? {} });
    },
    post: () => Promise.resolve({ data: {} }),
    put: () => Promise.resolve({ data: {} }),
    delete: () => Promise.resolve({ data: {} }),
    interceptors: { request: { use: () => 0 }, response: { use: () => 0 } },
  },
  onMFARequired: () => () => undefined,
}));

import { FinancialDashboard } from '../FinancialDashboard';
import { DrawerFinancial } from '../../risks/RiskDrawerSections';

const upgradeRequired = (required = 'pro') =>
  Object.assign(new Error('payment required'), {
    isAxiosError: true,
    response: { status: 402, data: { code: 'upgrade_required', required_plan: required } },
  });

const money = (xaf: number) => ({ xaf, usd: xaf / 600 });
// EUR at 655.957 XAF, the rate the backend's Presenter would use.
const EUR = 655.957;
const eur = (xaf: number): Amount => ({ xaf, usd: xaf / 600, value: xaf / EUR, currency: 'EUR' });

function assessment(over: Partial<FinancialAssessment> = {}): FinancialAssessment {
  return {
    sle: money(10 * M),
    sle_average: money(8 * M),
    sle_worst: money(20 * M),
    downtime_cost: money(2 * M),
    sle_basis: 'explicit',
    aro: 0.5,
    ale: money(5 * M),
    ale_average: money(4 * M),
    ale_worst: money(10 * M),
    ale_basis: 'explicit',
    remediation_cost: money(1 * M),
    mitigation_effectiveness: 0.5,
    ale_after: money(2.5 * M),
    risk_reduction: money(2.5 * M),
    rosi: 1.5,
    rosi_computable: true,
    ...over,
  };
}

const eurDisplay = {
  sle: eur(10 * M),
  ale: eur(5 * M),
  ale_worst: eur(10 * M),
  ale_after: eur(2.5 * M),
  risk_reduction: eur(2.5 * M),
  remediation_cost: eur(1 * M),
};

const risk = { id: 'r-1', raw: { ale_xaf: 5 * M, ale_usd: (5 * M) / 600 } } as unknown as UiRisk;

function renderIt(node: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>{node}</MemoryRouter>
    </QueryClientProvider>,
  );
}

// "5 000 000 FCFA" — Intl separates groups with a narrow no-break space.
const norm = (s: string | null) => (s ?? '').replace(/[\u00a0\u202f]/g, ' ');

beforeEach(() => {
  useUIStore.setState({ lang: 'fr' });
  calls.length = 0;
  state.feature = { enabled: true, level: 'on', required_plan: 'free' };
  state.bodies = {};
  state.refusals = {};
});

describe('#1111 — the financial dashboard reads the depth', () => {
  it('enabled at basic: the upsell, not the error state, and no portfolio call', async () => {
    state.feature = { enabled: true, level: 'basic', required_plan: 'free' };
    renderIt(<FinancialDashboard />);

    expect(await screen.findByRole('button', { name: 'Passer au plan Pro' })).toBeInTheDocument();
    expect(screen.getByText(/Disponible à partir du plan Pro/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Réessayer/ })).not.toBeInTheDocument();
    expect(calls).not.toContain('/analytics/financial');
  });

  it('a 402 upgrade_required from the portfolio route is the upsell, not an error', async () => {
    // The snapshot claims the depth; the server, the authority, refuses.
    state.refusals = { '/analytics/financial': upgradeRequired('business') };
    renderIt(<FinancialDashboard />);

    expect(
      await screen.findByRole('button', { name: 'Passer au plan Business' }),
    ).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Réessayer/ })).not.toBeInTheDocument();
    expect(calls).toContain('/analytics/financial');
  });

  it('any other failure stays the error state', async () => {
    state.refusals = { '/analytics/financial': new Error('boom') };
    renderIt(<FinancialDashboard />);

    expect(await screen.findByRole('button', { name: /Réessayer/ })).toBeInTheDocument();
    expect(screen.queryByText(/Passer au plan/)).not.toBeInTheDocument();
  });
});

describe('#1111 — the risk drawer reads the organisation currency', () => {
  it('a EUR display block prints euro amounts', async () => {
    state.bodies = {
      '/risks/r-1/financial': assessment({ display: eurDisplay }),
    };
    renderIt(<DrawerFinancial r={risk} />);

    await waitFor(() =>
      expect(norm(screen.getByTestId('fin-drawer-ale').textContent)).toMatch(/€/),
    );
    // 5 000 000 XAF / 655.957 = 7 622 €.
    expect(norm(screen.getByTestId('fin-drawer-ale').textContent)).toBe('7 622 €');
    expect(screen.getByText('ALE (EUR)')).toBeInTheDocument();
    // SLE and worst ALE (15 245 €), residual ALE (3 811 €) come from `display`;
    // downtime cost (3 049 €) and average ALE (6 098 €) at the same rate.
    const body = norm(document.body.textContent);
    for (const v of ['15 245 €', '3 811 €', '3 049 €', '6 098 €']) expect(body).toContain(v);
    expect(screen.queryByText(/FCFA/)).not.toBeInTheDocument();
  });

  it('an all-zero display block gives no rate: other figures print —, never raw XAF', async () => {
    const zero: Amount = { xaf: 0, usd: 0, value: 0, currency: 'EUR' };
    state.bodies = {
      '/risks/r-1/financial': assessment({
        display: {
          sle: zero,
          ale: zero,
          ale_worst: zero,
          ale_after: zero,
          risk_reduction: zero,
          remediation_cost: zero,
        },
      }),
    };
    renderIt(<DrawerFinancial r={risk} />);

    await waitFor(() => expect(norm(screen.getByTestId('fin-drawer-ale').textContent)).toBe('0 €'));
    const body = norm(document.body.textContent);
    // Downtime cost (2 M XAF) and average ALE (4 M XAF) have no rate to convert at.
    expect(body).not.toContain('2 000 000');
    expect(body).not.toContain('4 000 000');
    expect(body).not.toMatch(/FCFA/);
  });

  it('without a display block falls back to the XAF rendering', async () => {
    state.bodies = { '/risks/r-1/financial': assessment() };
    renderIt(<DrawerFinancial r={risk} />);

    await waitFor(() =>
      expect(norm(screen.getByTestId('fin-drawer-ale').textContent)).toBe('5 000 000 FCFA'),
    );
    expect(screen.getByText('ALE (FCFA)')).toBeInTheDocument();
  });

  it('at the basic tier: closed-form figures, no band, an explained invitation', async () => {
    state.feature = { enabled: true, level: 'basic', required_plan: 'free' };
    state.bodies = { '/risks/r-1/financial': assessment({ display: eurDisplay }) };
    renderIt(<DrawerFinancial r={risk} />);

    expect(await screen.findByTestId('fin-drawer-band-locked')).toHaveTextContent(
      'ALE = SLE × ARO',
    );
    expect(screen.getByRole('button', { name: 'Débloquer avec le plan Pro' })).toBeInTheDocument();
    expect(screen.queryByTestId('fin-drawer-band')).not.toBeInTheDocument();
    expect(norm(screen.getByTestId('fin-drawer-ale').textContent)).toBe('7 622 €');
  });

  it('at the Monte-Carlo depth: the band in the display currency, with its methodology', async () => {
    state.bodies = {
      '/risks/r-1/financial': assessment({
        display: eurDisplay,
        distribution: {
          p10: eur(2 * M),
          p50: eur(5 * M),
          p90: eur(9 * M),
          p95: eur(10 * M),
          mean: eur(5 * M),
          iterations: 10000,
          seed: 1,
          formula_version: 'fair-lite-1.0.0',
          lef: 0.5,
        },
        methodology: {
          formula_version: 'fair-lite-1.0.0',
          model: 'FAIR-lite',
          iterations: 10000,
          seed: 1,
          computed_at: '2026-12-01T00:00:00Z',
          doc_url: '',
          currency: 'EUR',
          fx_as_of: '2026-12-01',
          fx_rate_xaf: EUR,
          inputs: [],
          assumptions: [],
        },
      }),
    };
    renderIt(<DrawerFinancial r={risk} />);

    const band = await screen.findByTestId('fin-drawer-band');
    expect(norm(band.textContent)).toContain('3 049 € · 7 622 € · 13 720 €');
    expect(screen.getByRole('button', { name: 'Méthodologie' })).toBeInTheDocument();
    expect(screen.queryByTestId('fin-drawer-band-locked')).not.toBeInTheDocument();
  });

  it('loading shows a skeleton; a 402 shows the upsell; a failure offers a retry', async () => {
    state.refusals = { '/risks/r-1/financial': upgradeRequired() };
    const { unmount } = renderIt(<DrawerFinancial r={risk} />);
    expect(screen.getByTestId('fin-drawer-loading')).toBeInTheDocument();
    expect(await screen.findByRole('button', { name: 'Passer au plan Pro' })).toBeInTheDocument();
    unmount();

    state.refusals = { '/risks/r-1/financial': new Error('boom') };
    renderIt(<DrawerFinancial r={risk} />);
    expect(await screen.findByText('Chiffrage indisponible')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Réessayer' })).toBeInTheDocument();
  });
});
