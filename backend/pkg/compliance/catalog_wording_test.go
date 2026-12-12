// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package compliance

import (
	"strings"
	"testing"
)

// proprietaryCatalogues are the catalogues whose source text is copyrighted by a
// private body and which ship under D-145 posture B: identifier, title and one
// sentence of our own. Add a key here when a later pack adopts the same posture.
var proprietaryCatalogues = []string{"iso27001-2022", "soc2-tsc", "pci-dss-4.0"}

// signaturePhrases are short formulas of the rights holders' own drafting style.
// They are vocabulary checks only: the source text itself is never committed
// (D-145, rule 9), so the 6-word comparison is a reviewer's job, not this test's.
var signaturePhrases = []string{
	"the entity",            // AICPA Trust Services Criteria
	"shall be",              // ISO / PCI requirement drafting
	"objectives related to", // AICPA
	"to meet its",           // AICPA
}

const maxDescriptionWords = 25

// TestProprietaryCatalogues_OwnWording guards the mechanical part of D-145 (#1479):
// one sentence of at most 25 words, no signature formula of the source.
func TestProprietaryCatalogues_OwnWording(t *testing.T) {
	for _, key := range proprietaryCatalogues {
		cat, ok := Get(key)
		if !ok {
			t.Fatalf("catalogue %q is not registered", key)
		}
		for _, c := range cat.Controls {
			d := strings.TrimSpace(c.Description)
			if n := len(strings.Fields(d)); n == 0 || n > maxDescriptionWords {
				t.Errorf("%s %s: description has %d words, want 1–%d", key, c.ReferenceCode, n, maxDescriptionWords)
			}
			if !strings.HasSuffix(d, ".") || strings.Contains(strings.TrimSuffix(d, "."), ". ") {
				t.Errorf("%s %s: description must be exactly one sentence ending with a full stop", key, c.ReferenceCode)
			}
			lower := strings.ToLower(d)
			for _, p := range signaturePhrases {
				if strings.Contains(lower, p) {
					t.Errorf("%s %s: description uses the source formula %q", key, c.ReferenceCode, p)
				}
			}
		}
	}
}
