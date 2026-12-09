// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

// Package orgdeletion (infrastructure) implements the danger-zone ports: the
// tenant purge (TablePurger, purger.go), its metrics (MetricsObserver), and admin
// fan-out notifications (AdminNotifier).
package orgdeletion

import (
	"context"

	"github.com/google/uuid"
	notificationapp "github.com/opendefender/openrisk/internal/application/notification"
	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/pkg/monitoring"
	"gorm.io/gorm"
)

// AdminNotifier fans an in-app notification out to every active admin/root member
// of a tenant. Best-effort — a failed notification never blocks the flow.
type AdminNotifier struct {
	db    *gorm.DB
	notif *notificationapp.UseCase
}

func NewAdminNotifier(db *gorm.DB, notif *notificationapp.UseCase) *AdminNotifier {
	return &AdminNotifier{db: db, notif: notif}
}

func (n *AdminNotifier) NotifyAdmins(ctx context.Context, tenant uuid.UUID, subject, body string) error {
	if n.notif == nil {
		return nil
	}
	var members []domain.OrganizationMember
	if err := n.db.WithContext(ctx).
		Where("organization_id = ? AND is_active = ? AND role IN ?", tenant, true, []string{"admin", "root"}).
		Find(&members).Error; err != nil {
		return err
	}
	for _, m := range members {
		_ = n.notif.NotifyInApp(m.UserID, tenant, domain.NotificationType("org_deletion"), subject, body, nil, "organization")
	}
	return nil
}

// MetricsObserver counts purge outcomes in Prometheus.
type MetricsObserver struct{}

func (MetricsObserver) PurgeCompleted(r *domain.OrgPurgeReport) {
	monitoring.OrgPurgesTotal.WithLabelValues("completed").Inc()
	if r != nil {
		monitoring.OrgPurgeRowsTotal.Add(float64(r.Total))
	}
}

func (MetricsObserver) PurgeFailed() { monitoring.OrgPurgesTotal.WithLabelValues("failed").Inc() }
