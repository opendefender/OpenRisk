// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package handler

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apprealtime "github.com/opendefender/openrisk/internal/application/realtime"
	rt "github.com/opendefender/openrisk/pkg/realtime"
)

// #527 — the three legacy SSE endpoints deprecated by #347 are removed.
//
// That the routes are gone, and that the Agent's own stream is not, is asserted
// on the real router by security/routes TestRemovedRoutes_StayRemoved. What
// stays here: the removed endpoints' Link header sent clients to the API
// reference, so the reference must still tell them what happened; and the
// mitigation successor must still deliver what the removed stream delivered.

// A reader arriving from an old Link header (…#deprecated-endpoints) must find
// a removal note naming the change, and each successor.
func TestRemovedSSEEndpoints_APIReferenceKeepsTheRemovalNote(t *testing.T) {
	doc, err := readRepoFile("docs/API_REFERENCE.md")
	require.NoError(t, err, "criterion 6 of #527 cannot be checked without the API reference")

	assert.Contains(t, doc, `<a id="deprecated-endpoints"></a>`,
		"the anchor the removed endpoints' Link header points at must still resolve")
	assert.Contains(t, doc, "## Removed endpoints",
		"the deprecation table becomes a removal note, it is not deleted")
	assert.Contains(t, doc, "#527", "the note names the change that removed them")

	for _, path := range []string{
		"/mitigations/events",
		"/scanner/events",
		"/reports/{reportId}/progress",
		"/realtime/events?aggregates=mitigation",
		"/scanner/jobs",
		"/reports/{reportId}",
	} {
		assert.True(t, strings.Contains(doc, path),
			"the removal note must still name %s", path)
	}
}

// readRepoFile reads a path relative to the repository root, which is three
// levels up from this package.
func readRepoFile(rel string) (string, error) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", rel))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ===========================================================================
// The migration path itself, end to end (#347 criterion 3, #527 criterion 5).
//
// The removed /mitigations/events pointed its clients at
// /realtime/events?aggregates=mitigation. This proves the successor really
// carries the event the removed stream carried — the same
// mitigation.auto_completed the scanner publishes.
// ===========================================================================

func TestDeprecation_MitigationSuccessorPathDeliversTheEvent(t *testing.T) {
	e := newStreamTestEnv(t, apprealtime.HubOptions{})
	tenant := uuid.New()

	// The exact query string the Link header names.
	stream, status := e.openStream(t, tenantHeaders(tenant), "aggregates=mitigation")
	require.Equal(t, http.StatusOK, status)
	stream.awaitHello(t)

	// Anything else stays out, so the filter is doing work rather than passing
	// everything through.
	e.publish(t, tenant, rt.RiskCreated, "risk-1")
	stream.expectNothing(t, 500*time.Millisecond)

	wanted := e.publish(t, tenant, rt.MitigationAutoCompleted, "plan-1")
	got := stream.next(t, 3*time.Second)
	assert.Equal(t, string(rt.MitigationAutoCompleted), got.Event,
		"the successor must deliver the event the removed stream delivered")
	assert.Equal(t, wanted.ID, got.Data["id"])
}

// The successor named in the documentation must be a filter the stream
// ACCEPTS. An unknown aggregate is refused with 400.
func TestDeprecation_MitigationSuccessorFilterIsAccepted(t *testing.T) {
	e := newStreamTestEnv(t, apprealtime.HubOptions{})
	tenant := uuid.New()

	_, status := e.openStream(t, tenantHeaders(tenant), "aggregates=mitigation")
	assert.Equal(t, http.StatusOK, status,
		"the aggregate named in the Link header must be a valid filter token")
}
