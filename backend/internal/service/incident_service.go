// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/infrastructure/database"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// IncidentNotifier delivers an incident alert across the tenant's configured
// channels. Optional and best-effort: a channel outage must never stop an
// incident from being recorded — but a silent one must never look like a
// delivered one either, which is why the caller logs what came back.
type IncidentNotifier interface {
	NotifyDeclared(ctx context.Context, inc *domain.Incident)
	NotifySeverityChanged(ctx context.Context, inc *domain.Incident, from, to string)
}

// PostMortemGate answers whether a critical incident may be closed yet.
type PostMortemGate interface {
	// PublishedReviewExists reports whether a published post-mortem exists, and
	// what is still missing when it does not.
	PublishedReviewExists(ctx context.Context, tenantID string, incidentID uint) (bool, string)
}

// IncidentService handles incident management operations
type IncidentService struct {
	db       *gorm.DB
	notifier IncidentNotifier
	gate     PostMortemGate
}

// NewIncidentService creates a new incident service
func NewIncidentService(db *gorm.DB) *IncidentService {
	return &IncidentService{
		db: db,
	}
}

// WithNotifier attaches multi-channel incident alerting.
func (s *IncidentService) WithNotifier(n IncidentNotifier) *IncidentService {
	s.notifier = n
	return s
}

// WithPostMortemGate attaches the review requirement for closing a critical
// incident. Without it, closure is unguarded — which is the behaviour that let
// critical incidents close with nothing learned.
func (s *IncidentService) WithPostMortemGate(g PostMortemGate) *IncidentService {
	s.gate = g
	return s
}

// CreateIncident creates a new incident
func (s *IncidentService) CreateIncident(tenantID string, req domain.IncidentCreateRequest) (*domain.Incident, error) {
	// Validate severity
	validSeverities := map[string]bool{"critical": true, "high": true, "medium": true, "low": true}
	if !validSeverities[req.Severity] {
		return nil, domain.NewValidationErrorWithFields("invalid incident", []domain.FieldError{{
			Field:   "severity",
			Message: "severity is required and must be one of critical, high, medium, low",
		}})
	}

	// #1520: every risk the incident names must be this tenant's. Checked before
	// anything is written, so a refusal leaves no incident behind.
	riskIDs, err := s.checkRiskIDs(tenantID, req.RiskIDs)
	if err != nil {
		return nil, err
	}

	// Convert assets to JSON
	assetsJSON, _ := json.Marshal(req.ImpactedAssets)

	origin := strings.ToLower(strings.TrimSpace(req.Origin))
	if origin == "" {
		origin = domain.OriginManual
	}

	incident := &domain.Incident{
		TenantID:       tenantID,
		Title:          req.Title,
		Description:    req.Description,
		IncidentType:   req.IncidentType,
		Severity:       req.Severity,
		Status:         "open",
		Source:         req.Source,
		ReportedBy:     req.ReportedBy,
		RiskID:         req.RiskID,
		ImpactedAssets: assetsJSON,
		RiskIDs:        domain.StringList(riskIDs),
		AssetIDs:       domain.StringList(req.AssetIDs),
		Stakeholders:   domain.IncidentStakeholderList(req.Stakeholders),

		Origin:            origin,
		OriginRuleID:      req.OriginRuleID,
		OriginRuleName:    req.OriginRuleName,
		OriginExecutionID: req.OriginExecutionID,
		OriginDetail:      req.OriginDetail,

		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	if err := s.db.Create(incident).Error; err != nil {
		log.Printf("Error creating incident: %v", err)
		return nil, fmt.Errorf("failed to create incident: %w", err)
	}

	// Add initial timeline entry
	opened := "Incident created"
	if domain.IsAutomaticOrigin(origin) {
		opened = "Incident opened automatically"
		if req.OriginRuleName != "" {
			opened += " by rule \"" + req.OriginRuleName + "\""
		}
		if req.OriginDetail != "" {
			opened += " (" + req.OriginDetail + ")"
		}
	}
	if err := s.AddTimelineEntry(incident.ID, "status_change", opened, "open", req.ReportedBy); err != nil {
		log.Printf("Warning: failed to add timeline entry for incident %d: %v", incident.ID, err)
	}

	// Telling people is part of declaring, not a separate step someone remembers.
	if s.notifier != nil {
		s.notifier.NotifyDeclared(context.Background(), incident)
	}

	return incident, nil
}

// checkRiskIDs verifies, with one tenant-scoped query, that each entry of
// risk_ids is a risk of the tenant. An entry that is not a UUID is a validation
// error; a well-formed id that is not the tenant's, foreign or unknown, is
// not-found with the same message for both, so the answer is no existence
// oracle (#1520). Duplicates are collapsed before the lookup.
func (s *IncidentService) checkRiskIDs(tenantID string, riskIDs []string) ([]string, error) {
	if len(riskIDs) == 0 {
		return riskIDs, nil
	}
	tid, err := uuid.Parse(tenantID)
	if err != nil || tid == uuid.Nil {
		return nil, domain.NewUnauthorizedError("no tenant")
	}
	seen := map[uuid.UUID]struct{}{}
	ids := make([]uuid.UUID, 0, len(riskIDs))
	canonical := make([]string, 0, len(riskIDs))
	for _, raw := range riskIDs {
		id, perr := uuid.Parse(strings.TrimSpace(raw))
		if perr != nil {
			return nil, domain.NewValidationError("risk_ids must contain risk ids (UUIDs)")
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
		canonical = append(canonical, id.String())
	}
	var found []string
	if err := s.db.Model(&domain.Risk{}).
		Where("tenant_id = ? AND id IN ?", tid, ids).
		Pluck("id", &found).Error; err != nil {
		return nil, fmt.Errorf("failed to verify risk_ids: %w", err)
	}
	owned := make(map[uuid.UUID]struct{}, len(found))
	for _, f := range found {
		if id, perr := uuid.Parse(f); perr == nil {
			owned[id] = struct{}{}
		}
	}
	for _, id := range ids {
		if _, ok := owned[id]; !ok {
			return nil, domain.NewNotFoundError("risk", id.String())
		}
	}
	return canonical, nil
}

// GetIncident retrieves an incident by ID
func (s *IncidentService) GetIncident(tenantID string, incidentID uint) (*domain.Incident, error) {
	var incident domain.Incident
	// NOTE: no Preload("Risk") — domain.Incident has no Risk association (it only
	// carries a RiskID), and risks use uuid PKs while RiskID is *uint, so the two
	// can't be joined. Eager-loading a non-existent relation errors, which is why
	// this endpoint used to 500. RiskID is returned as-is.
	if err := s.db.Where("tenant_id = ? AND id = ?", tenantID, incidentID).
		First(&incident).Error; err != nil {
		// #1319: a missing or foreign id is the typed ErrNotFound, so the handler
		// answers 404 instead of a 500 that confirms nothing but breaks the
		// oracle-equality rule of the cross-tenant suite.
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("incident not found: %w", domain.ErrNotFound)
		}
		return nil, fmt.Errorf("incident not found: %w", err)
	}
	return &incident, nil
}

// ListIncidents lists incidents with filtering
func (s *IncidentService) ListIncidents(tenantID string, query domain.IncidentQuery) ([]domain.Incident, int64, error) {
	var incidents []domain.Incident
	var total int64

	q := s.db.Where("tenant_id = ?", tenantID)

	// Apply filters
	if query.Status != "" {
		q = q.Where("status = ?", query.Status)
	}
	if query.Severity != "" {
		q = q.Where("severity = ?", query.Severity)
	}
	if query.Type != "" {
		q = q.Where("incident_type = ?", query.Type)
	}
	if query.RiskID != nil {
		q = q.Where("risk_id = ?", *query.RiskID)
	}

	// Count total
	q.Model(&domain.Incident{}).Count(&total)

	// Apply pagination
	if query.Limit == 0 {
		query.Limit = 20
	}

	if err := q.Order("created_at DESC").
		Limit(query.Limit).
		Offset(query.Offset).
		Find(&incidents).Error; err != nil { // no Preload("Risk") — see GetIncident
		return nil, 0, fmt.Errorf("failed to list incidents: %w", err)
	}

	return incidents, total, nil
}

// UpdateIncident updates an incident
func (s *IncidentService) UpdateIncident(tenantID string, incidentID uint, req domain.IncidentUpdateRequest, updatedBy string) (*domain.Incident, error) {
	incident, err := s.GetIncident(tenantID, incidentID)
	if err != nil {
		return nil, err
	}

	// Track status/severity changes for the timeline and for alerting.
	oldStatus := incident.Status
	oldSeverity := incident.Severity

	// Validate status if provided
	if req.Status != "" {
		validStatuses := map[string]bool{"open": true, "in_progress": true, "resolved": true, "closed": true}
		if !validStatuses[req.Status] {
			return nil, fmt.Errorf("invalid status: %s", req.Status)
		}
	}

	// Validate severity if provided
	if req.Severity != "" {
		validSeverities := map[string]bool{"critical": true, "high": true, "medium": true, "low": true}
		if !validSeverities[req.Severity] {
			return nil, domain.NewValidationErrorWithFields("invalid incident", []domain.FieldError{{
				Field:   "severity",
				Message: "severity is required and must be one of critical, high, medium, low",
			}})
		}
	}

	updates := map[string]interface{}{
		"updated_at": time.Now(),
	}

	if req.Title != "" {
		updates["title"] = req.Title
	}
	if req.Description != "" {
		updates["description"] = req.Description
	}
	if req.Status != "" {
		updates["status"] = req.Status
	}
	if req.Severity != "" {
		updates["severity"] = req.Severity
	}
	if req.AssignedTo != "" {
		updates["assigned_to"] = req.AssignedTo
	}
	if req.Resolution != "" {
		updates["resolution"] = req.Resolution
		if req.Status == "resolved" || req.Status == "closed" {
			updates["resolved_at"] = time.Now()
		}
	}

	// A CRITICAL incident may not be closed until its review is published. An
	// incident that closes with nothing learned is how the same incident happens
	// twice.
	closing := req.Status == "closed" || req.Status == "resolved"
	severityNow := incident.Severity
	if req.Severity != "" {
		severityNow = req.Severity
	}
	if closing && oldStatus != req.Status && domain.RequiresPostMortem(severityNow) && s.gate != nil {
		published, missing := s.gate.PublishedReviewExists(context.Background(), tenantID, incidentID)
		if !published {
			detail := "publish its post-mortem first"
			if missing != "" {
				detail = missing
			}
			return nil, domain.NewValidationError(
				"a CRITICAL incident cannot be closed without a published post-mortem — " + detail)
		}
	}

	if err := s.db.Model(incident).Where("tenant_id = ?", incident.TenantID).Updates(updates).Error; err != nil {
		return nil, fmt.Errorf("failed to update incident: %w", err)
	}

	// Add timeline entries for status changes
	if req.Status != "" && req.Status != oldStatus {
		if err := s.AddTimelineEntry(incidentID, "status_change",
			fmt.Sprintf("Status changed from %s to %s", oldStatus, req.Status),
			req.Status, updatedBy); err != nil {
			log.Printf("Warning: failed to add status_change timeline entry for incident %d: %v", incidentID, err)
		}
	}

	if req.AssignedTo != "" {
		if err := s.AddTimelineEntry(incidentID, "assignment",
			fmt.Sprintf("Assigned to %s", req.AssignedTo),
			req.AssignedTo, updatedBy); err != nil {
			log.Printf("Warning: failed to add assignment timeline entry for incident %d: %v", incidentID, err)
		}
	}

	// A severity change is the moment the audience changes: a medium incident
	// that becomes critical needs the people who were not watching it.
	if req.Severity != "" && !strings.EqualFold(req.Severity, oldSeverity) {
		if err := s.AddTimelineEntry(incidentID, "severity_change",
			fmt.Sprintf("Severity changed from %s to %s", oldSeverity, req.Severity),
			req.Severity, updatedBy); err != nil {
			log.Printf("Warning: failed to add severity timeline entry for incident %d: %v", incidentID, err)
		}
		if s.notifier != nil {
			// Re-read so the alert carries the new values, not the pre-image.
			if fresh, err := s.GetIncident(tenantID, incidentID); err == nil {
				s.notifier.NotifySeverityChanged(context.Background(), fresh, oldSeverity, req.Severity)
			}
		}
	}

	return incident, nil
}

// DeleteIncident soft deletes an incident
func (s *IncidentService) DeleteIncident(tenantID string, incidentID uint) error {
	res := s.db.Where("tenant_id = ? AND id = ?", tenantID, incidentID).
		Delete(&domain.Incident{})
	if res.Error != nil {
		return fmt.Errorf("failed to delete incident: %w", res.Error)
	}
	// #1319: deleting a row that is not this tenant's affects nothing and must
	// say so, with the same answer as an id that never existed.
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ownsIncident verifies that the incident belongs to the given tenant.
// Returns domain.ErrNotFound when the incident does not exist for that tenant,
// so callers never expose (or mutate) another tenant's incident by guessing its
// sequential integer ID (RULE #2: filter by tenant_id on every DB query).
func (s *IncidentService) ownsIncident(tenantID string, incidentID uint) error {
	var count int64
	if err := s.db.Model(&domain.Incident{}).
		Where("id = ? AND tenant_id = ?", incidentID, tenantID).
		Count(&count).Error; err != nil {
		return fmt.Errorf("failed to verify incident ownership: %w", err)
	}
	if count == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// AddTimelineEntry adds an event to incident timeline
func (s *IncidentService) AddTimelineEntry(incidentID uint, eventType, message, metadata, createdBy string) error {
	entry := domain.IncidentTimeline{
		IncidentID: incidentID,
		EventType:  eventType,
		Message:    message,
		CreatedBy:  createdBy,
		CreatedAt:  time.Now(),
	}

	if metadata != "" {
		entry.Metadata = datatypes.JSON([]byte(fmt.Sprintf(`{"data":"%s"}`, metadata)))
	}

	if err := s.db.Create(&entry).Error; err != nil {
		log.Printf("Error adding timeline entry: %v", err)
		return fmt.Errorf("failed to add timeline entry: %w", err)
	}

	return nil
}

// GetTimeline retrieves incident timeline (tenant-scoped)
func (s *IncidentService) GetTimeline(tenantID string, incidentID uint) ([]domain.IncidentTimeline, error) {
	if err := s.ownsIncident(tenantID, incidentID); err != nil {
		return nil, err
	}
	var timeline []domain.IncidentTimeline
	if err := s.db.Where("incident_id = ?", incidentID).
		Order("created_at ASC").
		Find(&timeline).Error; err != nil {
		return nil, fmt.Errorf("failed to get timeline: %w", err)
	}
	return timeline, nil
}

// CreateIncidentAction creates a mitigation action for incident (tenant-scoped)
func (s *IncidentService) CreateIncidentAction(tenantID string, incidentID uint, title, description string, dueDate time.Time, assignedTo string) (*domain.IncidentAction, error) {
	if err := s.ownsIncident(tenantID, incidentID); err != nil {
		return nil, err
	}
	action := &domain.IncidentAction{
		IncidentID:  incidentID,
		Title:       title,
		Description: description,
		DueDate:     dueDate,
		AssignedTo:  assignedTo,
		Status:      "pending",
		Priority:    "high",
		CreatedAt:   time.Now(),
	}

	if err := s.db.Create(action).Error; err != nil {
		return nil, fmt.Errorf("failed to create action: %w", err)
	}

	return action, nil
}

// GetIncidentActions retrieves all actions for incident (tenant-scoped)
func (s *IncidentService) GetIncidentActions(tenantID string, incidentID uint) ([]domain.IncidentAction, error) {
	if err := s.ownsIncident(tenantID, incidentID); err != nil {
		return nil, err
	}
	var actions []domain.IncidentAction
	if err := s.db.Where("incident_id = ?", incidentID).
		Order("created_at ASC").
		Find(&actions).Error; err != nil {
		return nil, fmt.Errorf("failed to get actions: %w", err)
	}
	return actions, nil
}

// UpdateIncidentAction updates action status (tenant-scoped: the action's parent
// incident must belong to the tenant, so an integer actionID from another tenant
// can never be mutated).
func (s *IncidentService) UpdateIncidentAction(tenantID string, actionID uint, status string) error {
	// Resolve the action's parent incident and confirm tenant ownership.
	var action domain.IncidentAction
	if err := s.db.Where("id = ?", actionID).First(&action).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.ErrNotFound
		}
		return fmt.Errorf("failed to load action: %w", err)
	}
	if err := s.ownsIncident(tenantID, action.IncidentID); err != nil {
		return err
	}
	if err := s.db.Model(&domain.IncidentAction{}).
		Where("id = ?", actionID).
		Updates(map[string]interface{}{"status": status, "updated_at": time.Now()}).Error; err != nil {
		return fmt.Errorf("failed to update action: %w", err)
	}
	return nil
}

// CountByOrigin counts a tenant's incidents per origin, for the "where do
// incidents come from?" page. Returning real counts alongside the catalogue is
// what stops that page from being a brochure: a source that has never fired
// shows zero rather than implying it is in use.
//
// The "_total" key carries the tenant's overall count.
func (s *IncidentService) CountByOrigin(tenantID string) map[string]int64 {
	out := map[string]int64{}
	var rows []struct {
		Origin string
		Count  int64
	}
	s.db.Model(&domain.Incident{}).
		Where("tenant_id = ?", tenantID).
		Select("COALESCE(NULLIF(origin, ''), 'manual') AS origin, COUNT(*) AS count").
		Group("origin").
		Scan(&rows)
	var total int64
	for _, r := range rows {
		out[r.Origin] = r.Count
		total += r.Count
	}
	out["_total"] = total
	return out
}

// GetIncidentStats returns statistics for a tenant
func (s *IncidentService) GetIncidentStats(tenantID string) map[string]interface{} {
	stats := make(map[string]interface{})

	var total, open, resolved, critical int64
	s.db.Where("tenant_id = ?", tenantID).Model(&domain.Incident{}).Count(&total)
	s.db.Where("tenant_id = ? AND status = ?", tenantID, "open").Model(&domain.Incident{}).Count(&open)
	s.db.Where("tenant_id = ? AND status IN ?", tenantID, []string{"resolved", "closed"}).Model(&domain.Incident{}).Count(&resolved)
	s.db.Where("tenant_id = ? AND severity = ?", tenantID, "critical").Model(&domain.Incident{}).Count(&critical)

	stats["total_incidents"] = total
	stats["open_incidents"] = open
	stats["resolved_incidents"] = resolved
	stats["critical_incidents"] = critical

	// Prevent division by zero
	if total > 0 {
		stats["resolution_rate"] = float64(resolved) / float64(total) * 100
	} else {
		stats["resolution_rate"] = 0.0
	}

	return stats
}

// OpenIncidentCountsBySeverity counts the tenant's open incidents by severity,
// for the organisation score (#1665). Open means open, in_progress (the status
// the incident API writes for an incident under way) or investigating (older
// rows), as the Action Center reads it (#902). A resolved or closed incident
// counts for nothing. One tenant-scoped query; an empty or nil tenant is refused
// rather than counted across every tenant.
func (s *IncidentService) OpenIncidentCountsBySeverity(tenantID string) (map[string]int, error) {
	if tenantID == "" || tenantID == uuid.Nil.String() {
		return nil, domain.ErrForbidden
	}
	var rows []struct {
		Severity string
		Count    int
	}
	err := s.db.Model(&domain.Incident{}).
		Where("tenant_id = ? AND status IN ?", tenantID, []string{"open", "in_progress", "investigating"}).
		Select("severity, COUNT(*) AS count").
		Group("severity").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, r := range rows {
		out[r.Severity] = r.Count
	}
	return out, nil
}

// IncidentTrendData is one month of the incident histogram.
type IncidentTrendData struct {
	Month    string
	Total    int
	Critical int
	High     int
}

// IncidentAnalyticsData is the incident slice consumed by the executive dashboard
// (spec §11). Kept as a plain service struct so this legacy service stays
// decoupled from the application layer — a thin adapter in main.go maps it onto
// the dashboard port.
type IncidentAnalyticsData struct {
	Total          int
	OpenCount      int
	CriticalOpen   int
	AvgMTTRDays    float64
	ResolutionRate float64
	Trend          []IncidentTrendData
}

// GetIncidentAnalytics computes tenant incident analytics for the executive
// dashboard: open/critical volume, mean-time-to-resolve (over resolved incidents),
// resolution rate and a monthly trend for the last `months` months. Tenant-scoped
// on every query.
func (s *IncidentService) GetIncidentAnalytics(tenantID string, months int) (*IncidentAnalyticsData, error) {
	if months <= 0 {
		months = 6
	}
	out := &IncidentAnalyticsData{Trend: []IncidentTrendData{}}

	var total, open, resolved, criticalOpen int64
	s.db.Model(&domain.Incident{}).Where("tenant_id = ?", tenantID).Count(&total)
	s.db.Model(&domain.Incident{}).Where("tenant_id = ? AND status IN ?", tenantID, []string{"open", "investigating"}).Count(&open)
	s.db.Model(&domain.Incident{}).Where("tenant_id = ? AND status IN ?", tenantID, []string{"resolved", "closed"}).Count(&resolved)
	s.db.Model(&domain.Incident{}).Where("tenant_id = ? AND severity = ? AND status IN ?", tenantID, "critical", []string{"open", "investigating"}).Count(&criticalOpen)

	out.Total = int(total)
	out.OpenCount = int(open)
	out.CriticalOpen = int(criticalOpen)
	if total > 0 {
		out.ResolutionRate = float64(resolved) / float64(total) * 100
	}

	// Mean time to resolve (days) over incidents that carry a resolved_at.
	var mttr struct{ AvgDays float64 }
	s.db.Model(&domain.Incident{}).
		Where("tenant_id = ? AND resolved_at IS NOT NULL", tenantID).
		Select("COALESCE(AVG(EXTRACT(EPOCH FROM (resolved_at - created_at)) / 86400.0), 0) AS avg_days").
		Scan(&mttr)
	out.AvgMTTRDays = mttr.AvgDays

	// Monthly trend over the window.
	now := time.Now().UTC()
	since := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -(months - 1), 0)
	type trendRow struct {
		Month    string
		Total    int
		Critical int
		High     int
	}
	var rows []trendRow
	s.db.Model(&domain.Incident{}).
		Where("tenant_id = ? AND created_at >= ?", tenantID, since).
		Select("to_char(created_at, 'YYYY-MM') AS month, " +
			"COUNT(*) AS total, " +
			"COUNT(*) FILTER (WHERE severity = 'critical') AS critical, " +
			"COUNT(*) FILTER (WHERE severity = 'high') AS high").
		Group("month").
		Order("month").
		Scan(&rows)
	for _, r := range rows {
		out.Trend = append(out.Trend, IncidentTrendData{Month: r.Month, Total: r.Total, Critical: r.Critical, High: r.High})
	}
	return out, nil
}

// GetIncidentMetrics retrieves comprehensive incident analytics metrics
func (s *IncidentService) GetIncidentMetrics(tenantID string) map[string]interface{} {
	metrics := make(map[string]interface{})

	// Get status breakdown
	var statusBreakdown []struct {
		Status string
		Count  int64
	}
	database.DB.Where("tenant_id = ?", tenantID).
		Model(&domain.Incident{}).
		Group("status").
		Select("status, count(*) as count").
		Scan(&statusBreakdown)

	// Get severity breakdown
	var severityBreakdown []struct {
		Severity string
		Count    int64
	}
	database.DB.Where("tenant_id = ?", tenantID).
		Model(&domain.Incident{}).
		Group("severity").
		Select("severity, count(*) as count").
		Scan(&severityBreakdown)

	// Get incident type breakdown
	var typeBreakdown []struct {
		IncidentType string
		Count        int64
	}
	s.db.Where("tenant_id = ?", tenantID).
		Model(&domain.Incident{}).
		Group("incident_type").
		Select("incident_type, count(*) as count").
		Scan(&typeBreakdown)

	// Calculate MTTR (Mean Time To Resolve)
	var mttrData []struct {
		ResolvedAt *time.Time
		CreatedAt  time.Time
	}
	s.db.Where("tenant_id = ? AND status IN ?", tenantID, []string{"resolved", "closed"}).
		Model(&domain.Incident{}).
		Select("resolved_at, created_at").
		Scan(&mttrData)

	var totalResolutionTime int64
	if len(mttrData) > 0 {
		for _, incident := range mttrData {
			if incident.ResolvedAt != nil {
				totalResolutionTime += incident.ResolvedAt.Sub(incident.CreatedAt).Nanoseconds()
			}
		}
		metrics["mttr_hours"] = float64(totalResolutionTime) / float64(len(mttrData)) / 3.6e12
	}

	// Get trend data (incidents per day, last 30 days)
	var trendData []struct {
		Date  time.Time
		Count int64
	}
	s.db.Where("tenant_id = ? AND created_at > ?", tenantID, time.Now().AddDate(0, 0, -30)).
		Model(&domain.Incident{}).
		Group("DATE(created_at)").
		Select("DATE(created_at) as date, count(*) as count").
		Order("date").
		Scan(&trendData)

	metrics["status_breakdown"] = statusBreakdown
	metrics["severity_breakdown"] = severityBreakdown
	metrics["incident_type_breakdown"] = typeBreakdown
	metrics["trend_30_days"] = trendData

	return metrics
}

// BulkUpdateIncidentStatus updates multiple incidents' status
func (s *IncidentService) BulkUpdateIncidentStatus(tenantID string, incidentIDs []uint, status string) error {
	if len(incidentIDs) == 0 {
		return fmt.Errorf("no incident IDs provided")
	}

	// Validate status value
	validStatuses := map[string]bool{"open": true, "in_progress": true, "resolved": true, "closed": true}
	if !validStatuses[status] {
		return fmt.Errorf("invalid status: %s", status)
	}

	if err := s.db.Where("tenant_id = ? AND id IN ?", tenantID, incidentIDs).
		Model(&domain.Incident{}).
		Updates(map[string]interface{}{
			"status":     status,
			"updated_at": time.Now(),
		}).Error; err != nil {
		return fmt.Errorf("failed to bulk update incidents: %w", err)
	}

	return nil
}

// GetIncidentTrendData returns incidents grouped by time period
func (s *IncidentService) GetIncidentTrendData(tenantID string, days int) ([]map[string]interface{}, error) {
	var results []struct {
		Date  string
		Count int64
	}

	query := fmt.Sprintf("DATE_TRUNC('day', created_at)")
	if s.db.Dialector.Name() == "sqlite" {
		query = "DATE(created_at)"
	}

	if err := s.db.Where("tenant_id = ? AND created_at > ?", tenantID, time.Now().AddDate(0, 0, -days)).
		Model(&domain.Incident{}).
		Group(query).
		Select(query + " as date, count(*) as count").
		Order("date").
		Scan(&results).Error; err != nil {
		return nil, fmt.Errorf("failed to get trend data: %w", err)
	}

	var trendData []map[string]interface{}
	for _, result := range results {
		trendData = append(trendData, map[string]interface{}{
			"date":  result.Date,
			"count": result.Count,
		})
	}

	return trendData, nil
}
