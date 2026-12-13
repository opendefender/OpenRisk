// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package monitoring

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// EvidenceIntegrityLastSweep is the Unix time the last COMPLETE evidence
// integrity sweep finished (#1628). An incomplete sweep leaves it unchanged, so
// "time() - this" is the age of the last full check. Every replica reads the
// shared last-complete time from Redis, so all pods agree; alert on max().
var EvidenceIntegrityLastSweep = promauto.NewGauge(prometheus.GaugeOpts{
	Namespace: "openrisk",
	Name:      "evidence_integrity_last_sweep_timestamp_seconds",
	Help:      "Unix time the last complete evidence integrity sweep finished.",
})

// EvidenceIntegrityMismatches counts evidence files the sweep found altered
// ("mismatch"), gone ("missing") or no longer readable ("unreadable"). Never labelled by tenant or file.
var EvidenceIntegrityMismatches = promauto.NewCounterVec(prometheus.CounterOpts{
	Namespace: "openrisk",
	Name:      "evidence_integrity_mismatches_total",
	Help:      "Evidence files the integrity sweep found altered or missing, by observed state.",
}, []string{"state"})

func init() {
	// Every state exists from boot at 0, so increase() sees the first finding
	// of a process lifetime instead of treating it as a new series' start.
	for _, state := range []string{"mismatch", "missing", "unreadable"} {
		EvidenceIntegrityMismatches.WithLabelValues(state).Add(0)
	}
}
