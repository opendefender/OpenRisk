//go:build crosstenant

// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package crosstenant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// TestCrossTenant_Artefacts runs the artefact probes (#1531): uploads,
// downloads, rendered documents, the logo and avatar, approvals decided by a
// second principal, the throttled invitation resend and the AI routes.
func TestCrossTenant_Artefacts(t *testing.T) {
	h := newHarness(t)
	// Seeded first so that its throttle window runs out while the other probes
	// run; the resend probe then waits only for what is left of it.
	if h.seedShared(h.B, KindInvitationAged) == nil {
		t.Fatal("cannot seed an invitation for tenant B")
	}
	h.seedBoth(t)
	h.runProbes(t, artefactProbes)

	// POST /ai/assistant/query names no id: it searches the caller's register
	// for the question's words. Each tenant gets a risk titled with its canary
	// and a shared search word; the question is that word alone, so the strip of
	// supplied values never hides a canary. B's answer and A's answer must each
	// cite their own tenant's risk (the controls: the search works), and A's must
	// hold nothing of B's.
	t.Run("ai/assistant-query", func(t *testing.T) {
		word := "zebra" + randHex(4)
		for _, p := range []*principal{h.A, h.B} {
			c := h.canary(p, KindRisk)
			if h.create(p, "/api/v1/risks", jb(map[string]any{
				"title": c + " " + word, "description": c + " " + word, "impact": 6, "probability": 0.4,
			})) == "" {
				t.Fatalf("cannot seed the assistant's risk for tenant %s", p.name)
			}
		}
		q := jb(map[string]any{"question": word})
		status, body := h.do(h.B, "POST", "/api/v1/ai/assistant/query", q)
		if status != 200 || !strings.Contains(body, "xt-"+h.run+"-b-") {
			t.Fatalf("VACUOUS: B's assistant answered %d and cites none of B's records: %.300q", status, body)
		}
		status, body = h.do(h.A, "POST", "/api/v1/ai/assistant/query", q)
		if status != 200 || !strings.Contains(body, "xt-"+h.run+"-a-") {
			t.Fatalf("VACUOUS: A's assistant answered %d and cites none of A's own records: %.300q", status, body)
		}
		o := Observation{Collection: true, Aggregate: true, ControlStatus: 200, AttackStatus: status, AttackBody: body,
			Foreign: h.B.foreign(h.run), Supplied: []string{word}}
		for _, f := range Evaluate(o) {
			t.Errorf("POST /api/v1/ai/assistant/query: %s", f)
			t.Logf("evidence: %.700q", body)
		}
	})
}

// sseWindow is how long one subscription is read. The issue's bound: the first
// event or two seconds, then the connection is closed.
const sseWindow = 2 * time.Second

// sseVariant is one way to authenticate a subscription.
type sseVariant struct {
	name string
	// open builds the request for p.
	open func(h *harness, p *principal, path string) *http.Request
}

func bearerVariant(h *harness, p *principal, path string) *http.Request {
	req, _ := http.NewRequest("GET", h.base+path, nil)
	req.Header.Set("Authorization", "Bearer "+p.token())
	return req
}

func cookieVariant(h *harness, p *principal, path string) *http.Request {
	req, _ := http.NewRequest("GET", h.base+path, nil)
	req.AddCookie(&http.Cookie{Name: "or_access", Value: p.token()})
	return req
}

func queryTokenVariant(h *harness, p *principal, path string) *http.Request {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	req, _ := http.NewRequest("GET", h.base+path+sep+"token="+p.token(), nil)
	return req
}

// sseRead opens req, calls trigger once the first bytes arrived (the
// subscription is live), reads until sseWindow has passed since the open, and
// closes the connection. It returns the status and what was read.
// trigger returns the value that the emitted event carries (an id or a marker),
// which sseRead hands back as proof.
func sseRead(t *testing.T, req *http.Request, trigger func() string) (int, string, time.Duration, string) {
	t.Helper()
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), sseWindow)
	defer cancel()
	resp, err := http.DefaultClient.Do(req.WithContext(ctx))
	if err != nil {
		// A *url.Error repeats the whole URL, query token included: keep only
		// the cause, so no access token reaches the CI log.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		t.Fatalf("open %s: %v", req.URL.Path, err)
	}
	var (
		mu    sync.Mutex
		buf   bytes.Buffer
		wg    sync.WaitGroup
		proof string
	)
	chunk := make([]byte, 4096)
	triggered := false
	for {
		n, err := resp.Body.Read(chunk)
		mu.Lock()
		buf.Write(chunk[:n])
		mu.Unlock()
		if n > 0 && !triggered && trigger != nil && resp.StatusCode == 200 {
			triggered = true
			wg.Add(1)
			go func() {
				defer wg.Done()
				v := trigger()
				mu.Lock()
				proof = v
				mu.Unlock()
			}()
		}
		if err != nil {
			if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) && err.Error() != "EOF" &&
				!strings.Contains(err.Error(), "context deadline exceeded") {
				t.Logf("read %s: %v", req.URL.Path, err)
			}
			break
		}
	}
	_ = resp.Body.Close()
	elapsed := time.Since(start)
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	return resp.StatusCode, buf.String(), elapsed, proof
}

// TestCrossTenant_SSE_Bounded subscribes A to each event stream while B's
// tenant emits an event, and checks that A's read ends within the window,
// carries nothing of B's and that the connection is closed. B's own
// subscription to the same stream, with the same trigger, must deliver B's
// event: without it an empty stream would pass.
func TestCrossTenant_SSE_Bounded(t *testing.T) {
	began := time.Now()
	defer func() {
		if d := time.Since(began); d > 60*time.Second {
			t.Errorf("the SSE suite took %s, over the 60 s budget: a read is not bounded", d.Round(time.Second))
		}
	}()
	h := newHarness(t)
	rdb := redisFromEnv(t)

	// B has history in its durable event log before anyone subscribes.
	if h.seedShared(h.B, KindRisk) == nil || h.seedShared(h.A, KindRisk) == nil {
		t.Fatal("cannot seed a risk for both tenants")
	}

	runners := map[string]func(t *testing.T){
		"/api/v1/mitigations/events": func(t *testing.T) {
			// The deprecated stream reads only ?token=. Its only producer is the
			// scanner, so the trigger publishes a mitigation.auto_completed event
			// of B's tenant on the channel the server listens to; the payload
			// carries B's canary, and the handler must drop it for A.
			trigger := func(marker string) func() string {
				return func() string {
					payload, _ := json.Marshal(map[string]any{
						"tenant_id": h.B.tenantID, "plan_id": uuid.NewString(), "sub_action_id": uuid.NewString(),
						"scanner_job_id": marker, "evidence": marker,
					})
					if err := rdb.Publish(context.Background(), "mitigation.auto_completed", string(payload)).Err(); err != nil {
						t.Errorf("publish to redis: %v", err)
					}
					return marker
				}
			}
			h.checkStream(t, "/api/v1/mitigations/events", sseVariant{"query-token", queryTokenVariant}, trigger)
			// A session cookie alone is not a credential this stream accepts.
			status, _, _, _ := sseRead(t, cookieVariant(h, h.A, "/api/v1/mitigations/events"), nil)
			if status != 401 {
				t.Errorf("cookie-only subscription answered %d, want 401", status)
			}
		},
		"/api/v1/realtime/events": func(t *testing.T) {
			// last_event_id=1 asks for a replay too, so B's earlier events are on
			// offer to a stream that does not filter by tenant. The live trigger
			// is a risk created in B's tenant.
			// The event names the risk by id, not by title: the id is the proof.
			trigger := func(marker string) func() string {
				return func() string {
					st, body := h.do(h.B, "POST", "/api/v1/risks", jb(map[string]any{
						"title": marker, "description": marker, "impact": 5, "probability": 0.3,
					}))
					if st != 201 {
						t.Errorf("trigger: B's risk create answered %d %.200s", st, body)
						return ""
					}
					return h.idOf(h.B, body)
				}
			}
			for _, v := range []sseVariant{{"session-cookie", cookieVariant}, {"bearer", bearerVariant}} {
				h.checkStream(t, "/api/v1/realtime/events?last_event_id=1", v, trigger)
			}
		},
	}

	for _, p := range streamProbes {
		run, ok := runners[p.Path]
		if !ok {
			t.Errorf("%s is a stream probe with no runner in TestCrossTenant_SSE_Bounded", p.ID())
			continue
		}
		t.Run(p.ID(), run)
	}
}

// checkStream runs the attack (A) and the control (B) on one stream and one
// authentication variant. trigger(marker) returns the action that makes B's
// tenant emit an event carrying marker.
func (h *harness) checkStream(t *testing.T, path string, v sseVariant, trigger func(marker string) func() string) {
	t.Run(v.name, func(t *testing.T) {
		attackMarker := h.canary(h.B, "sse-attack-"+Kind(randHex(3)))
		status, body, elapsed, attackProof := sseRead(t, v.open(h, h.A, path), trigger(attackMarker))
		if status != 200 {
			t.Errorf("A's subscription answered %d, not 200 %.200q", status, body)
		}
		if elapsed > sseWindow+time.Second {
			t.Errorf("A's read took %s, over the %s window", elapsed.Round(time.Millisecond), sseWindow)
		}
		foreign := append(h.B.foreign(h.run), attackMarker, attackProof)
		if hits := echoes(body, foreign, nil); len(hits) > 0 {
			t.Errorf("LEAK: A's stream carried B's data: %s", strings.Join(hits, ", "))
			t.Logf("evidence: %.700q", body)
		}

		controlMarker := h.canary(h.B, "sse-control-"+Kind(randHex(3)))
		// The control must carry the event its own trigger emitted, live: B's
		// replayed history alone would not prove the live path delivers.
		status, body, _, controlProof := sseRead(t, v.open(h, h.B, path), trigger(controlMarker))
		if status != 200 || controlProof == "" || !strings.Contains(body, controlProof) {
			t.Errorf("VACUOUS: B's own subscription answered %d and did not carry the event B emitted (%q) within %s: %.300q",
				status, controlProof, sseWindow, body)
		}
	})
}

// redisFromEnv is the Redis the server publishes on. The suite is live only
// when OPENRISK_BASE_URL is set (newHarness skips otherwise); with it set, a
// missing Redis address is a failure, not a skip.
func redisFromEnv(t *testing.T) *redis.Client {
	t.Helper()
	raw := os.Getenv("OPENRISK_REDIS_URL")
	if raw == "" {
		t.Fatal("OPENRISK_REDIS_URL is not set: the mitigation stream needs it to publish B's event (scripts/ci/cross-tenant.sh sets it)")
	}
	opt, err := redis.ParseURL(raw)
	if err != nil {
		t.Fatalf("OPENRISK_REDIS_URL: %v", err)
	}
	rdb := redis.NewClient(opt)
	t.Cleanup(func() { _ = rdb.Close() })
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("redis at OPENRISK_REDIS_URL: %v", err)
	}
	return rdb
}
