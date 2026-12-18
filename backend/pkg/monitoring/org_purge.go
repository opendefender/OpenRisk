// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package monitoring

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Organisation erasure metrics (#1533). The question they answer is "did the
// erasure requests that fell due actually erase anything, and is one stuck
// failing". Neither carries a tenant label.
var (
	// OrgPurgesTotal counts purge attempts by outcome: completed or failed. A
	// failed purge stays pending and is retried every sweep, so a failed count
	// that keeps rising is a request stuck past its grace window.
	OrgPurgesTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: "openrisk",
		Name:      "org_purges_total",
		Help:      "Organisation erasure purges, by outcome (completed, failed).",
	}, []string{"outcome"})

	// OrgPurgeRowsTotal counts the rows erased by completed purges.
	OrgPurgeRowsTotal = promauto.NewCounter(prometheus.CounterOpts{
		Namespace: "openrisk",
		Name:      "org_purge_rows_total",
		Help:      "Rows erased by completed organisation purges.",
	})
)
