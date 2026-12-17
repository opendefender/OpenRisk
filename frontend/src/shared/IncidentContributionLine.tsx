// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// <IncidentContributionLine> (#1664) — one line under the organisation exposure
// saying what the open incidents add to it: "dont 1 incident ouvert : +1,2 pt".
//
// A low exposure beside a running incident reads as a contradiction unless the
// screen says how little the incident weighs in the model. The number is the
// server's `breakdown[].contribution`; this component only formats it.

import { useI18n } from '../hooks/useI18n';
import { formatNumber } from '../i18n/format';
import { incidentContribution, type ScoreResult } from '../services/scoreService';

export function IncidentContributionLine({
  score,
  className = '',
  testId,
}: {
  score: ScoreResult | undefined;
  className?: string;
  testId?: string;
}) {
  const { t, locale } = useI18n();
  const part = incidentContribution(score);
  if (!part) return null;
  return (
    <p className={`m-0 ${className}`} data-testid={testId}>
      {t('common.orgExposure.incidentLine', {
        count: part.openIncidents,
        points: formatNumber(locale, part.contribution, {
          minimumFractionDigits: 1,
          maximumFractionDigits: 1,
        }),
      })}
    </p>
  );
}
