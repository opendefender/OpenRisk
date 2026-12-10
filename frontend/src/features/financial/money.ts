// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// Money display shared by the redesigned dashboard, executive and financial
// screens (#901): amounts read in millions of the tenant's display currency,
// one decimal, in the reader's number conventions ("117,2 M FCFA").

import { formatNumber } from '../../i18n/format';
import type { LocaleCode } from '../../i18n/locales';

/** The label a currency code is shown with. The CFA franc reads as FCFA. */
export function currencyLabel(code: string | undefined): string {
  if (!code || code === 'XAF') return 'FCFA';
  return code;
}

/** Converts a canonical XAF figure into the display currency. */
export function toDisplay(xaf: number, fxRateXaf: number | undefined): number {
  const rate = fxRateXaf && fxRateXaf > 0 ? fxRateXaf : 1;
  return xaf / rate;
}

/** "117,2" for 117 200 000 — the figure the design prints before "M FCFA". */
export function millions(value: number, locale: LocaleCode, digits = 1): string {
  return formatNumber(locale, value / 1e6, {
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  });
}

/** The XAF-per-unit rate one assessment's `display` block was presented at.
 *  The backend presents every figure of an assessment at the same dated rate,
 *  so any non-zero pair gives it; all-zero figures need no rate (#1111). */
export function displayRate(
  amounts: ReadonlyArray<{ xaf: number; value: number }>,
): number | undefined {
  const a = amounts.find((x) => x.value > 0 && x.xaf > 0);
  return a ? a.xaf / a.value : undefined;
}
