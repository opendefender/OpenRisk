// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// #1111 — the one place the frontend orders entitlement depths, mirroring the
// backend's levelRank (pkg/entitlements): off < limited < basic < on = standard
// < advanced < custom. And the reading of the server's 402 upgrade_required.

import { describe, it, expect } from 'vitest';
import { levelAtLeast, upgradeRequiredOf } from '../useEntitlements';

describe('levelAtLeast', () => {
  it('orders the depths as the backend does', () => {
    const order = ['limited', 'basic', 'on', 'advanced', 'custom'];
    order.forEach((level, i) =>
      order.forEach((min, j) => expect(levelAtLeast(level, min)).toBe(i >= j)),
    );
  });

  it('treats on and standard as the same depth', () => {
    expect(levelAtLeast('standard', 'on')).toBe(true);
    expect(levelAtLeast('on', 'standard')).toBe(true);
    expect(levelAtLeast('basic', 'standard')).toBe(false);
  });

  it('off, empty or unknown levels reach nothing; an unknown minimum is never reached', () => {
    for (const level of ['off', '', undefined, 'unlimited'])
      expect(levelAtLeast(level, 'limited')).toBe(false);
    expect(levelAtLeast('custom', 'platinum')).toBe(false);
  });
});

describe('upgradeRequiredOf', () => {
  const err = (status: number, data: Record<string, unknown>) => ({ response: { status, data } });

  it('reads the plan the server names on a 402 upgrade_required', () => {
    expect(
      upgradeRequiredOf(err(402, { code: 'upgrade_required', required_plan: 'business' })),
    ).toEqual({ requiredPlan: 'business' });
  });

  it('reads an unknown plan as Pro', () => {
    expect(
      upgradeRequiredOf(err(402, { code: 'upgrade_required', required_plan: 'gold' })),
    ).toEqual({ requiredPlan: 'pro' });
  });

  it('is null for a cap, another status, or no response', () => {
    expect(upgradeRequiredOf(err(402, { code: 'limit_reached' }))).toBeNull();
    expect(upgradeRequiredOf(err(403, { code: 'upgrade_required' }))).toBeNull();
    expect(upgradeRequiredOf(new Error('network'))).toBeNull();
    expect(upgradeRequiredOf(null)).toBeNull();
  });
});
