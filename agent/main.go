// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

// Command openrisk-agent is the on-prem OpenRisk Scanner Agent.
//
// It enrols with the SaaS using a 24h registration token, then runs continuously
// in the background: it holds an SSE stream for jobs, heartbeats to stay online,
// and on a job it runs nmap (and osquery when present) LOCALLY, then pushes the
// results back over an RS256 (scoped "scanner") + HMAC-SHA256-signed channel.
//
// It is stateless with respect to scan data: nothing but its own credentials is
// persisted, and scan output is discarded after each push.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"
)

// AgentVersion is stamped into registrations and used by the updater.
const AgentVersion = "1.1.0"

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)

	var (
		server    = flag.String("server", envOr("OPENRISK_SERVER", "http://localhost:8080"), "OpenRisk SaaS base URL")
		regToken  = flag.String("token", os.Getenv("OPENRISK_TOKEN"), "24h registration token (first run only)")
		name      = flag.String("name", "", "agent display name (default: hostname)")
		statePath = flag.String("state", defaultStatePath(), "path to the agent state file")
		install   = flag.Bool("install", false, "print a systemd unit for this agent and exit")
		showVer   = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()

	if *showVer {
		fmt.Println("openrisk-agent", AgentVersion, runtime.GOOS+"/"+runtime.GOARCH)
		return
	}
	if *install {
		printSystemdUnit(*server, *statePath)
		return
	}

	hostname, _ := os.Hostname()
	displayName := *name
	if displayName == "" {
		displayName = hostname
	}

	ag := &Agent{
		Server:    trimSlash(*server),
		StatePath: *statePath,
		Name:      displayName,
		Hostname:  hostname,
		OS:        runtime.GOOS,
	}

	// Load or create state (enrol).
	if err := ag.bootstrap(*regToken); err != nil {
		if errors.Is(err, errRevoked) {
			log.Println("revoked or expired (offline > 7 days): re-enrol with -token <registration token>")
			os.Exit(exitRevoked)
		}
		log.Fatalf("%v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Background loops: heartbeat, auto-update check. The SSE stream runs on the
	// main goroutine and reconnects until the context is cancelled.
	go ag.heartbeatLoop(ctx)
	go ag.updateLoop(ctx)

	log.Printf("OpenRisk Agent %s online — hostname=%s os=%s", AgentVersion, hostname, runtime.GOOS)
	ag.streamLoop(ctx)
	log.Println("agent stopped")
}

// streamLoop holds the SSE job stream, reconnecting with backoff until the
// context is cancelled or the agent is revoked.
func (a *Agent) streamLoop(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		err := a.stream(ctx)
		if errors.Is(err, errRevoked) {
			return // exit status 78 already requested
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("stream disconnected: %v (reconnecting in %s)", err, backoff)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func (a *Agent) heartbeatLoop(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.tick()
		}
	}
}

// tick is one heartbeat interval: renew the token if its time has come, then
// heartbeat. After a rotation that heartbeat carries the new token, which is
// what promotes it on the server (D-139).
func (a *Agent) tick() {
	if _, err := a.maybeRotate(); err != nil && !errors.Is(err, errRevoked) {
		log.Printf("token rotation failed: %v", err)
	}
	if err := a.heartbeat("online"); err != nil && !errors.Is(err, errRevoked) {
		log.Printf("heartbeat failed: %v", err)
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func trimSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}
