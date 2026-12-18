// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// OpenDefender Risk brand mark and wordmark.
//
// The mark is a tilted ring, heavy at the lower left and thin at the upper
// right. It is one evenodd path (outer ellipse, then the offset inner ellipse
// as the hole), so it stays crisp in one colour on the accent tiles and takes
// the brand gradient when it stands on its own. The same geometry is in
// public/brand/*.svg and public/favicon.svg; change them together.

import { useId, type CSSProperties } from 'react';
import { BRAND } from './brand';

// Ring in a 24 x 24 box: outer ellipse, then the inner one (the hole).
const LOGO_PATH =
  'M19.98 5.77A10.12 7.31 -38 1 1 4.02 18.23A10.12 7.31 -38 1 1 19.98 5.77Z' +
  'M18.44 6.94A6.75 3.82 -38 1 1 7.81 15.26A6.75 3.82 -38 1 1 18.44 6.94Z';

interface LogoProps {
  size?: number;
  className?: string;
  title?: string;
  /** `mono` follows currentColor (for accent tiles); `color` uses the brand gradient. */
  tone?: 'mono' | 'color';
}

export function OpenRiskLogo({
  size = 20,
  className,
  title = BRAND.full,
  tone = 'mono',
}: LogoProps) {
  const gradientId = `brand-ring-${useId().replace(/:/g, '')}`;
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      className={className}
      role="img"
      aria-label={title || undefined}
      aria-hidden={title ? undefined : true}
    >
      {title && <title>{title}</title>}
      {tone === 'color' && (
        <defs>
          <linearGradient
            id={gradientId}
            x1="3"
            y1="19.5"
            x2="21.75"
            y2="3.75"
            gradientUnits="userSpaceOnUse"
          >
            {/* eslint-disable openrisk/no-raw-colors -- brand gradient, same in both themes */}
            <stop offset="0" stopColor="#2f6df6" />
            <stop offset=".55" stopColor="#5b63f8" />
            <stop offset="1" stopColor="#8b5cf6" />
            {/* eslint-enable openrisk/no-raw-colors */}
          </linearGradient>
        </defs>
      )}
      <path
        d={LOGO_PATH}
        fill={tone === 'color' ? `url(#${gradientId})` : 'currentColor'}
        fillRule="evenodd"
        clipRule="evenodd"
      />
    </svg>
  );
}

interface BrandWordmarkProps {
  /** Font size of "Risk" in px. "OpenDefender" sits smaller above it. */
  size?: number;
  className?: string;
  style?: CSSProperties;
  /** Text after the product name on the same line, e.g. "· Status". */
  suffix?: string;
}

// "OpenDefender" small and quiet above "Risk" bold, like the lockup in
// public/brand/opendefender-risk-*.svg. Colour comes from the parent.
export function BrandWordmark({ size = 17, className, style, suffix }: BrandWordmarkProps) {
  return (
    <span
      className={['inline-flex flex-col whitespace-nowrap', className].filter(Boolean).join(' ')}
      style={{ lineHeight: 1, ...style }}
    >
      <span
        style={{
          fontSize: Math.round(size * 1.24) / 2,
          fontWeight: 600,
          letterSpacing: '0.01em',
          opacity: 0.62,
          marginBottom: Math.round(size * 0.14),
        }}
      >
        {BRAND.parent}
      </span>
      <span className="disp" style={{ fontSize: size, fontWeight: 700, letterSpacing: '-0.01em' }}>
        {BRAND.product}
        {suffix && <span style={{ fontWeight: 500, opacity: 0.7 }}> {suffix}</span>}
      </span>
    </span>
  );
}

export default OpenRiskLogo;
