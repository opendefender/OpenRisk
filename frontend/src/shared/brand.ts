// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// Product naming, in one place. The product is "OpenDefender Risk": OpenDefender
// is the parent brand, Risk is the product. Decision D-154.
//
// Only what a person reads goes through here. Technical names (the Go module,
// binaries, env vars, Docker images, database, storage keys) still say openrisk
// and are renamed after the 18 January launch, see D-154.

export const BRAND = {
  parent: 'OpenDefender',
  product: 'Risk',
  full: 'OpenDefender Risk',
} as const;
