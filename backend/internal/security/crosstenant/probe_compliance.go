// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package crosstenant

// The control chain (#1528): implementations, test definitions and results of an
// internal control, its links to framework requirements, its exceptions, the
// crosswalks between framework controls, catalogue import and a risk's control
// mappings. TestCrossTenant_Compliance runs these, one subtest per route.
//
// Where a route takes two ids, the second kind's seed also yields the first (a
// result yields its test, a requirement link its internal control), so both ids
// name one chain of B's and the attack cannot fail on a mismatched pair.
var complianceProbes = []Probe{
	readAt(post("/api/v1/compliance/frameworks/:frameworkId/import-catalog", `{"catalog_key":"cis-v8"}`, KindFramework),
		"/api/v1/compliance/frameworks/{framework}/controls"),

	allow(readAt(post("/api/v1/compliance/control-mappings", `{"source_control_id":"{{control}}","target_control_id":"{{controlpeer}}","coverage":"full","rationale":"attacker"}`, KindControl, KindControlPeer),
		"/api/v1/compliance/control-mappings?control_id={control}"),
		"a control that is not the caller's answers 400 'source control not found', identically for a foreign and a random id; nothing is written", "RR-11", 400),
	del("/api/v1/compliance/control-mappings/:mappingId", KindCrosswalk),

	get("/api/v1/compliance/controls/:controlId/internal-controls", KindReqLink),
	readAt(post("/api/v1/compliance/internal-controls/:controlId/requirements/:requirementId", `{}`, KindInternalControl, KindControl),
		"/api/v1/compliance/internal-controls/{internalcontrol}/requirements"),
	del("/api/v1/compliance/internal-controls/:controlId/requirements/:requirementId", KindInternalControl, KindReqLink),

	readAt(post("/api/v1/compliance/internal-controls/:controlId/implementations", `{"description":"attacker","status":"in_place","in_place_since":"2026-09-30","applies_to":[{"type":"Asset","id":"{{asset}}"}]}`, KindInternalControl, KindAsset),
		"/api/v1/compliance/internal-controls/{internalcontrol}/implementations"),
	get("/api/v1/compliance/implementations/:implementationId", KindImplementation),
	patch("/api/v1/compliance/implementations/:implementationId", `{"description":"changed by attacker"}`, KindImplementation),
	del("/api/v1/compliance/implementations/:implementationId", KindImplementation),
	get("/api/v1/compliance/implementations/:implementationId/tests", KindImplementation, KindControlTest),
	readAt(post("/api/v1/compliance/implementations/:implementationId/tests", `{"name":"attacker","checks":"x","method":"manual","procedure":"x","cadence":"P3M","pass_criteria":"x"}`, KindImplementation),
		"/api/v1/compliance/implementations/{implementation}/tests"),

	get("/api/v1/compliance/tests/:testId", KindControlTest),
	patch("/api/v1/compliance/tests/:testId", `{"name":"changed by attacker"}`, KindControlTest),
	del("/api/v1/compliance/tests/:testId", KindControlTest),
	get("/api/v1/compliance/tests/:testId/results", KindControlTest, KindTestResult),
	post("/api/v1/compliance/tests/:testId/results", `{"outcome":"fail","observed_at":"2026-11-16T10:00:00Z","note":"attacker"}`, KindControlTest, KindTestResult),
	get("/api/v1/compliance/tests/:testId/results/latest", KindControlTest, KindTestResult),
	get("/api/v1/compliance/tests/:testId/results/:resultId/evidence", KindControlTest, KindTestResult),
	readAt(post("/api/v1/compliance/tests/:testId/results/:resultId/evidence", `{"evidence_id":"{{evidence}}"}`, KindControlTest, KindTestResult, KindEvidence),
		"/api/v1/compliance/tests/{controltest}/results/{testresult}/evidence"),

	get("/api/v1/controls/:controlId/exceptions", KindExcControl),
	post("/api/v1/controls/:controlId/exceptions", `{"owner_id":"{{user}}","reason":"attacker","expires_at":"{{in30d}}"}`, KindExcControl, KindUser),
	post("/api/v1/control-exceptions/:exceptionId/revoke", `{"reason":"attacker"}`, KindControlException),

	readAt(post("/api/v1/risks/:id/control-mappings", `{"framework_id":"{{framework}}","control_id":"{{control}}","note":"attacker"}`, KindRisk, KindControl),
		"/api/v1/risks/{risk}/control-mappings"),
	del("/api/v1/risks/:id/control-mappings/:mappingId", KindRisk, KindRiskMapping),
}
