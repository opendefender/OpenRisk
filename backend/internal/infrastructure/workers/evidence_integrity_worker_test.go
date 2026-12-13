// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package workers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/rs/zerolog"

	"github.com/opendefender/openrisk/internal/application/evidence"
	"github.com/opendefender/openrisk/pkg/monitoring"
)

type fakeIntegritySweeper struct {
	res   evidence.IntegritySweepResult
	err   error
	calls int
	onRun func()
}

func (f *fakeIntegritySweeper) Execute(context.Context) (evidence.IntegritySweepResult, error) {
	f.calls++
	if f.onRun != nil {
		f.onRun()
	}
	return f.res, f.err
}

type fakeSweepLease struct {
	held    map[string]string
	err     error
	deleted []string
}

func (l *fakeSweepLease) SetNX(_ context.Context, key, value string, _ time.Duration) (bool, error) {
	if l.err != nil {
		return false, l.err
	}
	if _, ok := l.held[key]; ok {
		return false, nil
	}
	l.held[key] = value
	return true, nil
}

func (l *fakeSweepLease) Get(_ context.Context, key string) (string, error) {
	if l.err != nil {
		return "", l.err
	}
	return l.held[key], nil
}

func (l *fakeSweepLease) Set(_ context.Context, key, value string, _ time.Duration) error {
	if l.err != nil {
		return l.err
	}
	l.held[key] = value
	return nil
}

func (l *fakeSweepLease) Del(_ context.Context, keys ...string) error {
	for _, k := range keys {
		delete(l.held, k)
		l.deleted = append(l.deleted, k)
	}
	return nil
}

func TestParseEvidenceIntegritySweepInterval(t *testing.T) {
	cases := []struct {
		raw     string
		want    time.Duration
		wantErr bool
	}{
		{"", 24 * time.Hour, false},
		{"0", 0, false},
		{"0s", 0, false},
		{"12h", 12 * time.Hour, false},
		{" 48h ", 48 * time.Hour, false},
		{"5s", 24 * time.Hour, true},
		{"daily", 24 * time.Hour, true},
		{"-1h", 24 * time.Hour, true},
	}
	for _, c := range cases {
		got, err := ParseEvidenceIntegritySweepInterval(c.raw)
		if got != c.want || (err != nil) != c.wantErr {
			t.Errorf("%q: got %v err=%v, want %v err=%v", c.raw, got, err, c.want, c.wantErr)
		}
	}
}

// AC6: interval 0 → no sweep, and the boot log says so.
func TestEvidenceIntegrityWorker_DisabledRunsNothingAndSaysSo(t *testing.T) {
	var buf bytes.Buffer
	sw := &fakeIntegritySweeper{}
	w := NewEvidenceIntegrityWorker(sw, nil, 0, zerolog.New(&buf)).WithInitialDelay(0)

	done := make(chan struct{})
	go func() { w.Start(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("a disabled worker must return at once")
	}
	if sw.calls != 0 {
		t.Fatalf("no sweep may run, got %d", sw.calls)
	}
	if !strings.Contains(buf.String(), "Evidence integrity sweep disabled") {
		t.Fatalf("boot log: %s", buf.String())
	}
}

// AC7: a complete sweep sets the gauge to its finish time; a failed one leaves
// it unchanged, logs the error and gives the lease back.
func TestEvidenceIntegrityWorker_GaugeOnlyMovesOnACompleteSweep(t *testing.T) {
	var buf bytes.Buffer
	start := time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC)
	sw := &fakeIntegritySweeper{res: evidence.IntegritySweepResult{StartedAt: start, Duration: 90 * time.Second, Checked: 3, OK: 2, Mismatched: 1}}
	lease := &fakeSweepLease{held: map[string]string{}}
	w := NewEvidenceIntegrityWorker(sw, lease, time.Hour, zerolog.New(&buf))

	before := testutil.ToFloat64(monitoring.EvidenceIntegrityMismatches.WithLabelValues(evidence.IntegrityStateMismatch))
	if !w.RunOnce(context.Background()) {
		t.Fatal("first run must sweep")
	}
	want := float64(start.Add(90 * time.Second).Unix())
	if got := testutil.ToFloat64(monitoring.EvidenceIntegrityLastSweep); got != want {
		t.Fatalf("gauge %v, want %v", got, want)
	}
	if got := testutil.ToFloat64(monitoring.EvidenceIntegrityMismatches.WithLabelValues(evidence.IntegrityStateMismatch)); got != before+1 {
		t.Fatalf("mismatch counter %v, want %v", got, before+1)
	}
	if !strings.Contains(buf.String(), `"unhashed":0`) || !strings.Contains(buf.String(), `"mismatched":1`) {
		t.Fatalf("summary log: %s", buf.String())
	}

	// Next interval, storage unreachable.
	delete(lease.held, evidenceIntegrityLeaseKey)
	buf.Reset()
	sw.res = evidence.IntegritySweepResult{StartedAt: start.Add(time.Hour), Duration: time.Second, Errors: 5}
	sw.err = fmt.Errorf("%w: storage unreachable", evidence.ErrIntegritySweepIncomplete)
	w.RunOnce(context.Background())
	if got := testutil.ToFloat64(monitoring.EvidenceIntegrityLastSweep); got != want {
		t.Fatalf("a failed sweep moved the gauge to %v", got)
	}
	if !strings.Contains(buf.String(), `"level":"error"`) || !strings.Contains(buf.String(), "storage unreachable") {
		t.Fatalf("error log: %s", buf.String())
	}
	if _, held := lease.held[evidenceIntegrityLeaseKey]; held {
		t.Fatal("an incomplete sweep must give the interval back")
	}
}

// Several replicas: one sweep per interval.
func TestEvidenceIntegrityWorker_OneReplicaSweepsPerInterval(t *testing.T) {
	lease := &fakeSweepLease{held: map[string]string{}}
	sw1, sw2 := &fakeIntegritySweeper{}, &fakeIntegritySweeper{}
	w1 := NewEvidenceIntegrityWorker(sw1, lease, time.Hour, zerolog.Nop())
	w2 := NewEvidenceIntegrityWorker(sw2, lease, time.Hour, zerolog.Nop())

	if !w1.RunOnce(context.Background()) || w2.RunOnce(context.Background()) {
		t.Fatal("only the lease holder sweeps")
	}
	if sw1.calls != 1 || sw2.calls != 0 {
		t.Fatalf("calls %d/%d", sw1.calls, sw2.calls)
	}
	if len(lease.deleted) != 0 {
		t.Fatalf("%v: "+"a complete sweep keeps its lease until it expires", lease.deleted)
	}
}

// Redis down: sweep anyway, a missed day of checks is the larger harm.
func TestEvidenceIntegrityWorker_SweepsWhenTheLeaseIsUnavailable(t *testing.T) {
	sw := &fakeIntegritySweeper{}
	w := NewEvidenceIntegrityWorker(sw, &fakeSweepLease{err: errors.New("redis down")}, time.Hour, zerolog.Nop())
	if !w.RunOnce(context.Background()) || sw.calls != 1 {
		t.Fatal("must sweep without the lease")
	}
}

func TestEvidenceIntegrityWorker_StopsBeforeTheFirstSweepOnShutdown(t *testing.T) {
	sw := &fakeIntegritySweeper{}
	w := NewEvidenceIntegrityWorker(sw, nil, time.Hour, zerolog.Nop()) // 5 min initial delay
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Start(ctx); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Start must return on cancel")
	}
	if sw.calls != 0 {
		t.Fatal("no sweep before the initial delay")
	}
}

// A replica that did not sweep, or one just restarted, exports the shared time
// of the last complete sweep rather than zero.
func TestEvidenceIntegrityWorker_EveryReplicaExportsTheSharedLastSweep(t *testing.T) {
	lease := &fakeSweepLease{held: map[string]string{}}
	start := time.Date(2026, 12, 13, 3, 0, 0, 0, time.UTC)
	w1 := NewEvidenceIntegrityWorker(&fakeIntegritySweeper{res: evidence.IntegritySweepResult{StartedAt: start, Duration: time.Minute}}, lease, time.Hour, zerolog.Nop())
	require := func(cond bool, msg string) {
		t.Helper()
		if !cond {
			t.Fatal(msg)
		}
	}
	require(w1.RunOnce(context.Background()), "w1 sweeps")
	want := float64(start.Add(time.Minute).Unix())

	monitoring.EvidenceIntegrityLastSweep.Set(0) // a fresh process
	w2 := NewEvidenceIntegrityWorker(&fakeIntegritySweeper{}, lease, time.Hour, zerolog.Nop())
	require(!w2.RunOnce(context.Background()), "w2 must skip: w1 holds the interval")
	require(testutil.ToFloat64(monitoring.EvidenceIntegrityLastSweep) == want, "w2 must export the shared last sweep")
}

// An incomplete sweep releases the lease only while it still holds it.
func TestEvidenceIntegrityWorker_NeverReleasesAnotherReplicasLease(t *testing.T) {
	lease := &fakeSweepLease{held: map[string]string{}}
	sw := &fakeIntegritySweeper{err: evidence.ErrIntegritySweepIncomplete}
	w := NewEvidenceIntegrityWorker(sw, lease, time.Hour, zerolog.Nop())
	// The sweep outran its TTL and another replica claimed the interval.
	sw.onRun = func() { lease.held[evidenceIntegrityLeaseKey] = "another-replica" }
	w.RunOnce(context.Background())
	if lease.held[evidenceIntegrityLeaseKey] != "another-replica" || len(lease.deleted) != 0 {
		t.Fatalf("deleted another replica's lease: %v", lease.held)
	}
}

// A last-complete time in the future (a tampered Redis key) is ignored.
func TestEvidenceIntegrityWorker_IgnoresAFutureSharedSweepTime(t *testing.T) {
	future := time.Now().Add(24 * time.Hour).Unix()
	lease := &fakeSweepLease{held: map[string]string{
		evidenceIntegrityLastKey:  fmt.Sprint(future),
		evidenceIntegrityLeaseKey: "another-replica",
	}}
	monitoring.EvidenceIntegrityLastSweep.Set(42)
	NewEvidenceIntegrityWorker(&fakeIntegritySweeper{}, lease, time.Hour, zerolog.Nop()).RunOnce(context.Background())
	if got := testutil.ToFloat64(monitoring.EvidenceIntegrityLastSweep); got != 42 {
		t.Fatalf("gauge took a future time: %v", got)
	}
}

func TestEvidenceIntegrityMismatches_EveryStateExistsFromBoot(t *testing.T) {
	if n := testutil.CollectAndCount(monitoring.EvidenceIntegrityMismatches); n < 3 {
		t.Fatalf("want the three states pre-initialised, got %d series", n)
	}
}
