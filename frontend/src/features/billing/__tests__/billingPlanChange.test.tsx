// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// #1037 — POST /billing/change-plan is operator-only. No tenant button may reach
// it: Free cancels, a paid plan without a provider is a contact path, Enterprise
// keeps its mailto.

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const posts = vi.hoisted(() => [] as string[]);
const state = vi.hoisted(() => ({ plan: 'pro' as string, sub: true, cancelFails: false }));

const toasts = vi.hoisted(() => ({ error: vi.fn() }));
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: toasts.error, info: vi.fn() } }));
vi.mock('../../../lib/api', () => {
  const get = (url: string) => {
    if (url === '/entitlements')
      return Promise.resolve({
        data: {
          plan: state.plan,
          region: 'eu',
          features: {},
          limits: {},
          prices: {},
          trial_days: 14,
        },
      });
    if (url === '/billing')
      return Promise.resolve({
        data: {
          subscription: !state.sub
            ? null
            : {
                id: 's1',
                organization_id: 'o1',
                plan: state.plan,
                status: 'active',
                region: 'eu',
                cancel_at_period_end: false,
              },
          invoices: [],
          configured_providers: [],
        },
      });
    return Promise.resolve({ data: {} });
  };
  const post = (url: string) => {
    posts.push(url);
    if (url === '/billing/cancel' && state.cancelFails)
      return Promise.reject({
        response: { status: 400, data: { error: 'billing: plan is not purchasable' } },
      });
    return Promise.resolve({ data: {} });
  };
  return {
    api: {
      get,
      post,
      put: () => Promise.resolve({ data: {} }),
      delete: () => Promise.resolve({ data: {} }),
      interceptors: { request: { use: () => 0 }, response: { use: () => 0 } },
    },
    onMFARequired: () => () => undefined,
  };
});

import { BillingPanel } from '../BillingPanel';

const original = window.location;
const renderPanel = () =>
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <BillingPanel />
    </QueryClientProvider>,
  );

beforeEach(() => {
  posts.length = 0;
  state.sub = true;
  state.cancelFails = false;
  Object.defineProperty(window, 'location', {
    configurable: true,
    value: { href: 'http://localhost/' },
  });
});
afterEach(() => {
  Object.defineProperty(window, 'location', { configurable: true, value: original });
});

describe('BillingPanel plan changes (#1037)', () => {
  it('Free cancels the subscription and never calls change-plan', async () => {
    state.plan = 'pro';
    renderPanel();
    await userEvent.click(await screen.findByRole('button', { name: 'Rétrograder' }));
    await waitFor(() => expect(posts).toContain('/billing/cancel'));
    expect(posts).not.toContain('/billing/change-plan');
  });

  it('a paid plan without a provider never calls change-plan', async () => {
    state.plan = 'pro';
    renderPanel();
    // Business is the only paid card that is not current; with no provider it is a contact path.
    await userEvent.click(
      await screen.findAllByRole('button', { name: 'Nous contacter' }).then((b) => b[0]),
    );
    expect(posts).not.toContain('/billing/change-plan');
    expect(window.location.href).toContain('mailto:sales@openrisk.io');
  });

  it('Enterprise keeps its mailto', async () => {
    state.plan = 'pro';
    renderPanel();
    const buttons = await screen.findAllByRole('button', { name: 'Nous contacter' });
    await userEvent.click(buttons[buttons.length - 1]);
    expect(window.location.href).toBe(
      'mailto:sales@openrisk.io?subject=OpenDefender Risk Enterprise',
    );
    expect(posts).toEqual([]);
  });

  it('Free is disabled when there is no subscription to cancel', async () => {
    state.sub = false;
    renderPanel();
    const btn = await screen.findByRole('button', { name: 'Rétrograder' });
    expect((btn as HTMLButtonElement).disabled).toBe(true);
  });

  it('a failed cancel shows a neutral French message, never the backend string', async () => {
    state.cancelFails = true;
    toasts.error.mockClear();
    renderPanel();
    await userEvent.click(await screen.findByRole('button', { name: 'Rétrograder' }));
    await waitFor(() => expect(toasts.error).toHaveBeenCalledWith('Aucun abonnement à résilier.'));
    expect(JSON.stringify(toasts.error.mock.calls)).not.toContain('purchasable');
  });
});
