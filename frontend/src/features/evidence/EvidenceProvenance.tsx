// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// Where an artifact came from and whether its bytes are still the ones that were
// recorded: the questions an auditor asks before weighing it (#1451).
//
// Everything here is read-only and derived by the server (#554). The section
// never recomputes an assurance level, never claims a signature is verified
// unless the server says so, and turns a refused download into an integrity
// alert rather than a generic error, because a hash mismatch is a finding.

import type { ReactNode } from 'react';
import { AlertTriangle, Copy, Download, Fingerprint, ShieldCheck } from 'lucide-react';
import { Btn } from '../../shared/ui';
import { useI18n } from '../../hooks/useI18n';
import { useToast } from '../../hooks/useToast';
import { localeTag } from '../../i18n/locales';
import type { Evidence } from '../../types/evidence';
import { AssuranceBadge } from './AssuranceBadge';
import { confidencePercent, shortHash } from './evidenceMeta';
import { useEvidenceDownload } from './useEvidenceDownload';

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <dt className="text-ink-muted">{label}</dt>
      <dd className="text-ink mt-0.5">{children}</dd>
    </div>
  );
}

export function EvidenceProvenance({ evidence }: { evidence: Evidence }) {
  const { t, locale } = useI18n();
  const toast = useToast();
  const { state, download } = useEvidenceDownload();
  const p = (key: string) => t(`evidence.provenance.${key}`);
  const date = (iso: string) => new Date(iso).toLocaleDateString(localeTag(locale));

  const collectorName =
    evidence.collector_kind === 'user'
      ? evidence.collected_by_email || evidence.collector_ref
      : evidence.collector_ref;
  const collector = evidence.collector_kind
    ? [p(`collectorKinds.${evidence.collector_kind}`), collectorName].filter(Boolean).join(' · ')
    : p('collectorUnknown');

  const from = evidence.observed_from ?? evidence.observed_to;
  const to = evidence.observed_to ?? evidence.observed_from;
  const observation =
    from && to
      ? t('evidence.provenance.observationRange', { from: date(from), to: date(to) })
      : p('observationUnknown');

  async function copyHash() {
    try {
      await navigator.clipboard.writeText(evidence.content_hash);
      toast.success(p('fingerprintCopied'));
    } catch {
      toast.error(p('fingerprintCopyFailed'));
    }
  }

  return (
    <section
      aria-labelledby="evidence-provenance-title"
      className="rounded-lg border border-line px-3 py-3 space-y-3"
    >
      <div className="flex items-start justify-between gap-3">
        <h3
          id="evidence-provenance-title"
          className="text-[13px] font-medium text-ink flex items-center gap-1.5"
        >
          <ShieldCheck size={14} aria-hidden="true" /> {p('title')}
        </h3>
        <AssuranceBadge level={evidence.assurance} />
      </div>

      <div className="text-[12.5px] text-ink-muted space-y-1">
        <p>{p(`levelHints.${evidence.assurance}`)}</p>
        <p>{p('derivation')}</p>
        <p>{p('scaleNote')}</p>
      </div>

      <dl className="grid grid-cols-2 gap-x-4 gap-y-3 text-[13px]">
        <Field label={p('method')}>
          {t(`evidence.provenance.methods.${evidence.collection_method}`, p('methodUnknown'))}
        </Field>
        <Field label={p('collector')}>
          <span className="block truncate">{collector}</span>
        </Field>
        <Field label={p('observation')}>{observation}</Field>
        <Field label={p('confidence')}>
          <span data-testid="evidence-confidence">
            {t('evidence.provenance.confidenceValue', {
              percent: String(confidencePercent(evidence.confidence)),
            })}
          </span>
          <span className="block text-[12px] text-ink-muted">{p('confidenceHint')}</span>
        </Field>
        <div className="col-span-2">
          <dt className="text-ink-muted flex items-center gap-1.5">
            <Fingerprint size={13} aria-hidden="true" /> {p('fingerprint')}
          </dt>
          <dd className="text-ink mt-0.5" data-testid="evidence-fingerprint">
            {evidence.integrity === 'hashed' && evidence.content_hash ? (
              <span className="inline-flex items-center gap-2">
                <code className="font-mono text-[12px]" title={evidence.content_hash}>
                  {evidence.hash_algorithm ? `${evidence.hash_algorithm} · ` : ''}
                  {shortHash(evidence.content_hash)}
                </code>
                <button
                  type="button"
                  className="p-1 rounded-md hover:bg-surface-3 text-ink-muted"
                  aria-label={p('copyFingerprint')}
                  title={p('copyFingerprint')}
                  onClick={copyHash}
                >
                  <Copy size={13} aria-hidden="true" />
                </button>
              </span>
            ) : evidence.integrity === 'none' ? (
              <span className="text-ink-muted">{p('integrityNone')}</span>
            ) : (
              <span className="text-ink-muted">{p('integrityUnhashed')}</span>
            )}
          </dd>
        </div>
        <div className="col-span-2">
          <dt className="text-ink-muted">{p('signature')}</dt>
          <dd className="text-ink mt-0.5" data-testid="evidence-signature">
            {!evidence.signature_present ? (
              <>
                {p('signatureNone')}
                <span className="block text-[12px] text-ink-muted">{p('signatureNoneHint')}</span>
              </>
            ) : evidence.signature_verified ? (
              <>
                {p('signatureVerified')}
                {evidence.signature_algorithm ? ` (${evidence.signature_algorithm})` : ''}
              </>
            ) : (
              <>
                {p('signatureUnverified')}
                {evidence.signature_algorithm ? ` (${evidence.signature_algorithm})` : ''}
                <span className="block text-[12px] text-ink-muted">
                  {p('signatureUnverifiedHint')}
                </span>
              </>
            )}
          </dd>
        </div>
      </dl>

      {evidence.file_ref ? (
        <div className="space-y-2">
          <Btn
            icon={Download}
            disabled={state.kind === 'pending' || state.kind === 'integrity_mismatch'}
            onClick={() => download(evidence.id, evidence.filename || evidence.title)}
            label={state.kind === 'pending' ? p('downloading') : p('download')}
          />
          {state.kind === 'integrity_mismatch' ? (
            <div
              role="alert"
              data-testid="evidence-integrity-alert"
              className="flex items-start gap-2 rounded-lg border px-3 py-2.5 text-[13px] text-ink"
              style={{
                borderColor: 'var(--critical)',
                background: 'color-mix(in srgb, var(--critical) 8%, transparent)',
              }}
            >
              <AlertTriangle
                size={15}
                aria-hidden="true"
                className="shrink-0 mt-0.5"
                style={{ color: 'var(--critical)' }}
              />
              <div>
                <div className="font-medium">{p('integrityAlertTitle')}</div>
                <div>{t('errors.evidence_integrity_mismatch')}</div>
              </div>
            </div>
          ) : state.kind === 'error' ? (
            <p role="alert" className="text-[13px] text-ink">
              {t('errors.failedToDownloadEvidence')}
            </p>
          ) : state.kind === 'done' && state.integrity ? (
            <p
              role="status"
              data-testid="evidence-download-integrity"
              className="text-[12.5px] text-ink-muted"
            >
              {state.integrity === 'verified' ? p('downloadVerified') : p('downloadUnverified')}
            </p>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}
