// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package workers

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/opendefender/openrisk/internal/application/evidence"
	"github.com/opendefender/openrisk/pkg/monitoring"
)

// DefaultEvidenceIntegritySweepInterval is the D-142 cadence: one full sweep a day.
const DefaultEvidenceIntegritySweepInterval = 24 * time.Hour

// minEvidenceIntegritySweepInterval stops a typo ("1s") from re-hashing every
// file in a loop.
const minEvidenceIntegritySweepInterval = time.Minute

// evidenceIntegrityLeaseKey is the Redis key the replicas race for. One lease
// per interval: the winner sweeps, the others skip.
const evidenceIntegrityLeaseKey = "openrisk:evidence-integrity-sweep:lease"

// evidenceIntegrityLastKey holds the Unix time of the last complete sweep, so
// every replica exports the same gauge value and a restart does not reset it
// to zero (which would trip, or mask, the staleness alert).
const evidenceIntegrityLastKey = "openrisk:evidence-integrity-sweep:last-complete"

// ParseEvidenceIntegritySweepInterval reads EVIDENCE_INTEGRITY_SWEEP_INTERVAL.
// Empty means the default; "0" disables the sweep. Anything else is a Go
// duration of at least one minute.
func ParseEvidenceIntegritySweepInterval(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultEvidenceIntegritySweepInterval, nil
	}
	if raw == "0" {
		return 0, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return DefaultEvidenceIntegritySweepInterval, fmt.Errorf("EVIDENCE_INTEGRITY_SWEEP_INTERVAL=%q is not a duration: %w", raw, err)
	}
	if d == 0 {
		return 0, nil
	}
	if d < minEvidenceIntegritySweepInterval {
		return DefaultEvidenceIntegritySweepInterval, fmt.Errorf("EVIDENCE_INTEGRITY_SWEEP_INTERVAL=%q is below the %s minimum", raw, minEvidenceIntegritySweepInterval)
	}
	return d, nil
}

// IntegritySweeper runs one full sweep.
type IntegritySweeper interface {
	Execute(ctx context.Context) (evidence.IntegritySweepResult, error)
}

// SweepLease lets one replica claim a sweep for an interval and shares the
// time of the last complete one. The Redis client satisfies it. Nil means a
// single instance: every tick sweeps.
type SweepLease interface {
	SetNX(ctx context.Context, key, value string, ttl time.Duration) (bool, error)
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
	Del(ctx context.Context, keys ...string) error
}

// EvidenceIntegrityWorker re-hashes every stored evidence file on a schedule
// (#1628, D-142), so a tampered or lost file is found by the platform rather
// than by the auditor who opens it.
//
// Production runs several replicas. Without the lease each one would re-hash
// every file and write its own alert for the same file each day; with it, the
// first replica to tick claims the interval and the others skip.
type EvidenceIntegrityWorker struct {
	sweeper      IntegritySweeper
	lease        SweepLease
	logger       zerolog.Logger
	interval     time.Duration
	initialDelay time.Duration
	holder       string
}

func NewEvidenceIntegrityWorker(sweeper IntegritySweeper, lease SweepLease, interval time.Duration, logger zerolog.Logger) *EvidenceIntegrityWorker {
	return &EvidenceIntegrityWorker{
		sweeper:  sweeper,
		lease:    lease,
		logger:   logger,
		interval: interval,
		// Not at boot: a deploy is the worst moment to re-hash every file, and
		// the lease means a restart rarely needs a fresh sweep anyway.
		initialDelay: 5 * time.Minute,
		holder:       uuid.NewString(),
	}
}

// WithInitialDelay overrides the wait before the first sweep (tests).
func (w *EvidenceIntegrityWorker) WithInitialDelay(d time.Duration) *EvidenceIntegrityWorker {
	if d >= 0 {
		w.initialDelay = d
	}
	return w
}

// Start blocks until ctx is cancelled. With a zero interval it logs that the
// sweep is disabled and returns at once.
func (w *EvidenceIntegrityWorker) Start(ctx context.Context) {
	if w.interval <= 0 {
		w.logger.Warn().Msg("Evidence integrity sweep disabled (EVIDENCE_INTEGRITY_SWEEP_INTERVAL=0): stored evidence is only re-hashed when downloaded")
		return
	}
	w.logger.Info().Dur("interval", w.interval).Msg("Evidence integrity worker started (scheduled re-hash of stored evidence)")
	w.syncGauge(ctx)

	first := time.NewTimer(w.initialDelay)
	select {
	case <-ctx.Done():
		first.Stop()
		return
	case <-first.C:
	}
	w.RunOnce(ctx)

	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.RunOnce(ctx)
		}
	}
}

// RunOnce claims the lease and runs one sweep. It reports whether this replica
// swept. Exported so tests can drive a single pass without a ticker.
func (w *EvidenceIntegrityWorker) RunOnce(ctx context.Context) bool {
	w.syncGauge(ctx)
	held := false
	if w.lease != nil {
		// A little under the interval, so the next tick of whichever replica
		// claimed it finds the lease expired.
		ttl := w.interval - w.interval/10
		won, err := w.lease.SetNX(ctx, evidenceIntegrityLeaseKey, w.holder, ttl)
		switch {
		case err != nil:
			// A duplicate sweep costs some IO; a skipped one costs a day of
			// unchecked files. Sweep.
			w.logger.Warn().Err(err).Msg("evidence integrity: lease unavailable, sweeping without it")
		case !won:
			w.logger.Info().Msg("evidence integrity: another replica holds this interval's sweep")
			return false
		default:
			held = true
		}
	}

	res, err := w.sweeper.Execute(ctx)
	if res.Mismatched > 0 {
		monitoring.EvidenceIntegrityMismatches.WithLabelValues(evidence.IntegrityStateMismatch).Add(float64(res.Mismatched))
	}
	if res.Missing > 0 {
		monitoring.EvidenceIntegrityMismatches.WithLabelValues(evidence.IntegrityStateMissing).Add(float64(res.Missing))
	}
	if res.Unreadable > 0 {
		monitoring.EvidenceIntegrityMismatches.WithLabelValues(evidence.IntegrityStateUnreadable).Add(float64(res.Unreadable))
	}

	ev := w.logger.Info()
	if err != nil {
		ev = w.logger.Error().Err(err)
	} else if res.Mismatched+res.Missing+res.Unreadable > 0 {
		ev = w.logger.Warn()
	}
	ev.Int("tenants", res.Tenants).
		Int("checked", res.Checked).
		Int("ok", res.OK).
		Int("mismatched", res.Mismatched).
		Int("missing", res.Missing).
		Int("unreadable", res.Unreadable).
		Int("unhashed", res.Unhashed).
		Int("errors", res.Errors).
		Int("alerts_written", res.AlertsWritten).
		Dur("duration", res.Duration).
		Msg("evidence integrity sweep finished")

	if err != nil {
		// The gauge keeps the last complete sweep. Give the interval back so
		// the next replica to tick can retry instead of waiting a full day.
		if held {
			w.release(context.WithoutCancel(ctx))
		}
		return true
	}
	finished := res.StartedAt.Add(res.Duration).Unix()
	monitoring.EvidenceIntegrityLastSweep.Set(float64(finished))
	if w.lease != nil {
		if serr := w.lease.Set(context.WithoutCancel(ctx), evidenceIntegrityLastKey, strconv.FormatInt(finished, 10), 0); serr != nil {
			w.logger.Warn().Err(serr).Msg("evidence integrity: could not share the last sweep time")
		}
	}
	return true
}

// release gives the lease back only if this replica still holds it: a sweep
// that outran its TTL must not delete the lease another replica has since
// claimed. Get-then-Del is not atomic; the window is one round trip and the
// worst outcome is one duplicate sweep, never a skipped one.
func (w *EvidenceIntegrityWorker) release(ctx context.Context) {
	cur, err := w.lease.Get(ctx, evidenceIntegrityLeaseKey)
	if err != nil || cur != w.holder {
		return
	}
	if derr := w.lease.Del(ctx, evidenceIntegrityLeaseKey); derr != nil {
		w.logger.Warn().Err(derr).Msg("evidence integrity: could not release the lease after an incomplete sweep")
	}
}

// syncGauge sets the gauge from the shared last-complete time, so replicas
// that did not sweep, and a restarted one, export the real age of the check.
func (w *EvidenceIntegrityWorker) syncGauge(ctx context.Context) {
	if w.lease == nil {
		return
	}
	raw, err := w.lease.Get(ctx, evidenceIntegrityLastKey)
	if err != nil || raw == "" {
		return
	}
	ts, perr := strconv.ParseInt(raw, 10, 64)
	if perr != nil || ts <= 0 {
		return
	}
	// A time in the future would hide the staleness alert for ever.
	if time.Unix(ts, 0).After(time.Now().Add(5 * time.Minute)) {
		w.logger.Warn().Int64("last_complete", ts).Msg("evidence integrity: shared last sweep time is in the future, ignored")
		return
	}
	monitoring.EvidenceIntegrityLastSweep.Set(float64(ts))
}
