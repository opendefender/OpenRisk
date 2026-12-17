// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package compliance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// #1181: every framework the seed fixtures create names a catalogue that is
// registered and importable, under the edition that catalogue holds. An unknown
// key used to make scripts/seed-e2e.mjs fall back to whichever catalogue came
// first, so "[E2E] ISO 27001" held Cameroon's ANTIC text.
func TestSeedFixtures_FrameworkCatalogKeysAreRegistered(t *testing.T) {
	for _, name := range []string{"dev-dataset.json", "e2e-dataset.json"} {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("..", "..", "..", "dev", "fixtures", name))
			require.NoError(t, err)
			var ds struct {
				Frameworks []struct {
					Name       string `json:"name"`
					Version    string `json:"version"`
					CatalogKey string `json:"catalog_key"`
				} `json:"frameworks"`
			}
			require.NoError(t, json.Unmarshal(raw, &ds))
			require.NotEmpty(t, ds.Frameworks)

			seen := map[string]string{}
			for _, fw := range ds.Frameworks {
				if fw.CatalogKey == "" {
					continue // a framework left empty on purpose
				}
				cat, ok := Get(fw.CatalogKey)
				if !assert.True(t, ok, "%s: catalog_key %q is not registered", fw.Name, fw.CatalogKey) {
					continue
				}
				assert.True(t, cat.Available && !cat.Withdrawn, "%s: catalogue %q cannot be imported", fw.Name, fw.CatalogKey)
				assert.Equal(t, cat.Version, fw.Version, "%s: the version label names another edition than %q holds", fw.Name, fw.CatalogKey)
				if other, dup := seen[fw.CatalogKey]; dup {
					t.Errorf("%s and %s both seed catalogue %q", other, fw.Name, fw.CatalogKey)
				}
				seen[fw.CatalogKey] = fw.Name
			}
		})
	}
}
