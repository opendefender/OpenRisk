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
// (D-145), so the 6-word comparison is a reviewer's job, not this test's.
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
			body := strings.NewReplacer("e.g. ", "eg ", "i.e. ", "ie ").Replace(strings.TrimSuffix(d, "."))
			if !strings.HasSuffix(d, ".") || strings.Contains(body, ". ") {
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

// TestProprietaryCatalogues_ChangelogNamesEveryRow ties the hand-written 1.0.1
// changed-row lists in catalog_content.go to the catalogues they describe: the
// D-145 rewrite touched every row, so each list must hold exactly the codes.
func TestProprietaryCatalogues_ChangelogNamesEveryRow(t *testing.T) {
	for _, key := range proprietaryCatalogues {
		cat, _ := Get(key)
		var changed []string
		for _, e := range cat.Changelog {
			if e.Version == "1.0.1" {
				changed = e.Changed
			}
		}
		want := map[string]bool{}
		for _, c := range cat.Controls {
			want[c.ReferenceCode] = true
		}
		got := map[string]bool{}
		for _, code := range changed {
			if got[code] {
				t.Errorf("%s: %s listed twice in the 1.0.1 changelog", key, code)
			}
			got[code] = true
			if !want[code] {
				t.Errorf("%s: 1.0.1 changelog lists %s, which is not a row", key, code)
			}
		}
		for code := range want {
			if !got[code] {
				t.Errorf("%s: row %s is missing from the 1.0.1 changelog", key, code)
			}
		}
	}
}
