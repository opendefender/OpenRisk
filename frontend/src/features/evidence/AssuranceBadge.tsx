// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// How far an auditor can lean on one artifact, drawn so it reads without colour.
//
// Three cues carry the level, none of them a hue: the words ("Assurance:
// Minimal"), a five-step meter filled up to the level, and a dashed outline on
// the two levels an auditor should expect to challenge. The level itself is the
// server's (#554); this component only ranks what it was given.

import { useI18n } from '../../hooks/useI18n';
import type { EvidenceAssurance } from '../../types/evidence';
import { ASSURANCE_ORDER, assuranceRank, isWeakAssurance } from './evidenceMeta';

export function AssuranceBadge({ level }: { level: EvidenceAssurance }) {
  const { t } = useI18n();
  const rank = assuranceRank(level);
  const weak = isWeakAssurance(level);
  const name = t(`evidence.provenance.levels.${ASSURANCE_ORDER[rank - 1]}`);
  const label = t('evidence.provenance.assuranceLabel', { level: name });

  return (
    <span
      data-testid="assurance-badge"
      data-level={level}
      data-rank={rank}
      data-weak={weak ? 'true' : 'false'}
      title={label}
      className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full text-[12px] border whitespace-nowrap ${
        weak
          ? 'border-dashed border-border-strong text-ink-muted'
          : 'border-solid border-ink-soft text-ink font-medium'
      }`}
    >
      <span aria-hidden="true" className="inline-flex items-end gap-[2px]">
        {ASSURANCE_ORDER.map((step, i) => (
          <span
            key={step}
            className={`w-[3px] rounded-sm ${i < rank ? 'bg-current' : 'bg-border-default'}`}
            style={{ height: `${5 + i * 2}px` }}
          />
        ))}
      </span>
      <span className="sr-only">{label}</span>
      <span aria-hidden="true">{name}</span>
    </span>
  );
}
