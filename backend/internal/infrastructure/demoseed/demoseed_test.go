// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package demoseed

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/opendefender/openrisk/internal/domain"
)

// loadFixture reads the real dev/fixtures/demo.json through the same lookup
// Seed uses, so the test covers the dataset prospects actually see.
func loadFixture(t *testing.T) (fixtureFile, []byte) {
	t.Helper()
	t.Setenv(envFixturesDir, filepath.Join("..", "..", "..", "..", "dev", "fixtures"))
	path, err := locateFixture()
	require.NoError(t, err)
	raw, err := os.ReadFile(path) // #nosec G304 -- test reads the repository fixture
	require.NoError(t, err)
	var fx fixtureFile
	require.NoError(t, json.Unmarshal(raw, &fx))
	require.NotEmpty(t, fx.Risks)
	return fx, raw
}

// band applies the frozen thresholds independently of the code under test.
func band(score float64) domain.CriticalityLevel {
	switch {
	case score >= 7.0:
		return domain.CriticalityCriticalNew
	case score >= 4.0:
		return domain.CriticalityHighNew
	case score >= 2.0:
		return domain.CriticalityMediumNew
	default:
		return domain.CriticalityLowNew
	}
}

// #1203 Definition of Done: every seeded risk carries the band of its own score.
func TestScoreRisk_Success_EveryDemoRiskMatchesEngineBand(t *testing.T) {
	fx, _ := loadFixture(t)
	for _, fr := range fx.Risks {
		score, crit := scoreRisk(fr, fx.Assets)
		want := fr.Probability * fr.Impact * criticalityFactor(fx.Assets, fr.Asset)
		assert.InDelta(t, want, score, 1e-9, fr.Title)
		assert.Equal(t, band(score), crit, "%s (score %.2f)", fr.Title, score)
	}
}

// The case from the report: 0.9 x 9 x 1.0 = 8.1 was shown as "Moyen".
func TestScoreRisk_Success_ReportedCaseIsCritical(t *testing.T) {
	assets := []fixtureAsset{{Name: "grc-tool", Criticality: "MEDIUM"}}
	score, crit := scoreRisk(fixtureRisk{Probability: 0.9, Impact: 9, Asset: "grc-tool"}, assets)
	assert.InDelta(t, 8.1, score, 1e-9)
	assert.Equal(t, domain.CriticalityCriticalNew, crit)
}

// A risk whose asset is not in the fixture scores with the neutral factor 1.0
// and is still banded by the engine.
func TestScoreRisk_NotFound_UnknownAssetUsesNeutralFactor(t *testing.T) {
	score, crit := scoreRisk(fixtureRisk{Probability: 0.5, Impact: 5, Asset: "no-such-asset"}, nil)
	assert.InDelta(t, 2.5, score, 1e-9)
	assert.Equal(t, domain.CriticalityMediumNew, crit)
}

// #1203 criterion 1: the fixture no longer carries a risk criticality, so no
// hand-written band can drift from the score again.
func TestFixture_RisksCarryNoCriticality(t *testing.T) {
	_, raw := loadFixture(t)
	var doc struct {
		Risks []map[string]json.RawMessage `json:"risks"`
	}
	require.NoError(t, json.Unmarshal(raw, &doc))
	for _, r := range doc.Risks {
		_, has := r["criticality"]
		assert.False(t, has, "risk %s still sets criticality in demo.json", r["title"])
	}
}
