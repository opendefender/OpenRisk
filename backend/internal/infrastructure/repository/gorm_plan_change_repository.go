// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	billingapp "github.com/opendefender/openrisk/internal/application/billing"
	"github.com/opendefender/openrisk/internal/domain"
	"gorm.io/gorm"
)

// GormPlanChangeRepository applies an operator plan change atomically: the
// subscription, the organization plan/region and the audit event commit or roll
// back together (#1037).
type GormPlanChangeRepository struct {
	db    *gorm.DB
	chain *GormAuditChainRepository
}

func NewGormPlanChangeRepository(db *gorm.DB, chain *GormAuditChainRepository) *GormPlanChangeRepository {
	return &GormPlanChangeRepository{db: db, chain: chain}
}

// ChangePlan implements billing.PlanChangeStore. Every query filters on the
// target tenant (organizations.id, subscriptions.organization_id,
// audit_events.tenant_id through the chain).
func (r *GormPlanChangeRepository) ChangePlan(ctx context.Context, tenant uuid.UUID, apply billingapp.PlanChangeFunc) (*domain.Subscription, error) {
	var out *domain.Subscription
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var org domain.Organization
		if err := tx.Where("id = ?", tenant).First(&org).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return domain.NewNotFoundError("organization", tenant)
			}
			return err
		}
		var prev *domain.Subscription
		var existing domain.Subscription
		switch err := tx.Where("organization_id = ?", tenant).First(&existing).Error; {
		case err == nil:
			prev = &existing
		case errors.Is(err, gorm.ErrRecordNotFound):
		default:
			return err
		}

		next, ev, err := apply(prev, string(org.Plan))
		if err != nil {
			return err
		}
		if prev == nil {
			if err := tx.Create(next).Error; err != nil {
				return err
			}
		} else {
			next.ID, next.CreatedAt = prev.ID, prev.CreatedAt
			if err := updateInOrganization(tx, tenant, next); err != nil {
				return err
			}
		}

		org.Plan = domain.OrgPlan(next.Plan)
		s := org.GetSettings()
		s["region"] = next.Region
		if err := org.SetSettings(s); err != nil {
			return err
		}
		if err := tx.Model(&domain.Organization{}).Where("id = ?", tenant).
			Updates(map[string]any{"plan": next.Plan, "settings": org.Settings}).Error; err != nil {
			return err
		}
		if err := r.chain.AppendTx(ctx, tx, ev); err != nil {
			return err
		}
		out = next
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
