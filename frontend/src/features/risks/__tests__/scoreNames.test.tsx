// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// #1664 — the two risk scores carry their name and their scale.
//
// Risk.Score (P × I × asset criticality) is 0–30; the SmartScore is a 0–100
// priority. Shown bare, side by side, a "12" and a "64" for the same risk read
// as a contradiction. These are the contracts that keep them apart.

import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';

import fr from '../../../locales/fr.json';
import en from '../../../locales/en.json';
import { formatScoreOf30, RISK_SCORE_MAX } from '../riskFormat';
import { riskCsvColumns } from '../riskExport';
import { SmartRiskRadar } from '../components/SmartRiskRadar';
import type { SmartRiskScore } from '../smartScoreService';

type Tree = { [k: string]: string | Tree };

/** Reads a key straight from a catalogue, so the test pins the shipped copy. */
const lookup = (catalog: Tree) => (key: string) => {
  const leaf = key
    .split('.')
    .reduce<string | Tree | undefined>(
      (node, part) => (typeof node === 'object' ? node[part] : undefined),
      catalog,
    );
  if (typeof leaf !== 'string') throw new Error(`missing key ${key}`);
  return leaf;
};
const frT = lookup(fr as unknown as Tree);
const enT = lookup(en as unknown as Tree);

describe('Risk.Score — "Score P×I×C 12,0/30"', () => {
  it('prints the scale of the frozen formula, 1 × 10 × 3', () => {
    expect(RISK_SCORE_MAX).toBe(30);
    expect(formatScoreOf30('fr', 12)).toBe('12,0/30');
    expect(formatScoreOf30('en', 12)).toBe('12.0/30');
  });

  it('prints no scale when there is no value', () => {
    expect(formatScoreOf30('fr', null)).toBe('—');
    expect(formatScoreOf30('en', undefined)).toBe('—');
  });

  it('names the score the same way in the register column and the drawer header', () => {
    expect(frT('risks.scoreName')).toBe('Score P×I×C');
    expect(enT('risks.scoreName')).toBe('P×I×C score');
    expect(frT('riskRegister.col.score')).toBe(frT('risks.scoreName'));
    expect(enT('riskRegister.col.score')).toBe(enT('risks.scoreName'));
    expect(`${frT('risks.scoreName')} ${formatScoreOf30('fr', 12)}`).toBe('Score P×I×C 12,0/30');
    expect(`${enT('risks.scoreName')} ${formatScoreOf30('en', 12)}`).toBe('P×I×C score 12.0/30');
  });

  it('names the scale in the CSV header, and keeps the cells plain numbers', () => {
    const money = { entitled: false, currency: 'FCFA', code: 'XAF', toDisplay: (x: number) => x };
    for (const [locale, label, inherent, residual] of [
      ['fr', frT, 'Score P×I×C inhérent (sur 30)', 'Score P×I×C résiduel (sur 30)'],
      ['en', enT, 'Inherent P×I×C score (out of 30)', 'Residual P×I×C score (out of 30)'],
    ] as const) {
      const cols = riskCsvColumns({ locale, money, label });
      expect(cols.find((c) => c.key === 'score')?.header).toBe(inherent);
      expect(cols.find((c) => c.key === 'residual')?.header).toBe(residual);
    }
    const score = riskCsvColumns({ locale: 'fr', money, label: frT }).find(
      (c) => c.key === 'score',
    )!;
    expect(score.exportValue?.({ score: 12 } as never)).toBe('12,0');
  });
});

describe('SmartScore — "Priorité (SmartScore) 64/100"', () => {
  const smart: SmartRiskScore = {
    score: 64,
    criticality: 'high',
    explanation: '',
    factors: [
      {
        key: 'vulnerabilities',
        label: 'Vulnérabilités',
        weight: 1,
        value: 0.64,
        contribution: 64,
        detail: '',
      },
    ],
  };

  it('labels the drawer tab as a priority', () => {
    expect(frT('riskRegister.drawer.tab.smart')).toBe('Priorité (SmartScore)');
    expect(enT('riskRegister.drawer.tab.smart')).toBe('Priority (SmartScore)');
  });

  it('labels the headline as a priority on 0–100, in each language', () => {
    const { unmount } = render(<SmartRiskRadar data={smart} lang="fr" />);
    expect(screen.getByText('Priorité (SmartScore)')).toBeInTheDocument();
    expect(screen.getByText('64')).toBeInTheDocument();
    expect(screen.getByText('/ 100')).toBeInTheDocument();
    unmount();
    render(<SmartRiskRadar data={smart} lang="en" />);
    expect(screen.getByText('Priority (SmartScore)')).toBeInTheDocument();
  });
});
