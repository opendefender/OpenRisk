// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package handler_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	billingapp "github.com/opendefender/openrisk/internal/application/billing"
	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/internal/handler"
	"github.com/opendefender/openrisk/internal/infrastructure/repository"
	"github.com/opendefender/openrisk/internal/middleware"
	"github.com/opendefender/openrisk/internal/testsupport/sqliteschema"
	"github.com/opendefender/openrisk/internal/testsupport/testdb"
	pkgbilling "github.com/opendefender/openrisk/pkg/billing"
)

// #1037 — POST /billing/change-plan is reserved to the operator. These tests
// mount the real handler, the real use case, the real repositories and the
// real RequireOperatorKey guard, which is the only guard main.go puts on the
// route (the source-level ratchet in authz_route_coverage_test.go keeps it
// so). The caller is a tenant root, as a person who just signed up would be,
// unless a test says otherwise.

const operatorKeyForTests = "test-operator-key-not-a-secret-0123456789abcdef"

func hashOf(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

type planFixture struct {
	app              *fiber.App
	db               *gorm.DB
	tenantA, tenantB uuid.UUID
	rootA            uuid.UUID
	role             string
}

func newPlanFixture(t *testing.T, keyHash string) *planFixture {
	t.Helper()
	db, err := testdb.Open(t, sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	for _, tbl := range []struct {
		name  string
		model any
	}{
		{"organizations", &domain.Organization{}},
		{"subscriptions", &domain.Subscription{}},
	} {
		if err := db.Exec(`CREATE TABLE ` + tbl.name + ` (id TEXT PRIMARY KEY)`).Error; err != nil {
			t.Fatalf("create %s: %v", tbl.name, err)
		}
		if err := sqliteschema.Reconcile(db, tbl.name, tbl.model); err != nil {
			t.Fatalf("reconcile %s: %v", tbl.name, err)
		}
	}
	if err := db.AutoMigrate(&domain.AuditEvent{}); err != nil {
		t.Fatalf("migrate audit: %v", err)
	}
	f := &planFixture{db: db, tenantA: uuid.New(), tenantB: uuid.New(), rootA: uuid.New()}
	for i, id := range []uuid.UUID{f.tenantA, f.tenantB} {
		org := domain.Organization{ID: id, Name: "Org", Slug: "org-" + string(rune('a'+i)), Plan: domain.OrgPlan("free"), IsActive: true}
		if err := db.Create(&org).Error; err != nil {
			t.Fatalf("seed org: %v", err)
		}
	}

	billingRepo := repository.NewGormBillingRepository(db)
	chain := repository.NewGormAuditChainRepository(db)
	uc := billingapp.NewChangePlanUseCase(repository.NewGormPlanChangeRepository(db, chain))
	svc := billingapp.NewService(billingRepo, pkgbilling.NewRegistry())
	h := handler.NewBillingHandler(svc, pkgbilling.NewRegistry()).WithPlanChange(uc)

	app := fiber.New()
	protected := app.Group("", func(c *fiber.Ctx) error {
		// what the real auth middleware stamps for the tenant root
		middleware.SetContext(c, &middleware.RequestContext{UserID: f.rootA, OrganizationID: f.tenantA})
		role := f.role
		if role == "" {
			role = "root"
		}
		c.Locals("org_roles", map[uuid.UUID]string{f.tenantA: role})
		return c.Next()
	})
	protected.Post("/billing/change-plan", middleware.RequireOperatorKey(keyHash), h.ChangePlan)
	f.app = app
	return f
}

func (f *planFixture) post(t *testing.T, key string, body map[string]any) (int, string) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/billing/change-plan", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("X-OpenRisk-Operator-Key", key)
	}
	res, err := f.app.Test(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func (f *planFixture) subscriptions(t *testing.T) int64 {
	t.Helper()
	var n int64
	if err := f.db.Model(&domain.Subscription{}).Count(&n).Error; err != nil {
		t.Fatalf("count subscriptions: %v", err)
	}
	return n
}

func (f *planFixture) audits(t *testing.T, tenant uuid.UUID) []domain.AuditEvent {
	t.Helper()
	var evs []domain.AuditEvent
	if err := f.db.Where("tenant_id = ?", tenant).Find(&evs).Error; err != nil {
		t.Fatalf("read audit: %v", err)
	}
	return evs
}

func (f *planFixture) orgPlan(t *testing.T, tenant uuid.UUID) string {
	t.Helper()
	var org domain.Organization
	if err := f.db.Where("id = ?", tenant).First(&org).Error; err != nil {
		t.Fatalf("read org: %v", err)
	}
	return string(org.Plan)
}

func TestChangePlan_Success(t *testing.T) {
	f := newPlanFixture(t, hashOf(operatorKeyForTests))

	code, body := f.post(t, operatorKeyForTests, map[string]any{"tenant_id": f.tenantA.String(), "plan": "enterprise", "region": "eu"})
	if code != http.StatusOK {
		t.Fatalf("operator key: status %d, body %s", code, body)
	}

	var sub domain.Subscription
	if err := f.db.Where("organization_id = ?", f.tenantA).First(&sub).Error; err != nil {
		t.Fatalf("subscription not written: %v", err)
	}
	if sub.Plan != "enterprise" || sub.Status != domain.SubActive || sub.Provider != domain.ProviderManual {
		t.Fatalf("subscription = %+v", sub)
	}
	if got := f.orgPlan(t, f.tenantA); got != "enterprise" {
		t.Fatalf("organizations.plan = %q, want enterprise", got)
	}
	if got := f.orgPlan(t, f.tenantB); got != "free" {
		t.Fatalf("another tenant's plan moved to %q", got)
	}

	evs := f.audits(t, f.tenantA)
	if len(evs) != 1 {
		t.Fatalf("want exactly one audit event in the target tenant, got %d", len(evs))
	}
	ev := evs[0]
	if ev.ActorType != domain.AuditActorOperator || ev.EntityType != "subscription" || ev.EntityID != f.tenantA.String() {
		t.Fatalf("audit event = %+v", ev)
	}
	if ev.ActorID == nil || *ev.ActorID != f.rootA {
		t.Fatalf("the accountable login must be recorded, got %v", ev.ActorID)
	}
	if ev.Before["plan"] != "free" || ev.After["plan"] != "enterprise" {
		t.Fatalf("previous/new plan not recorded: before=%v after=%v", ev.Before, ev.After)
	}
	if strings.Contains(ev.Summary+ev.ActorLabel, operatorKeyForTests) || strings.Contains(ev.Summary+ev.ActorLabel, hashOf(operatorKeyForTests)) {
		t.Fatal("the key or its hash reached the audit trail")
	}
	if n := len(f.audits(t, f.tenantB)); n != 0 {
		t.Fatalf("tenant B got %d audit events", n)
	}
}

func TestChangePlan_NotFound(t *testing.T) {
	f := newPlanFixture(t, hashOf(operatorKeyForTests))

	cases := []struct {
		name string
		body map[string]any
	}{
		{"unknown tenant", map[string]any{"tenant_id": uuid.New().String(), "plan": "pro"}},
		{"unknown plan", map[string]any{"tenant_id": f.tenantA.String(), "plan": "platinum"}},
		{"legacy alias is not a plan", map[string]any{"tenant_id": f.tenantA.String(), "plan": "starter"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, body := f.post(t, operatorKeyForTests, tc.body)
			if code != http.StatusNotFound {
				t.Fatalf("status %d, body %s", code, body)
			}
			if f.subscriptions(t) != 0 || f.orgPlan(t, f.tenantA) != "free" || len(f.audits(t, f.tenantA)) != 0 {
				t.Fatal("a refused change wrote something")
			}
		})
	}

	// A malformed or missing tenant id is a validation error, not a lookup.
	for _, id := range []any{"not-a-uuid", ""} {
		code, _ := f.post(t, operatorKeyForTests, map[string]any{"tenant_id": id, "plan": "pro"})
		if code != http.StatusBadRequest {
			t.Fatalf("tenant_id %q: status %d, want 400", id, code)
		}
	}
}

// The route has no role gate: the key alone decides, whatever role the login has.
func TestChangePlan_RoleDoesNotMatter(t *testing.T) {
	f := newPlanFixture(t, hashOf(operatorKeyForTests))
	f.role = "viewer"
	want := map[string]any{"tenant_id": f.tenantA.String(), "plan": "pro"}
	if code, _ := f.post(t, "", want); code != http.StatusForbidden {
		t.Fatalf("viewer without key: %d, want 403", code)
	}
	if f.subscriptions(t) != 0 {
		t.Fatal("a refused request wrote")
	}
	if code, body := f.post(t, operatorKeyForTests, want); code != http.StatusOK {
		t.Fatalf("viewer with key: %d %s", code, body)
	}
}

func TestChangePlan_Unauthorized(t *testing.T) {
	f := newPlanFixture(t, hashOf(operatorKeyForTests))
	want := map[string]any{"tenant_id": f.tenantA.String(), "plan": "enterprise"}

	assertUntouched := func(t *testing.T) {
		t.Helper()
		if f.subscriptions(t) != 0 || f.orgPlan(t, f.tenantA) != "free" || len(f.audits(t, f.tenantA)) != 0 {
			t.Fatal("a refused request changed the database")
		}
	}

	t.Run("tenant root without the key", func(t *testing.T) {
		if code, body := f.post(t, "", want); code != http.StatusForbidden {
			t.Fatalf("status %d, body %s", code, body)
		}
		assertUntouched(t)
	})
	t.Run("wrong key", func(t *testing.T) {
		code, body := f.post(t, "not-the-key", want)
		if code != http.StatusForbidden {
			t.Fatalf("status %d, body %s", code, body)
		}
		if strings.Contains(body, "not-the-key") || strings.Contains(body, hashOf(operatorKeyForTests)) {
			t.Fatal("the response echoes a key or a hash")
		}
		assertUntouched(t)
	})
	t.Run("no hash configured closes the route even for the right key", func(t *testing.T) {
		closed := newPlanFixture(t, "")
		if code, _ := closed.post(t, operatorKeyForTests, want); code != http.StatusForbidden {
			t.Fatalf("status %d, want 403", code)
		}
		if code, _ := closed.post(t, "", map[string]any{"tenant_id": closed.tenantA.String(), "plan": "enterprise"}); code != http.StatusForbidden {
			t.Fatalf("status %d, want 403", code)
		}
		if closed.subscriptions(t) != 0 || closed.orgPlan(t, closed.tenantA) != "free" {
			t.Fatal("a closed route changed the database")
		}
	})
}
