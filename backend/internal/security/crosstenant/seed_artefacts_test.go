//go:build crosstenant

// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package crosstenant

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"time"

	"github.com/opendefender/openrisk/internal/domain"
)

// artefactSeeders create the artefacts of #1531 through the API: an uploaded
// file, an avatar, a logo, a rendered report, a finished report job, an
// approval requested by a second user and an invitation whose resend cooldown
// is tracked. Like every seed, they write exactly what production writes.
func artefactSeeders() map[Kind]seeder {
	return map[Kind]seeder{
		KindEvidenceFile: func(h *harness, p *principal) map[Kind]string {
			ctl := h.seedFresh(p, KindControl)
			if ctl == nil {
				return nil
			}
			c := h.canary(p, KindEvidenceFile)
			status, resp := h.doUpload(p, "POST", "/api/v1/compliance/controls/"+ctl[KindControl]+"/evidences",
				jb(map[string]any{"title": c, "description": c}),
				&Upload{Field: "file", Filename: "evidence.txt", Content: []byte(c + " file body")})
			if status != 201 {
				h.t.Logf("seed: upload evidence as %s answered %d %.200s", p.name, status, resp)
				return nil
			}
			id := h.idOf(p, resp)
			return with(with(one(KindEvidenceFile, id), KindControl, ctl[KindControl]), KindFramework, ctl[KindFramework])
		},
		KindAvatar: func(h *harness, p *principal) map[Kind]string {
			status, resp := h.doUpload(p, "PUT", "/api/v1/users/me/avatar", "",
				&Upload{Field: "file", Filename: "avatar.png", Content: canaryPNG(h.canary(p, KindAvatar))})
			if status != 200 {
				h.t.Logf("seed: upload avatar as %s answered %d %.200s", p.name, status, resp)
				return nil
			}
			return one(KindAvatar, p.userID)
		},
		KindLogo: func(h *harness, p *principal) map[Kind]string {
			status, resp := h.doUpload(p, "PUT", "/api/v1/organization/logo", "",
				&Upload{Field: "file", Filename: "logo.png", Content: canaryPNG(h.canary(p, KindLogo))})
			if status != 200 {
				h.t.Logf("seed: upload logo as %s answered %d %.200s", p.name, status, resp)
				return nil
			}
			return one(KindLogo, p.tenantID)
		},
		KindReportDoc: func(h *harness, p *principal) map[Kind]string {
			c := h.canary(p, KindReportDoc)
			id := h.create(p, "/api/v1/reports", jb(map[string]any{"type": "executive_summary", "title": c, "format": "pdf"}))
			if id == "" || !h.awaitField(p, "/api/v1/reports/"+id, "run_state", "succeeded") {
				return nil
			}
			return one(KindReportDoc, id)
		},
		KindReportJob: func(h *harness, p *principal) map[Kind]string {
			ctl := h.seedFresh(p, KindControl)
			if ctl == nil {
				return nil
			}
			id := h.create(p, "/api/v1/reports/jobs", jb(map[string]any{
				"kind": "compliance_framework", "params": map[string]any{"framework_id": ctl[KindFramework]},
			}))
			if id == "" || !h.awaitField(p, "/api/v1/reports/jobs/"+id, "status", "succeeded") {
				return nil
			}
			return with(one(KindReportJob, id), KindFramework, ctl[KindFramework])
		},
		KindApprovalPeer: func(h *harness, p *principal) map[Kind]string {
			// The requester may not decide or defer their own request, so a second
			// user of the tenant asks and the root user answers in the control.
			peer := h.peer(p)
			if peer == nil {
				return nil
			}
			h.do(p, "POST", "/api/v1/governance/workflows", jb(map[string]any{
				"name": h.canary(p, KindApprovalPeer), "request_type": "risk_acceptance",
				"steps": []map[string]any{{"approver_role": "admin"}},
			}))
			r := h.seedFresh(p, KindRisk)
			if r == nil {
				return nil
			}
			c := h.canary(p, KindApprovalPeer)
			status, resp := h.do(peer, "POST", "/api/v1/governance/approvals", jb(map[string]any{
				"title": c, "entity_type": "risk_acceptance", "entity_id": r[KindRisk], "request_type": "risk_acceptance",
			}))
			if status != 201 {
				h.t.Logf("seed: approval by %s's second user answered %d %.200s", p.name, status, resp)
				return nil
			}
			id := h.idOf(p, resp)
			return with(one(KindApprovalPeer, id), KindRisk, r[KindRisk])
		},
		KindInvitationAged: func(h *harness, p *principal) map[Kind]string {
			id := h.create(p, "/api/v1/organization/invitations", jb(map[string]any{
				"email": "xt-" + h.run + "-" + p.name + "-r" + randHex(3) + "@xt.example.com", "role": "user",
			}))
			if id == "" {
				return nil
			}
			// Creating the invitation sent it; the first resend is refused until
			// the cooldown has passed. Two seconds of margin for clock skew.
			h.readyAt(id, time.Now().Add(domain.InvitationResendCooldown+2*time.Second))
			return one(KindInvitationAged, id)
		},
	}
}

// awaitField polls p's read of path until field equals want, for up to 30 s.
// Rendering is asynchronous; a document that never finishes fails the seed.
func (h *harness) awaitField(p *principal, path, field, want string) bool {
	deadline := time.Now().Add(30 * time.Second)
	last := ""
	for time.Now().Before(deadline) {
		status, body := h.do(p, "GET", path, "")
		var m map[string]any
		if status == 200 && json.Unmarshal([]byte(body), &m) == nil {
			last, _ = m[field].(string)
			if last == want {
				return true
			}
			if last == "failed" {
				break
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	h.t.Logf("seed: %s as %s never reached %s=%s (last %q)", path, p.name, field, want, last)
	return false
}

// peer returns p's second user, created through POST /users and logged in, the
// same one for every call. Its ids are learned as p's tenant data. Probes run
// one at a time (runProbes is sequential), so the check and the creation need
// no common lock.
func (h *harness) peer(p *principal) *principal {
	p.mu.Lock()
	if p.second != nil {
		defer p.mu.Unlock()
		return p.second
	}
	p.mu.Unlock()
	n := randHex(4)
	email := "xt-" + h.run + "-" + p.name + "-p" + n + "@xt.example.com"
	id := h.create(p, "/api/v1/users", jb(map[string]any{
		"email": email, "username": "xt" + n + p.name + "p",
		"full_name": h.canary(p, KindUser), "password": testPassword,
	}))
	if id == "" {
		return nil
	}
	second := &principal{
		name: p.name + "2", email: email, tenantID: p.tenantID, userID: id,
		memo: map[Kind]map[Kind]string{}, ids: map[string]struct{}{},
	}
	h.login(second)
	p.mu.Lock()
	p.second = second
	p.mu.Unlock()
	return second
}

// canaryPNG is a 1x1 PNG that carries text in a tEXt chunk. The image upload
// stores the bytes as sent, so a foreign avatar or logo in A's response is an
// echo of B's canary.
func canaryPNG(text string) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 200, A: 255})
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	raw := buf.Bytes()
	// Signature (8) + IHDR chunk (4 length + 4 type + 13 data + 4 CRC).
	const afterIHDR = 8 + 25
	data := append([]byte("Comment\x00"), text...)
	var chunk bytes.Buffer
	_ = binary.Write(&chunk, binary.BigEndian, uint32(len(data)))
	body := append([]byte("tEXt"), data...)
	chunk.Write(body)
	_ = binary.Write(&chunk, binary.BigEndian, crc32.ChecksumIEEE(body))
	out := append([]byte{}, raw[:afterIHDR]...)
	out = append(out, chunk.Bytes()...)
	return append(out, raw[afterIHDR:]...)
}
