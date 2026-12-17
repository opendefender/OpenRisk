// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// How evidenceService.download reads X-Evidence-Integrity (#1451).
//
// Only the exact values the server sends count. Anything else, an absent header
// included, is null, so the drawer makes no integrity claim at all: a lenient
// read here would show auditors "Integrity checked" for a file nobody checked.

import { describe, it, expect, vi, beforeEach } from 'vitest';

vi.mock('../../lib/api', () => ({ api: { get: vi.fn() } }));

import { api } from '../../lib/api';
import { evidenceService } from '../evidenceService';

const get = vi.mocked(api.get);

function served(headers: Record<string, string>) {
  get.mockResolvedValue({ data: new Blob(['bytes']), headers });
}

describe('evidenceService.download integrity header', () => {
  beforeEach(() => get.mockReset());

  it('asks for the bytes as a blob', async () => {
    served({ 'x-evidence-integrity': 'verified' });
    await evidenceService.download('e1');
    expect(get).toHaveBeenCalledWith('/evidence/e1/download', { responseType: 'blob' });
  });

  it.each([
    ['verified', 'verified'],
    ['unverified', 'unverified'],
    ['VERIFIED', null],
    ['yes', null],
    ['', null],
  ])('reads %j as %j', async (value, expected) => {
    served({ 'x-evidence-integrity': value });
    const { blob, integrity } = await evidenceService.download('e1');
    expect(integrity).toBe(expected);
    expect(blob).toBeInstanceOf(Blob);
  });

  it('reads an absent header as null', async () => {
    served({});
    expect((await evidenceService.download('e1')).integrity).toBeNull();
  });
});
