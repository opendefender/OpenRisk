// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package billing

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/opendefender/openrisk/internal/domain"
	ent "github.com/opendefender/openrisk/pkg/entitlements"
)

// PlanChangeFunc computes the next subscription and its audit event from the
// tenant's current state. prev is nil when the tenant has no subscription;
// orgPlan is the plan mirrored on the organization row.
type PlanChangeFunc func(prev *domain.Subscription, orgPlan string) (*domain.Subscription, *domain.AuditEvent, error)

// PlanChangeStore applies a plan change atomically: it reads the target tenant's
// organization (domain.ErrNotFound when absent) and subscription, calls apply,
// then writes the subscription, the organization plan/region and the audit event
// in ONE transaction. Every query is scoped to the tenant argument.
type PlanChangeStore interface {
	ChangePlan(ctx context.Context, tenant uuid.UUID, apply PlanChangeFunc) (*domain.Subscription, error)
}

// ChangePlanUseCase is the operator's manual plan change (#1037, D-140). The
// tenant is an input here by design: the caller is the operator of the
// instance, authorised by the operator key at the route, not a member of the
// target tenant.
type ChangePlanUseCase struct {
	store PlanChangeStore
	cache CacheInvalidator
	now   func() time.Time
}

func NewChangePlanUseCase(store PlanChangeStore) *ChangePlanUseCase {
	return &ChangePlanUseCase{store: store, now: time.Now}
}

// WithCache attaches the entitlements cache, invalidated after commit.
func (u *ChangePlanUseCase) WithCache(c CacheInvalidator) *ChangePlanUseCase { u.cache = c; return u }

// ChangePlanInput is what the operator asks for. ActorID is the login the
// request arrived on (the accountable person), nil when unknown.
type ChangePlanInput struct {
	TenantID uuid.UUID
	Plan     string
	Region   string
	ActorID  *uuid.UUID
}

// operatorActorLabel names the credential kind in the audit trail. It is not
// the key and not derived from it.
const operatorActorLabel = "operator-key"

// strictPlan accepts only the four canonical plan names. Unlike
// entitlements.ParsePlan it never falls back to Free and never reads a legacy
// alias: a typo must not silently cancel a customer.
func strictPlan(s string) (ent.Plan, bool) {
	switch p := ent.Plan(strings.ToLower(strings.TrimSpace(s))); p {
	case ent.PlanFree, ent.PlanPro, ent.PlanBusiness, ent.PlanEnterprise:
		return p, true
	}
	return "", false
}

// Execute applies the plan to the target tenant and records who did it.
func (u *ChangePlanUseCase) Execute(ctx context.Context, in ChangePlanInput) (*domain.Subscription, error) {
	if in.TenantID == uuid.Nil {
		return nil, domain.NewValidationError("tenant_id is required")
	}
	plan, ok := strictPlan(in.Plan)
	if !ok {
		return nil, domain.NewNotFoundError("plan", in.Plan)
	}
	now := u.now()

	sub, err := u.store.ChangePlan(ctx, in.TenantID, func(prev *domain.Subscription, orgPlan string) (*domain.Subscription, *domain.AuditEvent, error) {
		prevPlan := orgPlan
		next := &domain.Subscription{OrganizationID: in.TenantID}
		region := string(ent.ParseRegion(in.Region))
		if prev != nil {
			cp := *prev
			next = &cp
			prevPlan = prev.Plan
			if strings.TrimSpace(in.Region) == "" {
				region = prev.Region
			}
		}
		next.Region = region
		if plan == ent.PlanFree {
			next.Plan = string(ent.PlanFree)
			next.Status = domain.SubCanceled
			next.CanceledAt = &now
		} else {
			next.Plan = string(plan)
			next.Status = domain.SubActive
			next.Provider = domain.ProviderManual
			next.ProviderSubscriptionID = ""
			next.CanceledAt = nil
			next.CancelAtPeriodEnd = false
			periodEnd := now.AddDate(0, 1, 0)
			next.CurrentPeriodEnd = &periodEnd
		}
		ev := &domain.AuditEvent{
			ID:            uuid.New(),
			TenantID:      in.TenantID,
			ActorID:       in.ActorID,
			ActorType:     domain.AuditActorOperator,
			ActorLabel:    operatorActorLabel,
			Action:        domain.AuditActionUpdate,
			EntityType:    "subscription",
			EntityID:      in.TenantID.String(),
			Summary:       fmt.Sprintf("plan changed by the operator: %s -> %s", prevPlan, next.Plan),
			Before:        domain.JSONMap{"plan": prevPlan},
			After:         domain.JSONMap{"plan": next.Plan, "region": next.Region},
			ChangedFields: domain.StringList{"plan"},
			Source:        domain.AuditSourceExplicit,
			CreatedAt:     now.UTC(),
		}
		return next, ev, nil
	})
	if err != nil {
		return nil, err
	}
	if u.cache != nil {
		u.cache.Invalidate(in.TenantID)
	}
	return sub, nil
}
