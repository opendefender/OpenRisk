// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// Assurance, integrity and provenance on evidence (#1451, criteria 1-7).
//
// The server is mocked at the service boundary only. Every level, signature
// flag and integrity state below is what #554's API sends; the UI under test
// must show it as received, never upgrade it.

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, waitFor, fireEvent, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AxiosError, AxiosHeaders } from 'axios';
import axe from 'axe-core';

import { useUIStore } from '../../../store/uiStore';
import type { Evidence, EvidenceListResult } from '../../../types/evidence';

vi.mock('../../../services/evidenceService', async () => {
  const actual = await vi.importActual<typeof import('../../../services/evidenceService')>(
    '../../../services/evidenceService',
  );
  return {
    ...actual,
    evidenceService: { list: vi.fn(), get: vi.fn(), download: vi.fn() },
  };
});

import { evidenceService } from '../../../services/evidenceService';
import { EvidenceLibraryPage } from '../EvidenceLibraryPage';
import { EvidenceDrawer } from '../EvidenceDrawer';
import { AssuranceBadge } from '../AssuranceBadge';
import { assuranceRank, confidencePercent, shortHash } from '../evidenceMeta';

const list = vi.mocked(evidenceService.list);
const get = vi.mocked(evidenceService.get);
const download = vi.mocked(evidenceService.download);

const TENANT = '3f1b0f9e-5a4c-4c7e-9a1d-8b2c6d5e4f30';
const HASH = 'a3f1c2d4e5b6978877665544332211009988776655443322110099aabbccddeeff';

function evidence(overrides: Partial<Evidence> = {}): Evidence {
  return {
    id: '7c1d2e3f-4a5b-4c6d-8e7f-9a0b1c2d3e4f',
    tenant_id: TENANT,
    title: 'MFA policy screenshot',
    type: 'capture',
    description: '',
    file_ref: 'evidence/7c1d.png',
    filename: 'mfa.png',
    external_url: '',
    collected_at: '2026-11-02T09:00:00Z',
    valid_until: null,
    collected_by: '1b2c3d4e-5f60-4718-9a2b-3c4d5e6f7a8b',
    collected_by_email: 'auditee@example.test',
    review: 'pending',
    review_note: '',
    reviewed_by: null,
    reviewed_at: null,
    source: 'manual',
    source_detail: '',
    status: 'pending',
    content_hash: HASH,
    hash_algorithm: 'sha256',
    observed_from: '2026-11-01T00:00:00Z',
    observed_to: '2026-11-02T00:00:00Z',
    collection_method: 'manual_upload',
    collector_kind: 'user',
    collector_ref: '1b2c3d4e-5f60-4718-9a2b-3c4d5e6f7a8b',
    signature_algorithm: '',
    signature_present: false,
    signature_verified: false,
    integrity: 'hashed',
    assurance: 'minimal',
    confidence: 0.7,
    control_ids: [],
    controls: [],
    created_at: '2026-11-02T09:00:00Z',
    updated_at: '2026-11-02T09:00:00Z',
    ...overrides,
  };
}

const PULLED = evidence({
  id: '0d9e8f7a-6b5c-4d3e-8f2a-1b0c9d8e7f6a',
  title: 'IAM configuration export',
  type: 'configuration',
  collection_method: 'automated_collector',
  collector_kind: 'connector',
  collector_ref: 'aws-prod',
  signature_present: true,
  signature_verified: true,
  signature_algorithm: 'ed25519',
  assurance: 'high',
  confidence: 0.8,
});

function result(items: Evidence[]): EvidenceListResult {
  return {
    items,
    total: items.length,
    summary: { valid: 0, expiring_soon: 0, expired: 0, rejected: 0, pending: items.length },
  };
}

function httpError(status: number, body: unknown): AxiosError {
  const blob = new Blob([JSON.stringify(body)], { type: 'application/json' });
  return new AxiosError('Request failed', 'ERR_BAD_RESPONSE', undefined, undefined, {
    status,
    statusText: '',
    data: blob,
    headers: {},
    config: { headers: new AxiosHeaders() },
  });
}

function client() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

function renderPage() {
  return render(
    <QueryClientProvider client={client()}>
      <EvidenceLibraryPage />
    </QueryClientProvider>,
  );
}

function renderDrawer(e: Evidence, canWrite = false) {
  get.mockResolvedValue(e);
  return render(
    <QueryClientProvider client={client()}>
      <EvidenceDrawer evidenceId={e.id} onClose={() => {}} canWrite={canWrite} />
    </QueryClientProvider>,
  );
}

const createObjectURL = vi.fn(() => 'blob:evidence');

beforeEach(() => {
  useUIStore.setState({ lang: 'en' });
  list.mockReset();
  get.mockReset();
  download.mockReset();
  createObjectURL.mockClear();
  Object.defineProperty(URL, 'createObjectURL', { value: createObjectURL, configurable: true });
  Object.defineProperty(URL, 'revokeObjectURL', { value: vi.fn(), configurable: true });
});

afterEach(() => {
  useUIStore.setState({ lang: 'fr' });
});

describe('evidenceMeta helpers', () => {
  it('ranks the server scale weakest first and reads an unknown level as minimal', () => {
    expect(['minimal', 'low', 'moderate', 'substantial', 'high'].map(assuranceRank)).toEqual([
      1, 2, 3, 4, 5,
    ]);
    expect(assuranceRank('bogus')).toBe(1);
  });

  it('shortens a fingerprint and clamps confidence', () => {
    expect(shortHash(HASH)).toBe('a3f1c2d4…ccddeeff');
    expect(confidencePercent(0.7)).toBe(70);
    expect(confidencePercent(1.4)).toBe(100);
    expect(confidencePercent(Number.NaN)).toBe(0);
  });
});

describe('AssuranceBadge (AC1)', () => {
  it('draws a manual upload weaker than an automated pull, with words not colour', () => {
    render(
      <>
        <AssuranceBadge level="minimal" />
        <AssuranceBadge level="high" />
      </>,
    );
    const [weak, strong] = screen.getAllByTestId('assurance-badge');
    expect(weak).toHaveAttribute('data-weak', 'true');
    expect(weak).toHaveTextContent('Assurance: Minimal');
    expect(strong).toHaveAttribute('data-weak', 'false');
    expect(strong).toHaveTextContent('Assurance: High');
    // The meter fills up to the level: one step for minimal, five for high.
    expect(weak).toHaveAttribute('data-rank', '1');
    expect(strong).toHaveAttribute('data-rank', '5');
  });
});

describe('EvidenceLibraryPage', () => {
  it('Success: each row carries an assurance badge and its collection method (AC1)', async () => {
    list.mockResolvedValue(result([evidence(), PULLED]));
    renderPage();
    const rows = await screen.findAllByTestId('assurance-badge');
    expect(rows.map((r) => r.getAttribute('data-level'))).toEqual(['minimal', 'high']);
    expect(screen.getByText('Manual upload')).toBeInTheDocument();
    expect(screen.getByText('Automated collector')).toBeInTheDocument();
  });

  it('shows a skeleton while loading, never a full-page spinner (AC4)', () => {
    list.mockReturnValue(new Promise(() => {}));
    renderPage();
    expect(screen.getByTestId('evidence-library-skeleton')).toBeInTheDocument();
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.queryByRole('progressbar')).toBeNull();
  });

  it('shows an error with retry, and retrying refetches (AC4)', async () => {
    list.mockRejectedValueOnce(httpError(500, {}));
    renderPage();
    const retry = await screen.findByRole('button', { name: /retry|réessayer/i });
    list.mockResolvedValue(result([evidence()]));
    fireEvent.click(retry);
    await screen.findByTestId('assurance-badge');
    expect(list).toHaveBeenCalledTimes(2);
  });

  it('shows the empty state when nothing is recorded (AC4)', async () => {
    list.mockResolvedValue(result([]));
    renderPage();
    expect(await screen.findByText('No evidence recorded yet')).toBeInTheDocument();
  });
});

describe('EvidenceDrawer provenance', () => {
  it('Success: shows method, collector, period, short fingerprint and confidence', async () => {
    renderDrawer(PULLED);
    const section = await screen.findByRole('region', { name: 'Provenance and integrity' });
    expect(within(section).getByText('Automated collector')).toBeInTheDocument();
    expect(within(section).getByText('Connector · aws-prod')).toBeInTheDocument();
    expect(within(section).getByTestId('evidence-fingerprint')).toHaveTextContent(
      'sha256 · a3f1c2d4…ccddeeff',
    );
    expect(within(section).getByTestId('evidence-confidence')).toHaveTextContent('80 %');
    expect(within(section).getByText(/not an eIDAS level/)).toBeInTheDocument();
    expect(within(section).getByTestId('evidence-signature')).toHaveTextContent(
      'Signature verified (ed25519)',
    );
  });

  it('says "Not signed" and why assurance is lowered (AC2)', async () => {
    renderDrawer(evidence());
    const sig = await screen.findByTestId('evidence-signature');
    expect(sig).toHaveTextContent('Not signed');
    expect(sig).toHaveTextContent('the assurance of this evidence is lowered');
  });

  it('never says "verified" for a present but unverified signature (AC2)', async () => {
    renderDrawer(
      evidence({ signature_present: true, signature_algorithm: 'ed25519', assurance: 'low' }),
    );
    const sig = await screen.findByTestId('evidence-signature');
    expect(sig).toHaveTextContent('Signature present, not verified');
    expect(sig.textContent).not.toMatch(/Signature verified/);
  });

  it('shows a text state instead of an empty hash for legacy and fileless records (AC6)', async () => {
    const { unmount } = renderDrawer(evidence({ integrity: 'unhashed', content_hash: '' }));
    expect(await screen.findByTestId('evidence-fingerprint')).toHaveTextContent(
      'No fingerprint recorded (legacy file).',
    );
    unmount();
    renderDrawer(evidence({ integrity: 'none', content_hash: '', file_ref: '' }));
    expect(await screen.findByTestId('evidence-fingerprint')).toHaveTextContent(
      'No file attached, nothing to fingerprint.',
    );
  });

  it('turns a 409 integrity refusal into the integrity alert and offers no file (AC3)', async () => {
    download.mockRejectedValue(httpError(409, { code: 'evidence_integrity_mismatch' }));
    renderDrawer(evidence());
    fireEvent.click(await screen.findByRole('button', { name: 'Download the file' }));
    const alert = await screen.findByTestId('evidence-integrity-alert');
    expect(alert).toHaveAttribute('role', 'alert');
    expect(alert).toHaveTextContent('Integrity alert');
    expect(alert).toHaveTextContent('no longer matches its recorded fingerprint');
    expect(createObjectURL).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: 'Download the file' })).toBeDisabled();
  });

  it('reports what the server checked on a served download', async () => {
    download.mockResolvedValue({ blob: new Blob(['x']), integrity: 'verified' });
    renderDrawer(evidence());
    fireEvent.click(await screen.findByRole('button', { name: 'Download the file' }));
    expect(await screen.findByTestId('evidence-download-integrity')).toHaveTextContent(
      'Integrity checked',
    );
    expect(createObjectURL).toHaveBeenCalledTimes(1);
  });

  it('makes no integrity claim when the header did not reach the client', async () => {
    download.mockResolvedValue({ blob: new Blob(['x']), integrity: null });
    renderDrawer(evidence());
    fireEvent.click(await screen.findByRole('button', { name: 'Download the file' }));
    await waitFor(() => expect(createObjectURL).toHaveBeenCalledTimes(1));
    expect(screen.queryByTestId('evidence-download-integrity')).toBeNull();
  });

  it('names an unknown collection method instead of leaking a key', async () => {
    renderDrawer(
      evidence({ collection_method: 'carrier_pigeon' as Evidence['collection_method'] }),
    );
    const section = await screen.findByRole('region', { name: 'Provenance and integrity' });
    expect(within(section).getByText('Unknown method')).toBeInTheDocument();
    expect(section.textContent).not.toMatch(/evidence\.provenance/);
  });

  it('NotFound: a 404 download is a plain error, not an integrity alert', async () => {
    download.mockRejectedValue(httpError(404, { code: 'not_found' }));
    renderDrawer(evidence());
    fireEvent.click(await screen.findByRole('button', { name: 'Download the file' }));
    await waitFor(() => expect(screen.getByRole('alert')).toBeInTheDocument());
    expect(screen.queryByTestId('evidence-integrity-alert')).toBeNull();
    expect(createObjectURL).not.toHaveBeenCalled();
  });

  it('Unauthorized: a 403 download offers no file and no integrity alert', async () => {
    download.mockRejectedValue(httpError(403, { code: 'forbidden' }));
    renderDrawer(evidence());
    fireEvent.click(await screen.findByRole('button', { name: 'Download the file' }));
    await waitFor(() => expect(screen.getByRole('alert')).toBeInTheDocument());
    expect(screen.queryByTestId('evidence-integrity-alert')).toBeNull();
    expect(createObjectURL).not.toHaveBeenCalled();
  });

  it('renders every new string in French when the locale is FR (AC5)', async () => {
    useUIStore.setState({ lang: 'fr' });
    renderDrawer(evidence());
    const section = await screen.findByRole('region', { name: 'Provenance et intégrité' });
    expect(within(section).getByText('Téléversement manuel')).toBeInTheDocument();
    expect(within(section).getByTestId('evidence-signature')).toHaveTextContent('Non signée');
    expect(within(section).getByTestId('assurance-badge')).toHaveTextContent(
      'Assurance : Minimale',
    );
    expect(within(section).getByText(/pas un niveau de garantie eIDAS/)).toBeInTheDocument();
    expect(within(section).getByText(/du .* au /)).toBeInTheDocument();
    // No English key leaked through as text.
    expect(section.textContent).not.toMatch(/evidence\.provenance|Not signed|Manual upload/);
  });

  for (const lang of ['en', 'fr'] as const) {
    it(`has no serious or critical axe violations with the alert shown, ${lang} (AC7)`, async () => {
      useUIStore.setState({ lang });
      download.mockRejectedValue(httpError(409, { code: 'evidence_integrity_mismatch' }));
      // canWrite: the reviewer's controls (validity date, accept, reject) are in the drawer too.
      const { container } = renderDrawer(evidence(), true);
      fireEvent.click(
        await screen.findByRole('button', { name: /Download the file|Télécharger le fichier/ }),
      );
      await screen.findByTestId('evidence-integrity-alert');
      const results = await axe.run(container, {
        // jsdom has no layout engine; contrast is covered by check-contrast.mjs.
        rules: { 'color-contrast': { enabled: false } },
      });
      const blocking = results.violations.filter(
        (v) => v.impact === 'serious' || v.impact === 'critical',
      );
      expect(blocking.map((v) => `${v.id}: ${v.help}`)).toEqual([]);
    });
  }
});
