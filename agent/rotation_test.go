// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Token rotation (D-139, #1594), against a faithful in-memory SaaS: opaque
// tokens with an expiry on the server's clock, one current and one pending
// token, promotion on first use, revocation, 6 rotations/hour not modelled.

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)}
}
func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

const fakeTTL = 7 * 24 * time.Hour

type pushAttempt struct {
	Token, Sig string
	Body       []byte
	SigOK      bool
}

type fakeSaaS struct {
	*httptest.Server
	clock   *fakeClock // the server's clock
	mu      sync.Mutex
	seq     int
	agentID string
	secret  string
	current string
	pending string
	exp     map[string]time.Time
	revoked bool
	regOK   map[string]bool

	rotateScript []int // statuses returned by the next rotate calls, before real behaviour
	failAuth     int   // next N authenticated non-rotate calls answer 401
	hb200, hb401 int
	rotateCalls  int
	badProofs    int
	skewed       int
	registerFail int // next N registrations answer 503
	registers    int
	requests     int
	pushes       []pushAttempt
	rotateTokens []string // tokens presented to rotate
	onFirstUse   func(token string)
	rejectToken  string // heartbeats with this token wait for rejectWant callers, then get 401
	rejectWant   int
	rejectSeen   int
	rejectCond   *sync.Cond
}

func newFakeSaaS(t *testing.T, clock *fakeClock) *fakeSaaS {
	t.Helper()
	s := &fakeSaaS{clock: clock, exp: map[string]time.Time{}, regOK: map[string]bool{"reg-1": true},
		secret: "push-secret-xyz"}
	s.rejectCond = sync.NewCond(&s.mu)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/scanner/agents/register", s.register)
	mux.HandleFunc("/api/v1/scanner/agent/heartbeat", s.heartbeat)
	mux.HandleFunc("/api/v1/scanner/agent/token/rotate", s.rotate)
	mux.HandleFunc("/api/v1/scanner/agent/push", s.push)
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

// mint issues a token (caller holds mu).
func (s *fakeSaaS) mint() string {
	s.seq++
	tok := fmt.Sprintf("agent-token-%d", s.seq)
	s.exp[tok] = s.clock.Now().Add(fakeTTL)
	return tok
}

// authLocked is authenticateAgent: current or pending token, not expired, agent
// not revoked; a pending token is promoted on first use.
func (s *fakeSaaS) authLocked(tok string) bool {
	if s.revoked || tok == "" {
		return false
	}
	exp, known := s.exp[tok]
	if !known || !s.clock.Now().Before(exp) {
		return false
	}
	switch {
	case tok == s.current:
		return true
	case tok == s.pending:
		s.current, s.pending = tok, ""
		if s.onFirstUse != nil {
			s.onFirstUse(tok)
		}
		return true
	}
	return false
}

func (s *fakeSaaS) register(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	if !s.regOK[bearer(r)] {
		http.Error(w, `{"error":"invalid or expired registration token"}`, 401)
		return
	}
	if s.registerFail > 0 {
		s.registerFail--
		http.Error(w, `{"error":"unavailable"}`, 503)
		return
	}
	s.registers++
	if s.agentID == "" || s.revoked {
		s.agentID = fmt.Sprintf("agent-%d", s.registers)
		s.revoked = false
	}
	s.current, s.pending = s.mint(), ""
	w.WriteHeader(201)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"agent": map[string]string{"id": s.agentID}, "token": s.current, "push_secret": s.secret,
		"rotate_in_seconds": int64(fakeTTL / 2 / time.Second),
	})
}

func (s *fakeSaaS) heartbeat(w http.ResponseWriter, r *http.Request) {
	tok := bearer(r)
	s.mu.Lock()
	s.requests++
	if s.rejectToken != "" && tok == s.rejectToken {
		s.rejectSeen++
		s.rejectCond.Broadcast()
		for s.rejectSeen < s.rejectWant {
			s.rejectCond.Wait()
		}
		s.hb401++
		s.mu.Unlock()
		http.Error(w, `{"error":"agent unknown or revoked"}`, 401)
		return
	}
	defer s.mu.Unlock()
	if s.failAuth > 0 {
		s.failAuth--
		s.hb401++
		http.Error(w, `{"error":"agent unknown or revoked"}`, 401)
		return
	}
	if !s.authLocked(tok) {
		s.hb401++
		http.Error(w, `{"error":"agent unknown or revoked"}`, 401)
		return
	}
	s.hb200++
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (s *fakeSaaS) rotate(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	s.rotateCalls++
	s.rotateTokens = append(s.rotateTokens, bearer(r))
	if len(s.rotateScript) > 0 {
		code := s.rotateScript[0]
		s.rotateScript = s.rotateScript[1:]
		if code == 429 {
			w.Header().Set("Retry-After", "5")
		}
		http.Error(w, `{"error":"scripted"}`, code)
		return
	}
	if !s.authLocked(bearer(r)) {
		http.Error(w, `{"error":"agent unknown or revoked"}`, 401)
		return
	}
	body, _ := io.ReadAll(r.Body)
	mac := hmac.New(sha256.New, []byte(s.secret))
	mac.Write(body)
	if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(r.Header.Get("X-OpenRisk-Signature"))) {
		s.badProofs++
		http.Error(w, `{"error":"unauthorized"}`, 401)
		return
	}
	var proof struct {
		AgentID   string    `json:"agent_id"`
		Timestamp time.Time `json:"timestamp"`
	}
	if json.Unmarshal(body, &proof) != nil || proof.AgentID != s.agentID {
		s.badProofs++
		http.Error(w, `{"error":"unauthorized"}`, 401)
		return
	}
	if d := s.clock.Now().Sub(proof.Timestamp); d > 5*time.Minute || d < -5*time.Minute {
		s.skewed++
		http.Error(w, `{"error":"clock_skew","code":"clock_skew"}`, 401)
		return
	}
	s.pending = s.mint()
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"token": s.pending, "expires_at": s.clock.Now().Add(fakeTTL),
		"rotate_after":      s.clock.Now().Add(fakeTTL / 2),
		"rotate_in_seconds": int64(fakeTTL / 2 / time.Second),
	})
}

func (s *fakeSaaS) push(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	tok, sig := bearer(r), r.Header.Get("X-OpenRisk-Signature")
	mac := hmac.New(sha256.New, []byte(s.secret))
	mac.Write(body)
	s.pushes = append(s.pushes, pushAttempt{Token: tok, Sig: sig, Body: body,
		SigOK: hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(sig))})
	if s.failAuth > 0 {
		s.failAuth--
		http.Error(w, `{"error":"agent unknown or revoked"}`, 401)
		return
	}
	if !s.authLocked(tok) {
		http.Error(w, `{"error":"agent unknown or revoked"}`, 401)
		return
	}
	_, _ = w.Write([]byte(`{}`))
}

type testAgent struct {
	*Agent
	saas  *fakeSaaS
	clock *fakeClock
	codes []int
	logs  *bytes.Buffer
}

// newTestAgent enrols an agent against saas. agentClock is the agent's own clock.
func newTestAgent(t *testing.T, saas *fakeSaaS, agentClock *fakeClock) *testAgent {
	t.Helper()
	ta := &testAgent{saas: saas, clock: agentClock, logs: &bytes.Buffer{}}
	log.SetOutput(ta.logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	ta.Agent = &Agent{
		Server: saas.URL, StatePath: filepath.Join(t.TempDir(), "openrisk-agent", "state.json"),
		Name: "edge-01", Hostname: "edge-01", OS: "linux",
		now:  agentClock.Now,
		exit: func(c int) { ta.codes = append(ta.codes, c) },
	}
	return ta
}

func (ta *testAgent) enrol(t *testing.T) {
	t.Helper()
	if err := ta.bootstrap("reg-1"); err != nil {
		t.Fatalf("enrol: %v", err)
	}
}

func readStateFile(t *testing.T, path string) State {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatalf("parse state: %v", err)
	}
	return s
}

// Criterion 6: more than the full TTL elapses and every request keeps working.
func TestAgent_KeepsWorkingPastTokenTTL(t *testing.T) {
	clock := newClock()
	saas := newFakeSaaS(t, clock)
	ta := newTestAgent(t, saas, clock)
	ta.enrol(t)
	original := ta.token()
	originalExp := saas.exp[original]

	for i := 0; i < 9*48; i++ { // 9 days in 30-minute steps
		clock.Advance(30 * time.Minute)
		before := saas.hb200
		ta.tick()
		saas.mu.Lock()
		ok := saas.hb200 == before+1
		saas.mu.Unlock()
		if !ok {
			t.Fatalf("heartbeat refused at +%s (token expiry %s)", clock.Now().Sub(originalExp), originalExp)
		}
	}
	if !clock.Now().After(originalExp.Add(24 * time.Hour)) {
		t.Fatal("the clock never passed the first token's expiry")
	}
	if saas.hb401 != 0 {
		t.Fatalf("%d heartbeats were refused", saas.hb401)
	}
	if len(ta.codes) != 0 {
		t.Fatalf("the agent exited: %v", ta.codes)
	}
	if saas.rotateCalls < 2 {
		t.Fatalf("expected at least 2 rotations in 9 days, got %d", saas.rotateCalls)
	}
	if ta.token() == original {
		t.Fatal("the token never changed")
	}
	if got := readStateFile(t, ta.StatePath); got.Token != ta.token() {
		t.Fatal("the state file does not hold the current token")
	}
}

// Criterion 7: rotation after rotate_after, token on disk before first use, an
// immediate heartbeat with the new token, local-clock schedule immune to skew.
func TestAgent_RotationPersistsBeforeFirstUse_AndIgnoresClockSkew(t *testing.T) {
	agentClock := newClock()
	serverClock := newClock()
	serverClock.Advance(2 * time.Minute) // the SaaS clock runs 2 minutes ahead (inside the 5 minute window)
	saas := newFakeSaaS(t, serverClock)
	ta := newTestAgent(t, saas, agentClock)
	ta.enrol(t)
	first := ta.snapshot()
	if want := agentClock.Now().Add(fakeTTL / 2); !first.RotateAfter.Equal(want) {
		t.Fatalf("rotate_after = %s, want local now + rotate_in_seconds = %s", first.RotateAfter, want)
	}

	var onDisk State
	saas.onFirstUse = func(tok string) { onDisk = readStateFile(t, ta.StatePath) }

	agentClock.Advance(fakeTTL/2 - time.Minute)
	ta.tick()
	if saas.rotateCalls != 0 {
		t.Fatal("rotated before rotate_after")
	}
	agentClock.Advance(2 * time.Minute)
	serverClock.Advance(fakeTTL/2 + time.Minute)
	ta.tick() // rotate, then the immediate heartbeat with the new token

	if saas.rotateCalls != 1 || saas.hb200 < 2 {
		t.Fatalf("rotateCalls=%d hb200=%d", saas.rotateCalls, saas.hb200)
	}
	cur := ta.snapshot()
	if cur.Token == first.Token {
		t.Fatal("token not replaced")
	}
	if onDisk.Token != cur.Token {
		t.Fatal("the new token was used before it was on disk")
	}
	if want := agentClock.Now().Add(fakeTTL / 2); !cur.RotateAfter.Equal(want) {
		t.Fatalf("rotate_after = %s, want %s (local now + rotate_in_seconds)", cur.RotateAfter, want)
	}
	if saas.current != cur.Token || saas.pending != "" {
		t.Fatal("the first heartbeat should have promoted the new token")
	}
	if cur.PushSecret != first.PushSecret || cur.AgentID != first.AgentID {
		t.Fatal("identity and push secret must not change")
	}

	info, err := os.Stat(ta.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("state mode %v, want 0600", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(ta.StatePath))
	if len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}

func jwtWith(iat, exp int64) string {
	enc := base64.RawURLEncoding.EncodeToString
	payload, _ := json.Marshal(map[string]int64{"iat": iat, "exp": exp})
	return enc([]byte(`{"alg":"RS256"}`)) + "." + enc(payload) + "." + enc([]byte("sig"))
}

// Criterion 8: a state file from before D-139 has no schedule.
func TestAgent_BootstrapDerivesRotateAfterFromJWT(t *testing.T) {
	clock := newClock()
	saas := newFakeSaaS(t, clock)
	iat := clock.Now().Add(-24 * time.Hour).Unix()
	exp := iat + int64(fakeTTL/time.Second)

	for name, c := range map[string]struct {
		token string
		want  time.Time
	}{
		"readable":   {jwtWith(iat, exp), time.Unix(iat+(exp-iat)/2, 0)},
		"opaque":     {"not-a-jwt", clock.Now()},
		"no expiry":  {jwtWith(iat, 0), clock.Now()},
		"bad base64": {"a.!!!.c", clock.Now()},
	} {
		t.Run(name, func(t *testing.T) {
			ta := newTestAgent(t, saas, clock)
			legacy, _ := json.Marshal(map[string]string{"agent_id": "a1", "token": c.token, "push_secret": "s"})
			if err := os.MkdirAll(filepath.Dir(ta.StatePath), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(ta.StatePath, legacy, 0o600); err != nil {
				t.Fatal(err)
			}
			before := saas.requests
			if err := ta.bootstrap(""); err != nil {
				t.Fatal(err)
			}
			if got := ta.snapshot().RotateAfter; !got.Equal(c.want) {
				t.Fatalf("rotate_after = %s, want %s", got, c.want)
			}
			if saas.requests != before {
				t.Fatal("bootstrap from a state file must not call the server")
			}
		})
	}
}

// Criterion 10, first half: the token used is no longer the current one.
func TestAgent_401WithSupersededTokenRetriesWithCurrentAndDoesNotRotate(t *testing.T) {
	clock := newClock()
	saas := newFakeSaaS(t, clock)
	ta := newTestAgent(t, saas, clock)
	ta.enrol(t)
	stale := ta.token()

	// Another request rotated the token while this one was in flight: the
	// stale token is refused, the state already holds the replacement.
	saas.mu.Lock()
	replacement := saas.mint()
	saas.mu.Unlock()
	first := true
	ta.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if first && bearer(r) == stale {
			first = false
			s := ta.snapshot()
			s.Token = replacement
			saas.mu.Lock()
			saas.current = replacement
			saas.mu.Unlock()
			_ = ta.commit(s)
			return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader("{}")), Header: http.Header{}}, nil
		}
		return http.DefaultTransport.RoundTrip(r)
	})}

	if err := ta.heartbeat("online"); err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	if saas.rotateCalls != 0 {
		t.Fatalf("rotated %d times; a superseded token only needs the current one", saas.rotateCalls)
	}
	if ta.token() != replacement {
		t.Fatal("token changed")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Criterion 10, second half: the current token is refused, one single-flight
// rotation recovers.
func TestAgent_401WithCurrentTokenRotatesOnceSingleFlight(t *testing.T) {
	clock := newClock()
	saas := newFakeSaaS(t, clock)
	ta := newTestAgent(t, saas, clock)
	ta.enrol(t)
	cur := ta.token()

	const n = 5
	saas.mu.Lock()
	saas.rejectToken, saas.rejectWant = cur, n // all five wait, then all get 401
	saas.mu.Unlock()

	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs[i] = ta.heartbeat("online") }()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("heartbeat %d: %v", i, err)
		}
	}
	if saas.rotateCalls != 1 {
		t.Fatalf("rotate called %d times, want exactly 1", saas.rotateCalls)
	}
	if saas.rotateTokens[0] != cur {
		t.Fatal("rotation must authenticate with the current token")
	}
	if ta.token() == cur {
		t.Fatal("token not replaced")
	}
	if len(ta.codes) != 0 {
		t.Fatal("exited")
	}
}

// Criterion 11: rotation that fails for a transient reason keeps the token,
// backs off 1 min doubling to a 1 h cap, never exits.
func TestAgent_TransientRotationFailureKeepsTokenAndBacksOff(t *testing.T) {
	clock := newClock()
	saas := newFakeSaaS(t, clock)
	ta := newTestAgent(t, saas, clock)
	ta.enrol(t)
	tok := ta.token()
	clock.Advance(fakeTTL/2 + time.Minute) // due

	saas.rotateScript = []int{500, 429, 503}
	steps := []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute}
	for i, want := range steps {
		_, err := ta.maybeRotate()
		if !errors.Is(err, errTransient) {
			t.Fatalf("attempt %d: %v", i, err)
		}
		if ta.token() != tok {
			t.Fatal("the token must be kept")
		}
		ta.rotMu.Lock()
		got := ta.retryAt.Sub(clock.Now())
		ta.rotMu.Unlock()
		if i == 1 && got < 5*time.Second { // Retry-After: 5 is below the backoff
			t.Fatalf("retry in %s", got)
		}
		if got != want {
			t.Fatalf("attempt %d: backoff %s, want %s", i, got, want)
		}
		// Inside the window nothing is sent.
		calls := saas.rotateCalls
		if rotated, err := ta.maybeRotate(); rotated || err != nil || saas.rotateCalls != calls {
			t.Fatal("a rotation was attempted inside the backoff window")
		}
		clock.Advance(want + time.Second)
	}
	rotated, err := ta.maybeRotate()
	if err != nil || !rotated {
		t.Fatalf("recovery: rotated=%v err=%v", rotated, err)
	}
	if len(ta.codes) != 0 {
		t.Fatal("a transient failure must never exit")
	}

	// The cap.
	ta.rotMu.Lock()
	ta.backoff = 0
	var last time.Duration
	for i := 0; i < 10; i++ {
		_ = ta.failRotateLocked(errors.New("x"), 0)
		last = ta.retryAt.Sub(clock.Now())
	}
	ta.rotMu.Unlock()
	if last != time.Hour {
		t.Fatalf("backoff cap = %s, want 1h", last)
	}
}

func TestAgent_NetworkErrorOnRotationIsTransient(t *testing.T) {
	clock := newClock()
	saas := newFakeSaaS(t, clock)
	ta := newTestAgent(t, saas, clock)
	ta.enrol(t)
	tok := ta.token()
	clock.Advance(fakeTTL/2 + time.Minute)
	ta.http = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection refused")
	})}
	if _, err := ta.maybeRotate(); !errors.Is(err, errTransient) {
		t.Fatalf("err = %v", err)
	}
	if ta.token() != tok || len(ta.codes) != 0 {
		t.Fatal("token kept and no exit expected")
	}
}

// A rotate response lost on the way: the agent keeps the old token, which the
// server still accepts, and the next rotation overwrites the staged one.
func TestAgent_LostRotationResponseDoesNotStrandTheAgent(t *testing.T) {
	clock := newClock()
	saas := newFakeSaaS(t, clock)
	ta := newTestAgent(t, saas, clock)
	ta.enrol(t)
	old := ta.token()
	clock.Advance(fakeTTL/2 + time.Minute)

	real := http.DefaultTransport
	drop := true
	ta.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		resp, err := real.RoundTrip(r)
		if drop && strings.HasSuffix(r.URL.Path, "/token/rotate") && err == nil {
			drop = false
			_ = resp.Body.Close()
			return nil, errors.New("connection reset")
		}
		return resp, err
	})}
	if _, err := ta.maybeRotate(); !errors.Is(err, errTransient) {
		t.Fatalf("err = %v", err)
	}
	if err := ta.heartbeat("online"); err != nil || ta.token() != old {
		t.Fatalf("old token must keep working: %v", err)
	}
	clock.Advance(2 * time.Minute)
	if rotated, err := ta.maybeRotate(); err != nil || !rotated {
		t.Fatalf("rotated=%v err=%v", rotated, err)
	}
	if err := ta.heartbeat("online"); err != nil {
		t.Fatal(err)
	}
}

// Criterion 12: terminal 401.
func TestAgent_TerminalWithoutRegistrationTokenWritesRevokedAndExits78(t *testing.T) {
	clock := newClock()
	saas := newFakeSaaS(t, clock)
	ta := newTestAgent(t, saas, clock)
	ta.enrol(t)
	ta.RegToken = ""
	saas.mu.Lock()
	saas.revoked = true
	saas.mu.Unlock()

	err := ta.heartbeat("online")
	if !errors.Is(err, errRevoked) {
		t.Fatalf("err = %v", err)
	}
	if len(ta.codes) != 1 || ta.codes[0] != 78 {
		t.Fatalf("exit codes = %v, want [78]", ta.codes)
	}
	if !readStateFile(t, ta.StatePath).Revoked {
		t.Fatal("revoked:true not written")
	}
	if !strings.Contains(ta.logs.String(), "revoked or expired (offline > 7 days): re-enrol with -token <registration token>") {
		t.Fatalf("log message missing: %s", ta.logs.String())
	}

	// Start-up with revoked:true and no -token: exit path, no network call.
	before := saas.requests
	fresh := newTestAgent(t, saas, clock)
	fresh.StatePath = ta.StatePath
	if err := fresh.bootstrap(""); !errors.Is(err, errRevoked) {
		t.Fatalf("bootstrap = %v", err)
	}
	if saas.requests != before {
		t.Fatal("start-up of a revoked agent must not call the network")
	}
	// Exiting twice is not attempted.
	_ = ta.heartbeat("online")
	if len(ta.codes) != 1 {
		t.Fatalf("exit requested %d times", len(ta.codes))
	}
}

func TestAgent_TerminalWithRegistrationTokenReEnrols(t *testing.T) {
	clock := newClock()
	saas := newFakeSaaS(t, clock)
	ta := newTestAgent(t, saas, clock)
	ta.enrol(t)
	id, old := ta.snapshot().AgentID, ta.token()
	// The agent was offline past the token's life: both calls get 401.
	clock.Advance(fakeTTL + time.Hour)

	if err := ta.heartbeat("online"); err != nil {
		t.Fatalf("heartbeat after re-enrolment: %v", err)
	}
	s := ta.snapshot()
	if s.Token == old || s.AgentID != id || s.Revoked {
		t.Fatalf("state after re-enrolment: %+v", s)
	}
	if saas.registers != 2 || len(ta.codes) != 0 {
		t.Fatalf("registers=%d exits=%v", saas.registers, ta.codes)
	}

	// A revoked-state file with -token starts over.
	s.Revoked = true
	if err := ta.commit(s); err != nil {
		t.Fatal(err)
	}
	again := newTestAgent(t, saas, clock)
	again.StatePath = ta.StatePath
	if err := again.bootstrap("reg-1"); err != nil {
		t.Fatal(err)
	}
	if again.snapshot().Revoked {
		t.Fatal("revoked flag not cleared")
	}
}

func TestAgent_TerminalWithRefusedRegistrationTokenExits78(t *testing.T) {
	clock := newClock()
	saas := newFakeSaaS(t, clock)
	ta := newTestAgent(t, saas, clock)
	ta.enrol(t)
	saas.mu.Lock()
	saas.regOK = map[string]bool{} // the registration token expired
	saas.mu.Unlock()
	clock.Advance(fakeTTL + time.Hour)

	if err := ta.heartbeat("online"); !errors.Is(err, errRevoked) {
		t.Fatalf("err = %v", err)
	}
	if len(ta.codes) != 1 || ta.codes[0] != 78 {
		t.Fatalf("exit codes = %v", ta.codes)
	}
}

func TestSystemdUnit_DoesNotRestartOnExit78(t *testing.T) {
	unit := systemdUnit("/usr/local/bin/openrisk-agent", "https://app.example", "/var/lib/openrisk/state.json")
	if !strings.Contains(unit, "RestartPreventExitStatus=78") {
		t.Fatalf("unit lacks RestartPreventExitStatus=78:\n%s", unit)
	}
	if !strings.Contains(unit, "Restart=always") {
		t.Fatal("Restart=always must stay")
	}
}

// Criterion 13: a push refused with 401 is re-sent once, same body and HMAC.
func TestAgent_PushRefusedWith401IsResentOnceWithSameSignature(t *testing.T) {
	clock := newClock()
	saas := newFakeSaaS(t, clock)
	ta := newTestAgent(t, saas, clock)
	ta.enrol(t)
	old := ta.token()
	saas.mu.Lock()
	saas.failAuth = 1
	saas.mu.Unlock()

	if err := ta.push("00000000-0000-0000-0000-000000000001", nil, nil, nil); err != nil {
		t.Fatalf("push: %v", err)
	}
	if len(saas.pushes) != 2 {
		t.Fatalf("%d push attempts, want 2", len(saas.pushes))
	}
	a, b := saas.pushes[0], saas.pushes[1]
	if !a.SigOK || !b.SigOK || a.Sig != b.Sig || !bytes.Equal(a.Body, b.Body) {
		t.Fatalf("the re-send must carry the same body and a valid HMAC: %+v", saas.pushes)
	}
	if a.Token != old || b.Token == old {
		t.Fatal("the re-send must use the renewed token")
	}

	// Refused again after renewal: one re-send only, then an error.
	saas.mu.Lock()
	saas.failAuth = 2
	saas.pushes = nil
	saas.mu.Unlock()
	if err := ta.push("00000000-0000-0000-0000-000000000002", nil, nil, nil); err == nil {
		t.Fatal("expected an error when both attempts are refused")
	}
	if len(saas.pushes) != 2 {
		t.Fatalf("%d attempts, want 2", len(saas.pushes))
	}
	if len(ta.codes) != 0 {
		t.Fatal("exited")
	}
}

// Criterion 14: agent.revoked only counts when it names this agent, and then
// only closes the stream.
func TestAgent_RevokedEventFanOut(t *testing.T) {
	clock := newClock()
	saas := newFakeSaaS(t, clock)
	ta := newTestAgent(t, saas, clock)
	ta.enrol(t) // agent-1
	me := ta.snapshot().AgentID

	for name, ids := range map[string][]string{"other agent": {"agent-other"}, "empty": nil, "empty list": {}} {
		if err := ta.handleDispatch(t.Context(), jobDispatch{Type: "agent.revoked", AgentIDs: ids}); err != nil {
			t.Fatalf("%s: event must be ignored, got %v", name, err)
		}
	}
	err := ta.handleDispatch(t.Context(), jobDispatch{Type: "agent.revoked", AgentIDs: []string{"x", me}})
	if !errors.Is(err, errStreamClosed) || errors.Is(err, errRevoked) {
		t.Fatalf("err = %v, want errStreamClosed only", err)
	}
	if len(ta.codes) != 0 || readStateFile(t, ta.StatePath).Revoked {
		t.Fatal("the event alone must not mark the agent revoked or exit")
	}
}

// Criterion 19 (agent side): nothing secret in the log.
func TestAgent_LogsHoldNoTokenOrSecret(t *testing.T) {
	clock := newClock()
	saas := newFakeSaaS(t, clock)
	ta := newTestAgent(t, saas, clock)
	ta.enrol(t)
	first := ta.token()
	clock.Advance(fakeTTL/2 + time.Minute)
	saas.rotateScript = []int{500}
	ta.tick()
	clock.Advance(2 * time.Minute)
	ta.tick()
	second := ta.token()
	saas.mu.Lock()
	saas.revoked = true
	saas.mu.Unlock()
	ta.RegToken = ""
	ta.heartbeat("online")

	logs := ta.logs.String()
	for _, secret := range []string{first, second, saas.secret, "reg-1"} {
		if strings.Contains(logs, secret) {
			t.Fatalf("log leaks %q:\n%s", secret, logs)
		}
	}
}

func TestWriteStateAtomic_RoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "state.json")
	want := State{AgentID: "a", Token: "t", PushSecret: "p", RotateAfter: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), Revoked: true}
	for i := 0; i < 3; i++ { // overwrite in place
		if err := writeStateAtomic(path, want); err != nil {
			t.Fatal(err)
		}
	}
	got := readStateFile(t, path)
	if got.AgentID != want.AgentID || got.Token != want.Token || !got.RotateAfter.Equal(want.RotateAfter) || !got.Revoked {
		t.Fatalf("round trip: %+v", got)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("leftover files: %v", entries)
	}
}

// The signed proof: every rotation the agent makes carries an HMAC body naming it.
func TestAgent_RotationBodyIsSignedAndNamesTheAgent(t *testing.T) {
	clock := newClock()
	saas := newFakeSaaS(t, clock)
	ta := newTestAgent(t, saas, clock)
	ta.enrol(t)
	clock.Advance(fakeTTL/2 + time.Minute)
	if rotated, err := ta.maybeRotate(); err != nil || !rotated {
		t.Fatalf("rotated=%v err=%v", rotated, err)
	}
	if saas.badProofs != 0 || saas.skewed != 0 {
		t.Fatalf("badProofs=%d skewed=%d", saas.badProofs, saas.skewed)
	}
}

// A host clock more than 5 minutes off is a transient problem with a clear log
// line, never a revocation: the token is kept and nothing exits.
func TestAgent_ClockSkewOnRotationIsTransientNotRevocation(t *testing.T) {
	agentClock, serverClock := newClock(), newClock()
	serverClock.Advance(30 * time.Minute)
	saas := newFakeSaaS(t, serverClock)
	ta := newTestAgent(t, saas, agentClock)
	ta.enrol(t)
	tok := ta.token()
	agentClock.Advance(fakeTTL/2 + time.Minute)
	serverClock.Advance(fakeTTL/2 + time.Minute)

	_, err := ta.maybeRotate()
	if !errors.Is(err, errTransient) || errors.Is(err, errRevoked) {
		t.Fatalf("err = %v, want transient", err)
	}
	if saas.skewed != 1 || ta.token() != tok || len(ta.codes) != 0 || ta.snapshot().Revoked {
		t.Fatalf("skewed=%d codes=%v", saas.skewed, ta.codes)
	}
	if !strings.Contains(ta.logs.String(), "clock differs") {
		t.Fatalf("no clear log line: %s", ta.logs.String())
	}
	if err := ta.heartbeat("online"); err != nil {
		t.Fatalf("the old token must keep working: %v", err)
	}
}

// A re-enrolment that fails transiently backs off instead of repeating the
// rotation and the registration on every tick.
func TestAgent_TransientReEnrolmentFailureBacksOff(t *testing.T) {
	clock := newClock()
	saas := newFakeSaaS(t, clock)
	ta := newTestAgent(t, saas, clock)
	ta.enrol(t)
	clock.Advance(fakeTTL + time.Hour) // token expired: heartbeat and rotation both 401
	saas.mu.Lock()
	saas.registerFail = 100
	saas.mu.Unlock()

	if err := ta.heartbeat("online"); !errors.Is(err, errTransient) {
		t.Fatalf("err = %v", err)
	}
	rot, regs := saas.rotateCalls, saas.requests
	for i := 0; i < 5; i++ { // later ticks inside the window
		clock.Advance(10 * time.Second)
		_ = ta.heartbeat("online")
	}
	if saas.rotateCalls != rot {
		t.Fatalf("rotation repeated inside the backoff window: %d -> %d", rot, saas.rotateCalls)
	}
	if saas.requests-regs > 5 {
		t.Fatalf("%d extra requests inside the window; only the heartbeats are expected", saas.requests-regs)
	}
	ta.rotMu.Lock()
	wait := ta.retryAt.Sub(clock.Now())
	ta.rotMu.Unlock()
	if wait <= 0 || wait > time.Minute {
		t.Fatalf("backoff = %s", wait)
	}
	if len(ta.codes) != 0 {
		t.Fatal("a transient failure must never exit")
	}
	// After the window and the SaaS recovering, the agent re-enrols.
	saas.mu.Lock()
	saas.registerFail = 0
	saas.mu.Unlock()
	clock.Advance(2 * time.Minute)
	if err := ta.heartbeat("online"); err != nil {
		t.Fatalf("after recovery: %v", err)
	}
}
