// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// #1664 — the organisation score has one name on every surface, and says what
// the open incidents add to it.
//
// A "13/100 Faible" beside a running P2 reads as a contradiction unless the
// screen says how little the incident weighs in the model. The line is built
// from the server's breakdown: the fixtures below carry the contribution the
// backend computes (one P2: raw 8 × 0.15 = 1.2; one critical: raw 28 × 0.15 =
// 4.2), and the client is only asked to print it.

import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

import { incidentContribution, type Score } from '../../../services/scoreService';
import { useUIStore } from '../../../store/uiStore';

function tenantScore(openIncidents: number, contribution: number, available = true): Score {
  return {
    scope: 'tenant',
    measured: true,
    value: 13,
    band: 'low',
    band_label_i18n_key: 'score.band.low',
    inherent: 13,
    inherent_band: 'low',
    residual: 13,
    residual_band: 'low',
    mitigation_effectiveness: 0,
    computed_at: '2026-12-16T10:00:00Z',
    formula_version: '2.2',
    inputs: { total_risks: 4, open_incidents: openIncidents, critical_open_incidents: 0 },
    breakdown: [
      {
        factor: 'risk_exposure',
        weight: 0.45,
        raw: 26,
        contribution: 11.8,
        label_i18n_key: 'score.factor.risk_exposure',
        available: true,
      },
      {
        factor: 'incident_pressure',
        weight: 0.15,
        raw: contribution / 0.15,
        contribution,
        label_i18n_key: 'score.factor.incident_pressure',
        available,
      },
    ],
  };
}

let current: Score = tenantScore(0, 0);

vi.mock('../../../lib/api', () => {
  // The score model the factor bars read their bands from; empty bands are enough here.
  const model = {
    formula_version: '2.2',
    min_value: 0,
    max_value: 100,
    bands: [],
    scopes: [],
    input_bounds: {},
  };
  const get = (url: string) =>
    Promise.resolve({ data: url === '/score' ? current : url === '/score/model' ? model : {} });
  return {
    api: {
      get,
      post: () => Promise.resolve({ data: {} }),
      interceptors: { request: { use: () => 0 }, response: { use: () => 0 } },
    },
    onMFARequired: () => () => undefined,
  };
});

import { Sidebar } from '../../../components/layout/Sidebar';
import { ScoreCard } from '../../dashboard/console/ScoreCard';
import { ExecutiveDashboard } from '../../analytics/ExecutiveDashboard';
import { ScorePage } from '../ScorePage';

function renderSurfaces() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <div data-testid="surface-sidebar">
          <Sidebar />
        </div>
        <div data-testid="surface-dashboard">
          <ScoreCard />
        </div>
        <div data-testid="surface-exec">
          <ExecutiveDashboard />
        </div>
        <div data-testid="surface-score-page">
          <ScorePage />
        </div>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  current = tenantScore(0, 0);
  useUIStore.setState({ lang: 'fr', sidebarCollapsed: false });
});

describe('incidentContribution — reads the server, computes nothing', () => {
  it('is absent with no open incident', () => {
    expect(incidentContribution(tenantScore(0, 0))).toBeUndefined();
  });

  it('is absent when the incident source could not be consulted', () => {
    expect(incidentContribution(tenantScore(1, 1.2, false))).toBeUndefined();
  });

  it('passes the server contribution through untouched', () => {
    expect(incidentContribution(tenantScore(1, 1.2))).toEqual({
      openIncidents: 1,
      contribution: 1.2,
    });
  });
});

describe('#1664 — one name for the organisation score', () => {
  it('names it "Exposition de l\'organisation" on the sidebar, the dashboard, the board KPI and /score', async () => {
    renderSurfaces();
    await waitFor(() =>
      expect(screen.getByTestId('sidebar-score-value')).toHaveTextContent('13/100'),
    );
    const name = "Exposition de l'organisation";
    expect(within(screen.getByTestId('surface-sidebar')).getByText(new RegExp(name))).toBeVisible();
    expect(within(screen.getByTestId('surface-dashboard')).getByText(name)).toBeInTheDocument();
    expect(within(screen.getByTestId('surface-exec')).getByText(name)).toBeInTheDocument();
    expect(
      within(screen.getByTestId('surface-score-page')).getByRole('heading', { level: 1 }),
    ).toHaveTextContent(name);
    // No surface keeps an old name.
    expect(document.body).not.toHaveTextContent(/Score d'exposition|Score global|Score de risque/);
  });

  it('names it "Organisation exposure" in English', async () => {
    useUIStore.setState({ lang: 'en' });
    renderSurfaces();
    await waitFor(() =>
      expect(screen.getByTestId('sidebar-score-value')).toHaveTextContent('13/100'),
    );
    expect(
      within(screen.getByTestId('surface-score-page')).getByRole('heading', { level: 1 }),
    ).toHaveTextContent('Organisation exposure');
    expect(
      within(screen.getByTestId('surface-dashboard')).getByText('Organisation exposure'),
    ).toBeInTheDocument();
  });
});

describe('#1664 — what the open incidents add', () => {
  it('draws no incident line with zero open incidents', async () => {
    renderSurfaces();
    await waitFor(() =>
      expect(screen.getByTestId('sidebar-score-value')).toHaveTextContent('13/100'),
    );
    expect(screen.queryByTestId('sidebar-score-incidents')).toBeNull();
    expect(screen.queryByTestId('dash-score-incidents')).toBeNull();
  });

  it('says "+1,2 pt" for one open P2, on the sidebar and the dashboard card', async () => {
    current = tenantScore(1, 1.2);
    renderSurfaces();
    expect(await screen.findByTestId('sidebar-score-incidents')).toHaveTextContent(
      'dont 1 incident ouvert : +1,2 pt',
    );
    expect(await screen.findByTestId('dash-score-incidents')).toHaveTextContent(
      'dont 1 incident ouvert : +1,2 pt',
    );
  });

  it('says what one critical incident adds, in English', async () => {
    useUIStore.setState({ lang: 'en' });
    current = tenantScore(1, 4.2);
    renderSurfaces();
    expect(await screen.findByTestId('sidebar-score-incidents')).toHaveTextContent(
      'incl. 1 open incident: +4.2 pt',
    );
    expect(await screen.findByTestId('dash-score-incidents')).toHaveTextContent(
      'incl. 1 open incident: +4.2 pt',
    );
  });

  it('uses the plural for several open incidents', async () => {
    current = tenantScore(3, 3.6);
    renderSurfaces();
    expect(await screen.findByTestId('sidebar-score-incidents')).toHaveTextContent(
      'dont 3 incidents ouverts : +3,6 pt',
    );
  });
});
