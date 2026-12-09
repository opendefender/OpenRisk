// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only

package billing

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/opendefender/openrisk/internal/domain"
)

type memPlanChangeStore struct {
	orgs   map[uuid.UUID]string // tenant -> org plan
	sub    *domain.Subscription
	events []*domain.AuditEvent
	plan   string
}

func (m *memPlanChangeStore) ChangePlan(_ context.Context, tenant uuid.UUID, apply PlanChangeFunc) (*domain.Subscription, error) {
	orgPlan, ok := m.orgs[tenant]
	if !ok {
		return nil, domain.NewNotFoundError("organization", tenant)
	}
	next, ev, err := apply(m.sub, orgPlan)
	if err != nil {
		return nil, err
	}
	m.sub, m.plan = next, next.Plan
	m.events = append(m.events, ev)
	return next, nil
}

type countingCache struct{ n int }

func (c *countingCache) Invalidate(uuid.UUID) { c.n++ }

func TestChangePlan_Success(t *testing.T) {
	tenant, actor := uuid.New(), uuid.New()
	st := &memPlanChangeStore{orgs: map[uuid.UUID]string{tenant: "free"}}
	cache := &countingCache{}
	uc := NewChangePlanUseCase(st).WithCache(cache)

	sub, err := uc.Execute(context.Background(), ChangePlanInput{TenantID: tenant, Plan: " Enterprise ", Region: "eu", ActorID: &actor})
	if err != nil {
		t.Fatal(err)
	}
	if sub.Plan != "enterprise" || sub.Status != domain.SubActive || st.plan != "enterprise" {
		t.Fatalf("sub = %+v", sub)
	}
	if len(st.events) != 1 {
		t.Fatalf("events = %d", len(st.events))
	}
	ev := st.events[0]
	if ev.TenantID != tenant || ev.ActorType != domain.AuditActorOperator || ev.Before["plan"] != "free" || ev.After["plan"] != "enterprise" {
		t.Fatalf("event = %+v", ev)
	}
	if cache.n != 1 {
		t.Fatalf("cache invalidations = %d", cache.n)
	}

	// The operator may end an agreement: free cancels the subscription.
	sub, err = uc.Execute(context.Background(), ChangePlanInput{TenantID: tenant, Plan: "free"})
	if err != nil || sub.Plan != "free" || sub.Status != domain.SubCanceled {
		t.Fatalf("free: %+v %v", sub, err)
	}
	if st.events[1].Before["plan"] != "enterprise" {
		t.Fatalf("previous plan not taken from the subscription: %v", st.events[1].Before)
	}
}

func TestChangePlan_NotFound(t *testing.T) {
	st := &memPlanChangeStore{orgs: map[uuid.UUID]string{}}
	uc := NewChangePlanUseCase(st)
	_, err := uc.Execute(context.Background(), ChangePlanInput{TenantID: uuid.New(), Plan: "pro"})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown tenant: %v", err)
	}
	tenant := uuid.New()
	st.orgs[tenant] = "free"
	for _, p := range []string{"platinum", "", "starter", "self_hosted"} {
		_, err = uc.Execute(context.Background(), ChangePlanInput{TenantID: tenant, Plan: p})
		if !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("plan %q: %v", p, err)
		}
	}
	if st.sub != nil || len(st.events) != 0 {
		t.Fatal("a refused change wrote something")
	}
}

func TestChangePlan_Unauthorized(t *testing.T) {
	// The use case refuses a nil tenant: never "all tenants".
	st := &memPlanChangeStore{orgs: map[uuid.UUID]string{}}
	_, err := NewChangePlanUseCase(st).Execute(context.Background(), ChangePlanInput{TenantID: uuid.Nil, Plan: "pro"})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("nil tenant: %v", err)
	}
}
