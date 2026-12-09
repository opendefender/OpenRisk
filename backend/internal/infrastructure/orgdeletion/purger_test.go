// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package orgdeletion

import (
	"testing"

	"github.com/opendefender/openrisk/internal/security/isolation"
)

// #1533 criterion 6, without a database: no table of the isolation registry is
// retained, classified as global, or treated as a child, so the purge erases each
// of them by its tenant column. TestTablePurger_EveryTableIsClassified_Postgres
// checks the same against the live schema.
func TestTablePurger_RegistryTablesAreErased(t *testing.T) {
	children := map[string]bool{}
	for _, r := range ChildTables {
		children[r.Table] = true
	}
	for _, reg := range isolation.TenantTables {
		if _, ok := RetainedTables[reg]; ok {
			t.Errorf("registered tenant table %s is retained by the purge", reg)
		}
		if _, ok := GlobalTables[reg]; ok {
			t.Errorf("registered tenant table %s is classified as global", reg)
		}
		if children[reg] {
			t.Errorf("registered tenant table %s is classified as a child", reg)
		}
	}
}

// Every child rule names safe identifiers: they are formatted into SQL.
func TestTablePurger_ChildRulesAreIdentifiers(t *testing.T) {
	for _, r := range ChildTables {
		for _, s := range []string{r.Table, r.Column, r.Parent} {
			if !identRe.MatchString(s) {
				t.Errorf("child rule %+v: %q is not an identifier", r, s)
			}
		}
		if r.ParentKey != "id" && r.ParentKey != "id::text" {
			t.Errorf("child rule %+v: unexpected parent key %q", r, r.ParentKey)
		}
	}
	for _, a := range append(append([]string{}, AccountTables...), restampTables...) {
		if !identRe.MatchString(a) {
			t.Errorf("account table %q is not an identifier", a)
		}
	}
}
