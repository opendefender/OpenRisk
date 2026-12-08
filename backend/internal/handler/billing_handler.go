// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package handler

import (
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	billingapp "github.com/opendefender/openrisk/internal/application/billing"
	pkgbilling "github.com/opendefender/openrisk/pkg/billing"
	ent "github.com/opendefender/openrisk/pkg/entitlements"
)

// BillingHandler exposes the self-service billing surface: current subscription +
// usage, start a no-card trial, open a checkout, change plan, cancel.
type BillingHandler struct {
	svc      *billingapp.Service
	gateways *pkgbilling.Registry
	planUC   *billingapp.ChangePlanUseCase
}

// NewBillingHandler builds the handler.
func NewBillingHandler(svc *billingapp.Service, gateways *pkgbilling.Registry) *BillingHandler {
	return &BillingHandler{svc: svc, gateways: gateways}
}

// WithPlanChange attaches the operator's manual plan change use case (#1037).
func (h *BillingHandler) WithPlanChange(uc *billingapp.ChangePlanUseCase) *BillingHandler {
	h.planUC = uc
	return h
}

// GetBilling handles GET /billing → subscription + invoices + configured providers.
func (h *BillingHandler) GetBilling(c *fiber.Ctx) error {
	sub, invoices, err := h.svc.Get(c.UserContext(), tenantID(c))
	if err != nil {
		return writeAppError(c, err)
	}
	providers := []string{}
	if h.gateways != nil {
		for _, p := range h.gateways.Configured() {
			providers = append(providers, string(p))
		}
	}
	return c.JSON(fiber.Map{
		"subscription":         sub,
		"invoices":             invoices,
		"configured_providers": providers,
		"trial_days":           ent.TrialDays,
	})
}

type planInput struct {
	Plan     string `json:"plan"`
	Region   string `json:"region"`
	Provider string `json:"provider"`
}

// StartTrial handles POST /billing/trial — 14-day, no-credit-card trial.
func (h *BillingHandler) StartTrial(c *fiber.Ctx) error {
	var in planInput
	if err := c.BodyParser(&in); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid body"})
	}
	sub, err := h.svc.StartTrial(c.UserContext(), tenantID(c), in.Plan, in.Region)
	if err != nil {
		return billingError(c, err)
	}
	return c.Status(fiber.StatusCreated).JSON(sub)
}

// Checkout handles POST /billing/checkout — opens a hosted payment session.
func (h *BillingHandler) Checkout(c *fiber.Ctx) error {
	var in planInput
	if err := c.BodyParser(&in); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid body"})
	}
	email := ""
	sess, err := h.svc.Checkout(c.UserContext(), tenantID(c), in.Plan, in.Region, email, pkgbilling.Provider(in.Provider))
	if err != nil {
		return billingError(c, err)
	}
	return c.JSON(sess)
}

// changePlanInput is the operator's request. The tenant is in the body because
// the caller is the operator of the instance, not a member of the target tenant
// (D-138); it is never read from the session.
type changePlanInput struct {
	TenantID string `json:"tenant_id"`
	Plan     string `json:"plan"`
	Region   string `json:"region"`
}

// ChangePlan handles POST /billing/change-plan — the operator applies a plan by
// hand (Enterprise agreed by sales, or the end of an agreement). The route is
// behind RequireOperatorKey: a tenant admin or root gets 403 (#1037). Parsing
// and delegation only; the use case owns the rules and the audit event.
func (h *BillingHandler) ChangePlan(c *fiber.Ctx) error {
	var in changePlanInput
	if err := c.BodyParser(&in); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid body"})
	}
	tenant, err := uuid.Parse(in.TenantID)
	if err != nil || tenant == uuid.Nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "tenant_id must be a valid UUID"})
	}
	if h.planUC == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "plan changes are not available"})
	}
	var actor *uuid.UUID
	if id := userID(c); id != uuid.Nil {
		actor = &id
	}
	sub, err := h.planUC.Execute(c.UserContext(), billingapp.ChangePlanInput{
		TenantID: tenant, Plan: in.Plan, Region: in.Region, ActorID: actor,
	})
	if err != nil {
		return writeAppError(c, err) // typed errors only; never err.Error()
	}
	return c.JSON(sub)
}

// Cancel handles POST /billing/cancel.
func (h *BillingHandler) Cancel(c *fiber.Ctx) error {
	sub, err := h.svc.Cancel(c.UserContext(), tenantID(c))
	if err != nil {
		return billingError(c, err)
	}
	return c.JSON(sub)
}

// billingError maps billing service errors to sensible HTTP statuses.
func billingError(c *fiber.Ctx, err error) error {
	switch err {
	case billingapp.ErrInvalidPlan:
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	case billingapp.ErrAlreadySubscribed:
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": err.Error()})
	case billingapp.ErrNoGateway:
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"error": "Aucun moyen de paiement n'est configuré sur cette instance. Contactez OpenRisk pour activer votre plan.",
			"code":  "no_gateway",
		})
	default:
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
}
