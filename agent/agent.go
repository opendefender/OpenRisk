// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package main

import (
	"bufio"
	"bytes"
	"context"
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
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// exitRevoked is the exit status of an agent that can no longer authenticate and
// has no registration token to re-enrol with. The printed systemd unit lists it
// in RestartPreventExitStatus so the host does not restart-loop (D-139).
const exitRevoked = 78

const (
	// rotateBackoffMin and rotateBackoffMax bound the wait after a rotation that
	// failed for a transient reason (429, 5xx, network): 1 min doubling to 1 h.
	rotateBackoffMin = time.Minute
	rotateBackoffMax = time.Hour
)

var (
	// errRevoked: the server refuses this agent's credentials and nothing could
	// renew them. The agent has written revoked:true and is exiting.
	errRevoked = errors.New("agent revoked")
	// errRotateRefused: the server answered the rotation with 401.
	errRotateRefused = errors.New("rotation refused (401)")
	// errTransient wraps a failure that leaves the credentials as they are and is
	// retried later: 429, 5xx, a network error, a failed state write.
	errTransient = errors.New("transient failure")
	// errUnauthorized: a request was still refused with 401 after the credentials
	// were renewed. Reported to the caller, which retries on its own schedule.
	errUnauthorized = errors.New("unauthorized after renewing the credentials")
	// errStreamClosed: the SaaS named this agent in agent.revoked. The stream is
	// closed and the reconnect decides, because the event alone proves nothing.
	errStreamClosed = errors.New("agent.revoked received, closing the stream")
)

// statusError is a non-success HTTP answer, kept typed so callers can branch on it.
type statusError struct {
	Op     string
	Status int
	Body   string
}

func (e *statusError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("%s HTTP %d", e.Op, e.Status)
	}
	return fmt.Sprintf("%s HTTP %d: %s", e.Op, e.Status, e.Body)
}

// State is the only thing the agent persists — its identity + credentials.
type State struct {
	AgentID    string `json:"agent_id"`
	Token      string `json:"token"`       // scoped "scanner" JWT (7d)
	PushSecret string `json:"push_secret"` // HMAC-SHA256 key for push signing
	// RotateAfter is when the token should be renewed, on the LOCAL clock: the
	// server sends a duration and the agent adds it to its own now, so skew
	// between the two clocks changes nothing (D-139).
	RotateAfter time.Time `json:"rotate_after,omitzero"`
	// Revoked is written when the credentials were refused and could not be
	// renewed. A restart then exits at once instead of looping on the network.
	Revoked bool `json:"revoked,omitempty"`
}

// Agent holds runtime config and the loaded State.
type Agent struct {
	Server    string
	StatePath string
	Name      string
	Hostname  string
	OS        string

	// RegToken is the registration token from -token / OPENRISK_TOKEN. Empty
	// once the agent runs from its state file alone.
	RegToken string

	// State is read and replaced through the accessors below once the loops run.
	State State
	// mu guards State. rotMu serialises renewals (single-flight) and holds the
	// backoff state.
	mu      sync.RWMutex
	rotMu   sync.Mutex
	backoff time.Duration
	retryAt time.Time

	busy atomic.Bool
	// invBusy guards the inventory slot, separate from scans (#910).
	invBusy atomic.Bool
	http    *http.Client

	// now and exit are replaced by tests: a simulated clock, and a recorder for
	// the exit status.
	now      func() time.Time
	exit     func(int)
	exitOnce sync.Once
}

func (a *Agent) client() *http.Client {
	if a.http == nil {
		a.http = &http.Client{Timeout: 30 * time.Second}
	}
	return a.http
}

func (a *Agent) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func (a *Agent) snapshot() State {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.State
}

func (a *Agent) token() string { return a.snapshot().Token }

// commit makes next the agent's state: written to disk first, swapped in memory
// only when the write succeeded, so a token is never used before it is saved.
func (a *Agent) commit(next State) error {
	if err := writeStateAtomic(a.StatePath, next); err != nil {
		return err
	}
	a.mu.Lock()
	a.State = next
	a.mu.Unlock()
	return nil
}

// exitRevokedOnce ends the process with the revoked status, once.
func (a *Agent) exitRevokedOnce() {
	a.exitOnce.Do(func() {
		if a.exit != nil {
			a.exit(exitRevoked)
			return
		}
		os.Exit(exitRevoked)
	})
}

// --- state persistence -----------------------------------------------------

func (a *Agent) loadState() error {
	b, err := os.ReadFile(a.StatePath)
	if err != nil {
		return err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	a.mu.Lock()
	a.State = s
	a.mu.Unlock()
	return nil
}

// writeStateAtomic replaces the state file without ever leaving a torn one: the
// content goes to a temporary file in the same directory (created 0600), is
// fsynced, then renamed over the target. A crash leaves the old file or the new
// one, never half of either.
func writeStateAtomic(path string, s State) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if err := tmp.Chmod(0o600); err != nil && runtime.GOOS != "windows" {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	// Make the rename itself durable. Not supported everywhere (Windows), and a
	// failure here does not undo the write.
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// --- registration ----------------------------------------------------------

type registerResponse struct {
	Agent struct {
		ID string `json:"id"`
	} `json:"agent"`
	Token           string `json:"token"`
	PushSecret      string `json:"push_secret"`
	RotateInSeconds int64  `json:"rotate_in_seconds"`
}

// register enrols with the 24h registration token and replaces the state. The
// server keeps the agent id when the host's row is not revoked.
func (a *Agent) register(regToken string) error {
	body, _ := json.Marshal(map[string]string{
		"name": a.Name, "version": AgentVersion, "hostname": a.Hostname, "os": a.OS,
	})
	req, _ := http.NewRequest(http.MethodPost, a.Server+"/api/v1/scanner/agents/register", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+regToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return &statusError{Op: "register", Status: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}
	var rr registerResponse
	if err := json.NewDecoder(resp.Body).Decode(&rr); err != nil {
		return err
	}
	return a.commit(State{
		AgentID: rr.Agent.ID, Token: rr.Token, PushSecret: rr.PushSecret,
		RotateAfter: a.rotateAfterFrom(rr.Token, rr.RotateInSeconds),
	})
}

// rotateAfterFrom is the local time at which a token received now should be
// renewed: now plus the server's duration. A server that sent none (older than
// D-139) falls back to the middle of the token's own lifetime.
func (a *Agent) rotateAfterFrom(token string, inSeconds int64) time.Time {
	if inSeconds > 0 {
		return a.clock().Add(time.Duration(inSeconds) * time.Second)
	}
	return a.deriveRotateAfter(token)
}

// deriveRotateAfter is the halfway point between the JWT's iat and exp. The
// token is decoded WITHOUT verification: this is the agent reading its own
// credential to schedule itself, and the server verifies every request anyway.
// A token that cannot be read is rotated at once.
func (a *Agent) deriveRotateAfter(token string) time.Time {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return a.clock()
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return a.clock()
	}
	var c struct {
		IAT int64 `json:"iat"`
		EXP int64 `json:"exp"`
	}
	if json.Unmarshal(raw, &c) != nil || c.IAT <= 0 || c.EXP <= c.IAT {
		return a.clock()
	}
	return time.Unix(c.IAT+(c.EXP-c.IAT)/2, 0)
}

// bootstrap loads the state or enrols. It returns errRevoked when the state says
// the agent was refused and there is no registration token to start over with:
// no network call is made in that case.
func (a *Agent) bootstrap(regToken string) error {
	a.RegToken = regToken
	if err := a.loadState(); err != nil {
		if regToken == "" {
			return fmt.Errorf("no saved state at %s and no -token to enrol with", a.StatePath)
		}
		log.Printf("enrolling with %s …", a.Server)
		if err := a.register(regToken); err != nil {
			return fmt.Errorf("registration failed: %w", err)
		}
		log.Printf("enrolled as agent %s", a.snapshot().AgentID)
		return nil
	}
	s := a.snapshot()
	if s.Revoked {
		if regToken == "" {
			return errRevoked
		}
		log.Printf("state is marked revoked; enrolling again with %s …", a.Server)
		if err := a.register(regToken); err != nil {
			return fmt.Errorf("registration failed: %w", err)
		}
		log.Printf("enrolled as agent %s", a.snapshot().AgentID)
		return nil
	}
	if s.RotateAfter.IsZero() {
		// A state file from before D-139 has no schedule.
		s.RotateAfter = a.deriveRotateAfter(s.Token)
		a.mu.Lock()
		a.State = s
		a.mu.Unlock()
	}
	log.Printf("resumed as agent %s (state: %s)", s.AgentID, a.StatePath)
	return nil
}

// --- authenticated requests and credential renewal -------------------------

// authedDo sends the request build produces with the agent's current token. A
// 401 triggers recoverAuth and one re-send with the token it leaves in place; a
// second 401 is reported as errUnauthorized. build is called once per attempt, so
// a body and its HMAC are rebuilt unchanged: a 401 means nothing was processed.
func (a *Agent) authedDo(c *http.Client, build func(token string) (*http.Request, error)) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		tok := a.token()
		req, err := build(tok)
		if err != nil {
			return nil, err
		}
		resp, err := c.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusUnauthorized {
			return resp, nil
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if attempt == 1 {
			return nil, errUnauthorized
		}
		if err := a.recoverAuth(tok); err != nil {
			return nil, err
		}
	}
}

// recoverAuth reacts to a 401 on a request sent with token used.
//   - used is no longer the current token (another request rotated meanwhile):
//     nothing to do, the caller retries with the current one.
//   - used is current: renew it with a single-flight rotation using that token.
//     200 recovers; 401 is terminal; 429, 5xx and network errors are transient.
func (a *Agent) recoverAuth(used string) error {
	a.rotMu.Lock()
	defer a.rotMu.Unlock()
	if a.snapshot().Revoked {
		return errRevoked
	}
	if a.token() != used {
		return nil
	}
	return a.renewLocked()
}

// renewLocked rotates the current token; a refused rotation is terminal.
func (a *Agent) renewLocked() error {
	err := a.rotateLocked()
	if errors.Is(err, errRotateRefused) {
		return a.terminalLocked()
	}
	return err
}

// rotateLocked calls POST /scanner/agent/token/rotate with the current token and
// installs the answer. The new token is written to disk before it is swapped in,
// so it is never used unsaved; if the response or the write is lost the agent
// keeps the old token, which the server still accepts, and tries again.
func (a *Agent) rotateLocked() error {
	if now := a.clock(); now.Before(a.retryAt) {
		return fmt.Errorf("%w: next rotation attempt at %s", errTransient, a.retryAt.UTC().Format(time.RFC3339))
	}
	cur := a.snapshot()
	// The body is signed with the push secret, like a push: a bearer token
	// captured on the wire is not enough to rotate. The timestamp is the local
	// clock, which the server checks within 5 minutes of its own.
	body, _ := json.Marshal(map[string]string{
		"agent_id": cur.AgentID, "timestamp": a.clock().UTC().Format(time.RFC3339),
	})
	mac := hmac.New(sha256.New, []byte(cur.PushSecret))
	mac.Write(body)
	req, _ := http.NewRequest(http.MethodPost, a.Server+"/api/v1/scanner/agent/token/rotate", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+cur.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-OpenRisk-Signature", hex.EncodeToString(mac.Sum(nil)))
	resp, err := a.client().Do(req)
	if err != nil {
		return a.failRotateLocked(fmt.Errorf("rotate: %w", err), 0)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
		var out struct {
			Token           string `json:"token"`
			RotateInSeconds int64  `json:"rotate_in_seconds"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out); err != nil || out.Token == "" {
			return a.failRotateLocked(errors.New("rotate: unreadable response"), 0)
		}
		next := cur
		next.Token = out.Token
		next.RotateAfter = a.rotateAfterFrom(out.Token, out.RotateInSeconds)
		if err := a.commit(next); err != nil {
			return a.failRotateLocked(fmt.Errorf("rotate: saving the new token: %w", err), 0)
		}
		a.backoff, a.retryAt = 0, time.Time{}
		log.Printf("token rotated, next rotation after %s", next.RotateAfter.UTC().Format(time.RFC3339))
		return nil
	case resp.StatusCode == http.StatusUnauthorized:
		var out struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&out)
		if out.Error == "clock_skew" {
			// A signed request the server read but whose timestamp it rejects: this
			// host's clock is more than 5 minutes off. Not a revocation.
			log.Printf("token rotation refused: this host's clock differs from the server's by more than 5 minutes; fix the system clock (NTP). The current token is kept.")
			return a.failRotateLocked(errors.New("rotate: clock skew"), 0)
		}
		return errRotateRefused
	default:
		wait := time.Duration(0)
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			wait = time.Duration(s) * time.Second
		}
		return a.failRotateLocked(&statusError{Op: "rotate", Status: resp.StatusCode}, wait)
	}
}

// failRotateLocked records a transient rotation failure: the wait doubles from
// one minute up to one hour (or the server's Retry-After when longer), and the
// token is left as it is.
func (a *Agent) failRotateLocked(cause error, retryAfter time.Duration) error {
	switch {
	case a.backoff == 0:
		a.backoff = rotateBackoffMin
	case a.backoff < rotateBackoffMax:
		a.backoff = min(a.backoff*2, rotateBackoffMax)
	}
	wait := max(a.backoff, min(retryAfter, rotateBackoffMax))
	a.retryAt = a.clock().Add(wait)
	return fmt.Errorf("%w: %w", errTransient, cause)
}

// terminalLocked runs when the server refuses both the request and a rotation
// with the current token. With a registration token the agent enrols again;
// without one it records revoked:true and exits with status 78.
func (a *Agent) terminalLocked() error {
	if a.RegToken != "" {
		log.Printf("credentials refused; enrolling again with the registration token")
		err := a.register(a.RegToken)
		if err == nil {
			a.backoff, a.retryAt = 0, time.Time{}
			return nil
		}
		var se *statusError
		if !errors.As(err, &se) || (se.Status != http.StatusUnauthorized && se.Status != http.StatusForbidden) {
			// Back off like a failed rotation: without it every 401 repeats the
			// rotation and the registration on each tick.
			return a.failRotateLocked(fmt.Errorf("re-enrolment: %w", err), 0)
		}
		log.Printf("the registration token was refused: %v", err)
	}
	s := a.snapshot()
	s.Revoked = true
	if err := a.commit(s); err != nil {
		log.Printf("could not record the revoked state: %v", err)
	}
	log.Println("revoked or expired (offline > 7 days): re-enrol with -token <registration token>")
	a.exitRevokedOnce()
	return errRevoked
}

// maybeRotate renews the token when the local clock has passed rotate_after. It
// reports whether the token changed.
func (a *Agent) maybeRotate() (bool, error) {
	if a.clock().Before(a.snapshot().RotateAfter) {
		return false, nil
	}
	a.rotMu.Lock()
	defer a.rotMu.Unlock()
	if a.snapshot().Revoked {
		return false, errRevoked
	}
	if a.clock().Before(a.retryAt) {
		return false, nil // backing off; the old token is still accepted
	}
	before := a.token()
	if err := a.renewLocked(); err != nil {
		return false, err
	}
	return a.token() != before, nil
}

// --- heartbeat -------------------------------------------------------------

func (a *Agent) heartbeat(status string) error {
	resp, err := a.authedDo(a.client(), func(tok string) (*http.Request, error) {
		req, err := http.NewRequest(http.MethodPost, a.Server+"/api/v1/scanner/agent/heartbeat?status="+status, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		return req, nil
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("heartbeat HTTP %d", resp.StatusCode)
	}
	return nil
}

// --- SSE job stream --------------------------------------------------------

type jobDispatch struct {
	Type     string   `json:"type"`
	JobID    string   `json:"job_id"`
	ConfigID string   `json:"config_id"`
	Provider string   `json:"provider"`
	ScanType string   `json:"scan_type"` // discovery | vulnerability; absent = vulnerability (#1164)
	Targets  []string `json:"targets"`
	AgentIDs []string `json:"agent_ids"`
}

// stream opens the SSE job stream and blocks reading it until the connection
// drops or the context is cancelled. Each queued job is handled on a worker so
// the read loop keeps flowing.
func (a *Agent) stream(ctx context.Context) error {
	// A long-lived request: no client timeout for the stream body.
	resp, err := a.authedDo(&http.Client{}, func(tok string) (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.Server+"/api/v1/scanner/agent/stream", nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Accept", "text/event-stream")
		return req, nil
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("stream HTTP %d", resp.StatusCode)
	}
	log.Println("SSE job stream connected")

	reader := bufio.NewReader(resp.Body)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		line = strings.TrimRight(line, "\r\n")
		if !strings.HasPrefix(line, "data:") {
			continue // comments (": connected"/": keepalive") + blank lines
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		var d jobDispatch
		if json.Unmarshal([]byte(payload), &d) != nil {
			continue
		}
		if err := a.handleDispatch(ctx, d); err != nil {
			return err
		}
	}
}

// handleDispatch acts on one SSE event. agent.revoked only counts when it names
// this agent explicitly: the tenant channel reaches every agent of the tenant, so
// an event naming nobody, or someone else, is ignored. Even when it names this
// agent it only closes the stream; the reconnect, which authenticates, decides.
func (a *Agent) handleDispatch(ctx context.Context, d jobDispatch) error {
	switch d.Type {
	case "agent.revoked":
		if slices.Contains(d.AgentIDs, a.snapshot().AgentID) {
			return errStreamClosed
		}
	case "scan.job":
		a.dispatchJob(ctx, d)
	case "inventory.job":
		a.dispatchInventory(ctx, d)
	}
	return nil
}

func (a *Agent) dispatchJob(ctx context.Context, d jobDispatch) {
	if !a.forMe(d.AgentIDs) {
		return
	}
	if !a.busy.CompareAndSwap(false, true) {
		log.Printf("job %s arrived while busy — skipping (will stay queued for another agent)", d.JobID)
		return
	}
	go func() {
		defer a.busy.Store(false)
		a.runJob(ctx, d)
	}()
}

// dispatchInventory runs an inventory job on its own slot: it is quick and
// must not wait behind, or block, a network scan (#910).
func (a *Agent) dispatchInventory(ctx context.Context, d jobDispatch) {
	if !a.forMe(d.AgentIDs) {
		return
	}
	if !a.invBusy.CompareAndSwap(false, true) {
		log.Printf("inventory %s arrived while one is running — skipping", d.JobID)
		return
	}
	go func() {
		defer a.invBusy.Store(false)
		a.runInventory(ctx, d)
	}()
}

// forMe reports whether a job restricted to specific agents includes this one.
func (a *Agent) forMe(agentIDs []string) bool {
	if len(agentIDs) == 0 {
		return true
	}
	for _, id := range agentIDs {
		if id == a.snapshot().AgentID {
			return true
		}
	}
	return false
}
