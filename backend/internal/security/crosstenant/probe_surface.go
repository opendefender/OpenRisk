// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package crosstenant

// Vulnerabilities, threat intelligence, the attack surface, integrations and
// vendor links (#1529). TestCrossTenant_Vulnerabilities_Cti_AttackSurface runs
// these, one subtest per route.
//
// Order matters inside a group where seeds are upserts: a vulnerability
// integration is one row per tenant and source, so every fresh seed of it is the
// same row, and the DELETE comes last. POST /vulnerabilities/integrations/:id/pull
// is exempt under RR-19: its control trips the tenant guard (#1561).
var surfaceProbes = []Probe{
	// An asset schema is addressed by its category, a name every tenant shares:
	// A reads, replaces or resets its own copy (RR-16).
	allow(get("/api/v1/attack-surface/schemas/:category", KindAssetSchema),
		"a category is a fixed name every tenant holds its own schema under: A gets its own copy; B's copy is read unchanged and A's body carries no B canary", "RR-16", 200),
	allow(put("/api/v1/attack-surface/schemas/:category", `{"label":"changed by attacker","attributes":[{"key":"xt_note","label":"attacker","type":"text"}]}`, KindAssetSchema),
		"a category is a fixed name every tenant holds its own schema under: A replaces its own copy; B's copy is read unchanged", "RR-16", 200),
	allow(post("/api/v1/attack-surface/schemas/:category/reset", `{}`, KindAssetSchema),
		"a category is a fixed name every tenant holds its own schema under: A resets its own copy; B's customised copy is read unchanged", "RR-16", 200),
	allow(post("/api/v1/attack-surface/draft-risks/review", `{"risk_ids":["{{risk}}"],"decision":"accept"}`, KindRisk),
		"the review answers 200 with the id under failed ('risque introuvable'), identically for a foreign and a random id; B's draft is read unchanged", "RR-18", 200),

	// A dismissal is keyed by tenant and catalogue CVE: A's dismissal is A's own
	// row (RR-16), and A cannot withdraw B's (404, as for a CVE A never dismissed).
	allow(put("/api/v1/cti/threats/:cve/dismissal", `{}`, KindThreat),
		"a catalogue CVE is a name every tenant can dismiss for itself: A records its own dismissal; B's threat list is read unchanged", "RR-16", 204),
	del("/api/v1/cti/threats/:cve/dismissal", KindThreat),

	// The connection test stops at the integration's endpoint, which the suite
	// cannot reach; B's control is refused past the lookup (RR-17).
	controlAllow(post("/api/v1/integrations/:id/test", `{}`, KindVulnIntegration), "no base_url to test",
		"the owner's control answers 400 'no base_url to test' after loading the integration; a real test needs a reachable endpoint", "RR-17", 400),

	del("/api/v1/vendors/:id/assets/:linkId", KindVendor, KindVendorLink),

	get("/api/v1/vulnerabilities/:id", KindVulnerability),
	get("/api/v1/vulnerabilities/:id/match-candidates", KindVulnerability),
	patch("/api/v1/vulnerabilities/:id/status", `{"status":"triaged"}`, KindVulnerability),
	put("/api/v1/vulnerabilities/:id/asset", `{"asset_id":"{{assetpeer}}"}`, KindVulnerability),
	controlAllow(post("/api/v1/vulnerabilities/:id/ticket", `{}`, KindVulnerability), "ticketing is not configured",
		"the owner's control answers 400 'ticketing is not configured' after loading the finding; a real ticket needs a reachable ITSM", "RR-17", 400),
	del("/api/v1/vulnerabilities/:id", KindVulnerability),

	allow(post("/api/v1/vulnerabilities/bulk/preview", `{"ids":["{{vulnerability}}"],"action":"delete"}`, KindVulnerability),
		"a dry run answers 200 with found:0 and the id under missing, identically for a foreign and a random id; nothing is changed", "RR-10", 200),
	post("/api/v1/vulnerabilities/bulk/change-status", `{"ids":["{{vulnerability}}"],"status":"triaged"}`, KindVulnerability),
	post("/api/v1/vulnerabilities/bulk/delete", `{"ids":["{{vulnerability}}"]}`, KindVulnerability),

	allow(post("/api/v1/vulnerabilities/ingest", `{"source":"manual","default_asset_id":"{{asset}}","findings":[{"title":"attacker finding","external_id":"xt-attacker-{{run}}"}]}`, KindAsset),
		"a default_asset_id outside the caller's tenant is ignored and the finding lands unassigned in A's register (201), identically for a foreign and a random id; B's asset is read unchanged", "RR-18", 201),

	get("/api/v1/vulnerabilities/integrations/:id", KindVulnIntegration),
	del("/api/v1/vulnerabilities/integrations/:id", KindVulnIntegration),
}
