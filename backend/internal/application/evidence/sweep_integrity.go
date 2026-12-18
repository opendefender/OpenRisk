// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package evidence

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/opendefender/openrisk/internal/domain"
	"github.com/opendefender/openrisk/pkg/storage"
)

// IntegritySweepStore is the slice of the evidence repository the sweep reads.
// Both methods are tenant-scoped: the sweep walks tenants one at a time and
// never issues a query that spans two.
type IntegritySweepStore interface {
	// ListFilesForIntegrity returns, for one tenant, live evidence that holds a
	// file, ordered by id and starting strictly after `after` (uuid.Nil = from
	// the start). Only the columns the check needs are filled.
	ListFilesForIntegrity(ctx context.Context, tenantID, after uuid.UUID, limit int) ([]domain.Evidence, error)
	GetByID(ctx context.Context, tenantID, id uuid.UUID) (*domain.Evidence, error)
}

// TenantLister names every tenant the sweep must visit.
type TenantLister interface {
	ListTenantIDs(ctx context.Context) ([]uuid.UUID, error)
}

// IntegritySweepResult is the run summary. Checked counts the hashed files
// whose verification was attempted: OK + Mismatched + Missing + Unreadable +
// Errors.
// Unhashed (legacy, D-115) files are counted apart and never opened.
type IntegritySweepResult struct {
	Tenants    int
	Checked    int
	OK         int
	Mismatched int
	Missing    int
	// Unreadable: something is stored under the key but it cannot be read as
	// a file (permission denied, a directory, a pipe). Not transient, so it is
	// a finding: otherwise altering a file and then chmod-ing it would silence
	// every future alert for it.
	Unreadable int
	Unhashed   int
	// Errors are transient storage failures (neither "found and different" nor
	// "not found"). They raise no alert: a flaky disk must not train people to
	// ignore the channel. Any error makes the sweep incomplete.
	Errors int
	// AlertsWritten is how many integrity_alert events reached the audit chain.
	AlertsWritten int
	StartedAt     time.Time
	Duration      time.Duration
}

// ErrIntegritySweepIncomplete wraps every reason a sweep did not cover every
// file: storage unreachable, a page query failing, cancellation. A sweep that
// returns it is not a full integrity check and must not be reported as one.
var ErrIntegritySweepIncomplete = errors.New("evidence integrity sweep incomplete")

const (
	defaultSweepPageSize = 200
	// defaultSweepPause spaces files out so a sweep on a small VPS leaves the
	// disk and a CPU core to the API. 10k files cost under two minutes of pause.
	defaultSweepPause = 10 * time.Millisecond
	// defaultMaxConsecutiveErrors: this many transient storage failures in a row
	// means storage is unreachable, not that some files are unlucky. Stop
	// instead of hammering it for every remaining file.
	defaultMaxConsecutiveErrors = 5
)

// SweepIntegrityUseCase re-hashes every stored evidence file and records an
// integrity_alert for each one that no longer matches its recorded hash or is
// gone from storage (#1628, D-144).
//
// It only reads: no file is modified, no hash is rewritten, no verdict is
// persisted on the evidence row (#1456 owns that).
type SweepIntegrityUseCase struct {
	store    IntegritySweepStore
	tenants  TenantLister
	storage  storage.Storage
	audit    IntegrityAudit
	custody  domain.EvidenceCustodyRepository
	now      func() time.Time
	pageSize int
	pause    time.Duration
	maxErrs  int
}

func NewSweepIntegrityUseCase(store IntegritySweepStore, tenants TenantLister, blobs storage.Storage, audit IntegrityAudit) *SweepIntegrityUseCase {
	return &SweepIntegrityUseCase{
		store: store, tenants: tenants, storage: blobs, audit: audit,
		now: time.Now, pageSize: defaultSweepPageSize, pause: defaultSweepPause, maxErrs: defaultMaxConsecutiveErrors,
	}
}

// WithCustody adds each alert to the artefact's chain of custody (#1450).
// Optional and nil-safe.
func (uc *SweepIntegrityUseCase) WithCustody(c domain.EvidenceCustodyRepository) *SweepIntegrityUseCase {
	if c != nil {
		uc.custody = c
	}
	return uc
}

// WithPause overrides the spacing between files (tests use 0).
func (uc *SweepIntegrityUseCase) WithPause(d time.Duration) *SweepIntegrityUseCase {
	if d >= 0 {
		uc.pause = d
	}
	return uc
}

// WithPageSize overrides the page size (tests use small pages).
func (uc *SweepIntegrityUseCase) WithPageSize(n int) *SweepIntegrityUseCase {
	if n > 0 {
		uc.pageSize = n
	}
	return uc
}

// WithClock overrides the clock (tests).
func (uc *SweepIntegrityUseCase) WithClock(f func() time.Time) *SweepIntegrityUseCase {
	if f != nil {
		uc.now = f
	}
	return uc
}

type fileVerdict int

const (
	verdictOK fileVerdict = iota
	verdictMismatch
	verdictMissing
	verdictUnreadable
	verdictError
)

// Execute runs one full sweep. Each evidence is visited at most once, so it
// writes at most one alert per evidence per run. The result is always filled
// with what was counted, even when the error is non-nil.
func (uc *SweepIntegrityUseCase) Execute(ctx context.Context) (res IntegritySweepResult, err error) {
	res.StartedAt = uc.now()
	defer func() { res.Duration = uc.now().Sub(res.StartedAt) }()

	if uc.audit == nil {
		// Sweeping without a sink would count mismatches nobody can see.
		return res, fmt.Errorf("%w: %v", ErrIntegritySweepIncomplete, errNoIntegrityAudit)
	}
	tenantIDs, lerr := uc.tenants.ListTenantIDs(ctx)
	if lerr != nil {
		return res, fmt.Errorf("%w: list tenants: %v", ErrIntegritySweepIncomplete, lerr)
	}

	aborted := 0
tenants:
	for _, tenantID := range tenantIDs {
		if tenantID == uuid.Nil {
			continue
		}
		res.Tenants++
		after := uuid.Nil
		// Counted per tenant: a run of failing files in one tenant stops that
		// tenant only, so it cannot starve every tenant visited after it. A real
		// storage outage still stops the sweep, one short tenant at a time.
		consecutive := 0
		for {
			if err := ctx.Err(); err != nil {
				return res, fmt.Errorf("%w: %v", ErrIntegritySweepIncomplete, err)
			}
			page, err := uc.store.ListFilesForIntegrity(ctx, tenantID, after, uc.pageSize)
			if err != nil {
				return res, fmt.Errorf("%w: list evidence files of tenant %s: %v", ErrIntegritySweepIncomplete, tenantID, err)
			}
			for i := range page {
				ev := &page[i]
				after = ev.ID
				// Defence in depth: a row that is not this tenant's is never
				// checked under this tenant's name.
				if ev.TenantID != tenantID || ev.FileRef == "" {
					continue
				}
				if ev.ContentHash == "" {
					res.Unhashed++
					continue
				}
				res.Checked++
				verdict, observed := uc.verify(ctx, ev)
				switch verdict {
				case verdictOK:
					res.OK++
					consecutive = 0
				case verdictError:
					res.Errors++
					consecutive++
					if consecutive >= uc.maxErrs {
						aborted++
						log.Error().Str("tenant_id", tenantID.String()).Int("consecutive_failures", consecutive).
							Msg("evidence integrity sweep: storage unreachable for this tenant, moving to the next one")
						continue tenants
					}
				case verdictMismatch, verdictMissing, verdictUnreadable:
					consecutive = 0
					state := IntegrityStateMismatch
					switch verdict {
					case verdictMissing:
						state = IntegrityStateMissing
					case verdictUnreadable:
						state = IntegrityStateUnreadable
					}
					current, cerr := uc.stillCurrent(ctx, tenantID, ev)
					if cerr != nil {
						// Cannot confirm the row: no verdict, like a storage failure.
						res.Errors++
						continue
					}
					if !current {
						// Deleted or replaced while we read it: nothing to report.
						res.Checked--
						continue
					}
					switch verdict {
					case verdictMissing:
						res.Missing++
					case verdictUnreadable:
						res.Unreadable++
					default:
						res.Mismatched++
					}
					finding := integrityFinding{State: state, Observed: observed, DetectedBy: detectedBySweep}
					at := uc.now()
					if appendIntegrityAlert(ctx, uc.audit, at, tenantID, ev, finding) == nil {
						res.AlertsWritten++
					}
					appendCustodyAlert(ctx, uc.custody, at, ev, finding)
				}
				if err := uc.wait(ctx); err != nil {
					return res, fmt.Errorf("%w: %v", ErrIntegritySweepIncomplete, err)
				}
			}
			if len(page) < uc.pageSize {
				break
			}
		}
	}
	if aborted > 0 {
		return res, fmt.Errorf("%w: storage unreachable for %d tenant(s)", ErrIntegritySweepIncomplete, aborted)
	}
	if res.Errors > 0 {
		return res, fmt.Errorf("%w: %d file(s) could not be read", ErrIntegritySweepIncomplete, res.Errors)
	}
	return res, nil
}

// verify streams the blob through SHA-256; the file is never held in memory.
func (uc *SweepIntegrityUseCase) verify(ctx context.Context, ev *domain.Evidence) (fileVerdict, string) {
	rc, err := uc.storage.Open(ctx, ev.FileRef)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return verdictMissing, ""
		}
		if errors.Is(err, storage.ErrUnreadable) {
			return verdictUnreadable, ""
		}
		log.Warn().Err(err).Str("tenant_id", ev.TenantID.String()).Str("evidence_id", ev.ID.String()).
			Msg("evidence integrity sweep: could not open file, no verdict")
		return verdictError, ""
	}
	defer rc.Close()
	h := sha256.New()
	// Nothing above the serve cap can match: the upload limit is far lower.
	n, err := io.Copy(h, io.LimitReader(rc, maxEvidenceServe+1))
	if err != nil {
		log.Warn().Err(err).Str("tenant_id", ev.TenantID.String()).Str("evidence_id", ev.ID.String()).
			Msg("evidence integrity sweep: could not read file, no verdict")
		return verdictError, ""
	}
	if n > maxEvidenceServe {
		return verdictMismatch, ""
	}
	observed := hex.EncodeToString(h.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(observed), []byte(ev.ContentHash)) != 1 {
		return verdictMismatch, observed
	}
	return verdictOK, observed
}

// stillCurrent re-reads the row, scoped to the tenant, before an alert is
// written: evidence deleted or given a new file during the sweep is not a
// tampering event.
func (uc *SweepIntegrityUseCase) stillCurrent(ctx context.Context, tenantID uuid.UUID, ev *domain.Evidence) (bool, error) {
	cur, err := uc.store.GetByID(ctx, tenantID, ev.ID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return false, nil
		}
		log.Warn().Err(err).Str("tenant_id", tenantID.String()).Str("evidence_id", ev.ID.String()).
			Msg("evidence integrity sweep: could not re-read the evidence row, no verdict")
		return false, err
	}
	if cur == nil {
		return false, nil
	}
	return cur.TenantID == tenantID && cur.FileRef == ev.FileRef && cur.ContentHash == ev.ContentHash, nil
}

func (uc *SweepIntegrityUseCase) wait(ctx context.Context) error {
	if uc.pause <= 0 {
		return nil
	}
	t := time.NewTimer(uc.pause)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
