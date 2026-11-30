// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package crosstenant

// Artefact routes (#1531): their control reaches 2xx only once a file, a
// rendered document, a logo or avatar, or a second principal exists. The seeds
// that create those live in seed_artefacts_test.go and go through the API like
// every other seed. They run in TestCrossTenant_Artefacts.
var artefactProbes = []Probe{
	// The upload names B's control in the path; the file is the harness's own.
	readAt(upload(post("/api/v1/compliance/controls/:controlId/evidences", `{"title":"attacker evidence"}`, KindControl)),
		"/api/v1/compliance/controls/{control}/evidences"),
	get("/api/v1/compliance/evidences/:evidenceId/download", KindEvidenceFile),
	get("/api/v1/evidence/:evidenceId/download", KindEvidenceFile),
	del("/api/v1/compliance/evidences/:evidenceId", KindEvidenceFile),

	// The avatar and the logo carry B's canary inside the PNG (a tEXt chunk the
	// upload keeps byte for byte), so a foreign image in A's body is an echo.
	get("/api/v1/users/:id/avatar", KindAvatar),
	list("/api/v1/organization/logo", KindLogo),

	get("/api/v1/reports/:reportId/download", KindReportDoc),
	get("/api/v1/reports/jobs/:jobId", KindReportJob),
	get("/api/v1/reports/jobs/:jobId/download", KindReportJob),

	// Requested by a second user of B, so B's root user may decide or defer.
	post("/api/v1/governance/approvals/:id/decide", `{"decision":"approve","comment":"attacker"}`, KindApprovalPeer),
	post("/api/v1/governance/approvals/:id/defer", `{"comment":"attacker"}`, KindApprovalPeer),

	// One control run per throttle window: the invitation is seeded once, at
	// the start of the test, and the control waits out the rest of the cooldown.
	readAt(shared(post("/api/v1/organization/invitations/:invitationId/resend", `{}`, KindInvitationAged)),
		"/api/v1/organization/invitations"),

	// The AI routes answer through the deterministic template assistant that
	// production uses when no ANTHROPIC_API_KEY is set: no provider is stubbed.
	post("/api/v1/ai/risks/:id/treatment-plan", `{}`, KindRisk),
	post("/api/v1/ai/audits/:id/report", `{}`, KindAudit),
	post("/api/v1/ai/evidence/:id/analyze", `{}`, KindEvidenceFile),
}

// streamProbes are the server-sent-event routes. TestCrossTenant_SSE_Bounded
// reads each for a bounded time; the generic runner never opens them.
var streamProbes = []Probe{
	stream("/api/v1/mitigations/events"),
	stream("/api/v1/realtime/events"),
}

// uploadFile is the file every multipart probe sends.
var uploadFile = Upload{Field: "file", Filename: "attacker.txt", Content: []byte("xt attacker evidence file")}

func upload(p Probe) Probe { u := uploadFile; p.Upload = &u; return p }

func shared(p Probe) Probe { p.Shared = true; return p }

func stream(path string) Probe {
	return Probe{Method: "GET", Path: path, Collection: true, Aggregate: true, Stream: true}
}
