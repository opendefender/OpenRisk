//go:build crosstenant

// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package crosstenant

import (
	"database/sql"
	"errors"
	"fmt"
	"math/rand"
	"net/url"
	"os"
	"sync"
	"time"

	_ "github.com/lib/pq" // the suite's only SQL: the deployment-wide CVE catalogue
)

// The SQL seeds of SQLSeeds. Each writes a row no user-facing route can write,
// and none writes tenant data: what a tenant owns always goes through the API.

var (
	catalogueOnce sync.Once
	catalogueDB   *sql.DB
	catalogueErr  error
)

// catalogueCVE inserts one synthetic CVE into cti_vulnerabilities and returns
// its id, or "" (logged) when the database is unreachable. The table has no
// tenant column: the catalogue is deployment-wide and only the feed sync writes
// it, by an outbound fetch the suite environment cannot make. The id is in the
// far-future year 2099, so it cannot collide with a CVE the feed knows today.
func (h *harness) catalogueCVE() string {
	catalogueOnce.Do(func() {
		dsn := os.Getenv("DATABASE_URL")
		if dsn == "" {
			catalogueErr = fmt.Errorf("DATABASE_URL is not set: the CVE catalogue seed needs the server's database (make test-cross-tenant sets it)")
			return
		}
		// A malformed URL would reach the log inside a *url.Error, password
		// included: refuse it here with a fixed message instead.
		if _, err := url.Parse(dsn); err != nil {
			catalogueErr = fmt.Errorf("DATABASE_URL is not a valid URL")
			return
		}
		catalogueDB, catalogueErr = sql.Open("postgres", dsn)
	})
	if catalogueErr != nil {
		h.t.Logf("seed: %v", catalogueErr)
		return ""
	}
	// A CVE already in the table (an earlier run on the same database) may carry
	// another tenant's dismissal, so only a row this call created is used.
	for attempt := 0; attempt < 5; attempt++ {
		cve := fmt.Sprintf("CVE-2099-%07d", rand.Intn(9_000_000)+1_000_000)
		now := time.Now().UTC()
		res, err := catalogueDB.Exec(`INSERT INTO cti_vulnerabilities
			(cve_id, cvss_v3, severity, description, published_at, cisa_known, last_updated_at, created_at, updated_at)
			VALUES ($1, 7.5, 'high', $2, $3, false, $3, $3, $3)
			ON CONFLICT (cve_id) DO NOTHING`,
			cve, "xt-"+h.run+" synthetic catalogue entry", now)
		if err != nil {
			// A connection error can wrap the URL (*url.Error): print its
			// operation and cause only, never the DSN.
			var ue *url.Error
			if errors.As(err, &ue) {
				err = fmt.Errorf("%s: %v", ue.Op, ue.Err)
			}
			h.t.Logf("seed: insert into cti_vulnerabilities failed: %v", err)
			return ""
		}
		if n, _ := res.RowsAffected(); n == 1 {
			return cve
		}
	}
	h.t.Logf("seed: no unused synthetic CVE id after 5 attempts")
	return ""
}
