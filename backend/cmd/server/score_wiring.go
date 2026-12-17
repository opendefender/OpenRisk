// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package main

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/opendefender/openrisk/internal/application/compliance"
	"github.com/opendefender/openrisk/internal/application/risk"
	"github.com/opendefender/openrisk/internal/application/score"
	"github.com/opendefender/openrisk/internal/domain/timeframe"
	handlers "github.com/opendefender/openrisk/internal/handler"
	"github.com/opendefender/openrisk/internal/infrastructure/database"
	"github.com/opendefender/openrisk/internal/infrastructure/repository"
	"github.com/opendefender/openrisk/internal/service"
)

// Adapters mapping the existing use cases / legacy services onto the narrow ports
// the score use case declares. Same pattern as executive_wiring.go: the adapter
// lives here, at the composition root, so neither side has to know about the
// other's shape.

// complianceCoverageAdapter turns the gap analysis into the two numbers the
// control-gap factor needs.
type complianceCoverageAdapter struct {
	gaps *compliance.GetGapAnalysisUseCase
}

// ControlTotals returns the tenant's applicable controls and how many are gaps.
func (a complianceCoverageAdapter) ControlTotals(ctx context.Context, tenantID uuid.UUID) (int, int, error) {
	analysis, err := a.gaps.Execute(ctx, tenantID, uuid.Nil)
	if err != nil || analysis == nil {
		return 0, 0, err
	}
	return analysis.TotalControls, analysis.TotalGaps, nil
}

// incidentPressureAdapter exposes the open incident counts by severity from the
// legacy incident service, which is not context-aware and keys on a string tenant.
type incidentPressureAdapter struct {
	svc *service.IncidentService
}

// OpenIncidentCounts returns the tenant's open incidents by severity (#1665).
func (a incidentPressureAdapter) OpenIncidentCounts(_ context.Context, tenantID uuid.UUID) (score.OpenIncidents, error) {
	counts, err := a.svc.OpenIncidentCountsBySeverity(tenantID.String())
	if err != nil {
		return score.OpenIncidents{}, err
	}
	return score.OpenIncidents{
		Low:      counts["low"],
		Medium:   counts["medium"],
		High:     counts["high"],
		Critical: counts["critical"],
	}, nil
}

// newScoreHandler assembles the ONE score endpoint from the already-constructed,
// tenant-scoped sources. Every source is optional in the use case, so a missing
// one degrades its own factor instead of failing the request. It also returns
// the history use case, which the daily snapshot worker shares (#901).
func newScoreHandler(
	riskRepo *repository.GormRiskRepository,
	assetRepo *repository.GormAssetRepository,
	vulnRepo *repository.GormVulnerabilityRepository,
	mitigationRepo repository.MitigationRepository,
	gapUC *compliance.GetGapAnalysisUseCase,
	incidentSvc *service.IncidentService,
	snapshots *repository.GormScoreSnapshotRepository,
) (*handlers.ScoreHandler, *score.HistoryUseCase) {
	uc := score.New().
		WithRiskCounts(riskRepo).
		WithRisk(riskRepo).
		WithRisks(riskRepo).
		WithAssets(assetRepo).
		WithVulnStats(vulnRepo).
		WithVulns(vulnRepo).
		WithMitigations(mitigationRepo).
		WithCompliance(complianceCoverageAdapter{gaps: gapUC}).
		WithIncidents(incidentPressureAdapter{svc: incidentSvc})
	history := score.NewHistory(uc, snapshots)
	return handlers.NewScoreHandler(uc).WithHistory(history), history
}

// postureFiguresAdapter reads the executive view's headline figures for the
// daily snapshot (#903): the annualised exposure, the live critical risks and
// the average compliance coverage. Each source is read on its own; a failure
// leaves that one figure nil rather than failing the snapshot.
type postureFiguresAdapter struct {
	financial *risk.FinancialSummaryUseCase
	gaps      *compliance.GetGapAnalysisUseCase
}

func (a postureFiguresAdapter) Figures(ctx context.Context, tenantID uuid.UUID) score.Figures {
	var f score.Figures
	if a.financial != nil {
		if sum, err := a.financial.Execute(ctx, tenantID); err == nil && sum != nil {
			v := sum.TotalALE.XAF
			f.ALEXAF = &v
		}
	}
	if w, err := timeframe.Parse("all", "", "", time.Now().UTC()); err == nil {
		if stats, err := handlers.ComputeDashboardStats(ctx, database.DB, tenantID, w); err == nil {
			n := int(stats.CriticalLive)
			f.CriticalRisks = &n
		}
	}
	if a.gaps != nil {
		if g, err := a.gaps.Execute(ctx, tenantID, uuid.Nil); err == nil && g != nil && len(g.Frameworks) > 0 {
			var sum float64
			for _, fw := range g.Frameworks {
				sum += fw.PercentComplete
			}
			v := sum / float64(len(g.Frameworks))
			f.CompliancePct = &v
		}
	}
	return f
}
