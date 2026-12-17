#!/usr/bin/env node
// Deterministic E2E seed. Idempotent: ensures the admin tenant holds AT LEAST the
// target dataset (12 risks, 2 frameworks, 5 vulnerabilities) + one incident, and
// records IDs for the parameterised routes. Runs standalone (`npm run seed:e2e`)
// and from Playwright global-setup.
//
// It seeds the always-present admin tenant (admin@opendefender.io, created by
// handlers.SeedAdminUser on every boot) rather than a throwaway registration,
// because that admin is a real tenant admin with permissions ["*"] and a resolved
// org — the registration path returns no token and second-member creation has no
// working API path (documented as OR-BUG in docs/UX_AUDIT_2026-07.md).
//
// The analyst/auditor personas are created by POST /users as members of the
// admin's tenant, each carrying its business role on the membership (#590).
// If either cannot be created or cannot sign in, it is recorded as unusable
// with the reason, and the journeys that need it become test.fixme.

import fs from 'node:fs';
import path from 'node:path';
import crypto from 'node:crypto';
import { fileURLToPath } from 'node:url';

const HERE = path.dirname(fileURLToPath(import.meta.url));
const SEED_IDS_FILE = path.resolve(HERE, '../tests/e2e/.seed-ids.json');
const DATASET_FILE = path.resolve(HERE, '../dev/fixtures/e2e-dataset.json');

const API_URL = process.env.E2E_API_URL || process.env.API_URL || 'http://localhost:8080/api/v1';
// No default password (#485): it must match the backend's INITIAL_ADMIN_PASSWORD.
const ADMIN = {
  email: process.env.E2E_ADMIN_EMAIL || 'admin@opendefender.io',
  password: process.env.E2E_ADMIN_PASSWORD || '',
};
if (!ADMIN.password) {
  console.error(
    '[seed] E2E_ADMIN_PASSWORD is not set. Export the INITIAL_ADMIN_PASSWORD the backend was started with.',
  );
  process.exit(1);
}

const dataset = JSON.parse(fs.readFileSync(DATASET_FILE, 'utf8'));

/** A secret recorded by an earlier run, if this database has been seeded before. */
function previouslyRecordedMfaSecret() {
  try {
    return JSON.parse(fs.readFileSync(SEED_IDS_FILE, 'utf8')).adminMfaSecret || '';
  } catch {
    return '';
  }
}

let TOKEN = '';
let ADMIN_LOGIN = null; // full login result, reused by global-setup to avoid a 2nd login
// The seed admin's TOTP secret. Recorded in the seed IDs file so a later run
// against an already-enrolled account can answer the challenge rather than
// failing. Overridable for a pre-provisioned CI account.
let MFA_SECRET = process.env.E2E_ADMIN_MFA_SECRET || previouslyRecordedMfaSecret();
async function api(method, endpoint, body) {
  const res = await fetch(`${API_URL}${endpoint}`, {
    method,
    headers: {
      'Content-Type': 'application/json',
      ...(TOKEN ? { Authorization: `Bearer ${TOKEN}` } : {}),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  let json;
  try {
    json = text ? JSON.parse(text) : null;
  } catch {
    json = text;
  }
  return { status: res.status, ok: res.ok, body: json };
}

/** Tolerant list unwrap — the API is inconsistent (array | {data} | {risks} | …). */
function asArray(body) {
  if (Array.isArray(body)) return body;
  if (!body || typeof body !== 'object') return [];
  for (const k of ['data', 'items', 'risks', 'frameworks', 'vulnerabilities', 'results', 'incidents']) {
    if (Array.isArray(body[k])) return body[k];
  }
  return [];
}
/** Tolerant id extraction from a create response. */
function idOf(body) {
  if (!body || typeof body !== 'object') return undefined;
  if (typeof body.id === 'string') return body.id;
  for (const k of ['data', 'risk', 'framework', 'incident', 'vulnerability']) {
    if (body[k] && typeof body[k].id === 'string') return body[k].id;
  }
  return undefined;
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

/**
 * RFC 6238 TOTP, from Node's own crypto — no dependency for six digits.
 *
 * The seed needs this because MFA is MANDATED for every account (W0-03): a
 * password alone no longer produces a session, so without completing the second
 * factor the seed cannot authenticate and global-setup dies before a single
 * spec runs.
 */
function totp(base32Secret, atSeconds = Date.now() / 1000) {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  let bits = '';
  for (const ch of base32Secret.replace(/=+$/, '').toUpperCase()) {
    const idx = alphabet.indexOf(ch);
    if (idx < 0) continue;
    bits += idx.toString(2).padStart(5, '0');
  }
  const bytes = Buffer.from((bits.match(/.{8}/g) ?? []).map((b) => parseInt(b, 2)));

  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(atSeconds / 30)));

  const hmac = crypto.createHmac('sha1', bytes).update(counter).digest();
  const offset = hmac[hmac.length - 1] & 0x0f;
  const code = (hmac.readUInt32BE(offset) & 0x7fffffff) % 1_000_000;
  return String(code).padStart(6, '0');
}

/**
 * Completes whichever second factor the login demanded, and returns the session.
 *
 * Two shapes come back from /auth/login without a token_pair:
 *
 *   - mfa_enrollment_required — the role mandates MFA and nothing is enrolled.
 *     Enrol (setup + verify); verify itself issues the session.
 *   - mfa_required — an authenticator already exists. Answer the challenge.
 *
 * The MFA secret is written to the seed IDs file so a re-run of the seed against
 * an already-enrolled account can answer the challenge instead of trying to
 * enrol again.
 */
async function completeMfa(loginBody) {
  const mfaToken = loginBody?.mfa_token;
  if (!mfaToken) throw new Error('MFA demanded but no mfa_token was returned');

  const previous = TOKEN;
  TOKEN = mfaToken; // the MFA endpoints accept only this short-lived token
  try {
    if (loginBody.mfa_enrollment_required) {
      const setup = await api('POST', '/auth/mfa/setup', {});
      if (!setup.ok || !setup.body?.secret) {
        throw new Error(`mfa setup failed: ${setup.status} ${JSON.stringify(setup.body)}`);
      }
      MFA_SECRET = setup.body.secret;
      const verify = await api('POST', '/auth/mfa/verify', { code: totp(MFA_SECRET) });
      if (!verify.ok) throw new Error(`mfa verify failed: ${verify.status} ${JSON.stringify(verify.body)}`);
      console.log('[seed] MFA enrolled for the seed admin');
      return verify.body;
    }

    // Already enrolled: we can only answer if a previous seed recorded the
    // secret. Say so plainly rather than failing with a bare 400 — the fix is to
    // reset the account's MFA, which nobody can guess from "invalid code".
    if (!MFA_SECRET) {
      throw new Error(
        'MFA is enrolled for this account but the seed has no stored secret. ' +
          `Delete the mfa_secrets row for ${ADMIN.email}, or set E2E_ADMIN_MFA_SECRET.`,
      );
    }
    const challenge = await api('POST', '/auth/mfa/challenge', { code: totp(MFA_SECRET) });
    if (!challenge.ok) {
      throw new Error(`mfa challenge failed: ${challenge.status} ${JSON.stringify(challenge.body)}`);
    }
    return challenge.body;
  } catch (err) {
    TOKEN = previous;
    throw err;
  }
}

async function login() {
  // The auth endpoint is rate-limited; back off and retry on 429 so a burst of
  // test logins doesn't wedge the seed.
  let res;
  for (let attempt = 1; attempt <= 10; attempt++) {
    res = await api('POST', '/auth/login', { email: ADMIN.email, password: ADMIN.password });
    if (res.ok) break;
    if (res.status === 429) {
      console.warn(`[seed] login rate-limited (429), backing off ${attempt * 6}s (${attempt}/10)`);
      await sleep(attempt * 6000);
      continue;
    }
    break;
  }
  if (!res.ok) throw new Error(`admin login failed: ${res.status} ${JSON.stringify(res.body)}`);

  // A 200 is no longer proof of a session: MFA is mandated, so the password step
  // answers with a short-lived mfa_token and nothing else.
  let session = res.body;
  if (!session?.token_pair?.access_token) {
    session = await completeMfa(res.body);
  }

  TOKEN = session?.token_pair?.access_token;
  ADMIN_LOGIN = session;
  if (!TOKEN) throw new Error('admin login returned no access_token');
  console.log(`[seed] logged in as ${ADMIN.email}`);
}

async function ensureRisks() {
  const list = asArray((await api('GET', '/risks?limit=200')).body);
  const existingTitles = new Set(list.map((r) => r?.title));
  let riskId = list[0]?.id;
  let created = 0;
  for (const r of dataset.risks) {
    if (existingTitles.has(r.title)) continue;
    const res = await api('POST', '/risks', {
      title: r.title,
      description: r.description,
      impact: r.impact,
      probability: r.probability,
      tags: r.tags ?? [],
      frameworks: r.frameworks ?? [],
    });
    if (res.ok) {
      created++;
      riskId = riskId || idOf(res.body);
    } else {
      console.warn(`[seed] risk "${r.title}" -> ${res.status} ${JSON.stringify(res.body)}`);
    }
  }
  // Re-read to capture a stable riskId and the true count.
  const after = asArray((await api('GET', '/risks?limit=200')).body);
  riskId = riskId || after[0]?.id;
  console.log(`[seed] risks: ${after.length} present (+${created} created)`);
  return { riskId, count: after.length };
}

async function ensureFrameworks() {
  let frameworks = asArray((await api('GET', '/compliance/frameworks')).body);
  const catalogs = asArray((await api('GET', '/compliance/catalogs')).body)
    .filter((c) => c && c.available !== false && (c.key || c.id))
    .map((c) => c.key || c.id);

  let created = 0;
  for (const spec of dataset.frameworks) {
    const exists = frameworks.some((f) => f?.name === spec.name);
    if (exists) continue;
    const res = await api('POST', '/compliance/frameworks', {
      name: spec.name,
      version: spec.version || '1.0',
      description: spec.description || '',
    });
    const fid = idOf(res.body);
    if (res.ok && fid) {
      created++;
      // Import exactly the catalogue the fixture names, never a stand-in: a
      // framework called "ISO 27001" holding another text is the defect #1181
      // closed. An empty key leaves the framework empty on purpose; an unknown
      // or unavailable key is reported and the framework stays empty.
      const key = spec.catalog_key;
      if (key && catalogs.includes(key)) {
        const imp = await api('POST', `/compliance/frameworks/${fid}/import-catalog`, { catalog_key: key });
        console.log(`[seed] framework "${spec.name}" import ${key} -> ${imp.status}`);
      } else if (key) {
        console.warn(`[seed] framework "${spec.name}": catalogue "${key}" is not available, nothing imported`);
      }
    } else {
      console.warn(`[seed] framework "${spec.name}" -> ${res.status} ${JSON.stringify(res.body)}`);
    }
  }
  frameworks = asArray((await api('GET', '/compliance/frameworks')).body);
  // The framework the routes open is the first one the fixture gives a
  // catalogue, so the detail page has controls. The list is ordered by name,
  // and the empty baseline sorts first.
  const primary = dataset.frameworks.find((spec) => spec.catalog_key)?.name;
  const frameworkId = frameworks.find((f) => f?.name === primary)?.id ?? frameworks[0]?.id;
  console.log(`[seed] frameworks: ${frameworks.length} present (+${created} created)`);
  return { frameworkId, count: frameworks.length };
}

async function ensureVulnerabilities() {
  const before = asArray((await api('GET', '/vulnerabilities?limit=200')).body);
  const existing = new Set(before.map((v) => v?.cve_id || v?.title));
  const toIngest = dataset.vulnerabilities.filter((v) => !existing.has(v.cve) && !existing.has(v.title));
  if (toIngest.length) {
    const res = await api('POST', '/vulnerabilities/ingest', {
      source: 'manual',
      findings: toIngest.map((v) => ({
        title: v.title,
        description: v.description,
        cve: v.cve,
        cvss: v.cvss,
        severity: v.severity,
        kev: v.kev ?? false,
        exploit_available: v.exploit_available ?? false,
        host: v.host,
      })),
    });
    console.log(`[seed] vuln ingest ${toIngest.length} findings -> ${res.status}`);
  }
  const after = asArray((await api('GET', '/vulnerabilities?limit=200')).body);
  console.log(`[seed] vulnerabilities: ${after.length} present`);
  return { count: after.length };
}

async function ensureIncident() {
  const list = asArray((await api('GET', '/incidents')).body);
  let incidentId = list[0]?.id;
  if (!incidentId && dataset.incident) {
    const res = await api('POST', '/incidents', dataset.incident);
    incidentId = idOf(res.body);
    console.log(`[seed] incident create -> ${res.status}`);
  }
  return { incidentId };
}

// One asset per criticality, so the topology's criticality filter has something
// to filter (#591). Idempotent by name.
async function ensureAssets() {
  const before = asArray((await api('GET', '/assets')).body);
  const existing = new Set(before.map((a) => a?.name));
  let created = 0;
  for (const a of dataset.assets ?? []) {
    if (existing.has(a.name)) continue;
    const res = await api('POST', '/assets', a);
    if (res.ok) created++;
    else console.warn(`[seed] asset "${a.name}" -> ${res.status} ${JSON.stringify(res.body)}`);
  }
  const after = asArray((await api('GET', '/assets')).body);
  console.log(`[seed] assets: ${after.length} present (+${created} created)`);
  return { count: after.length };
}

// One mitigation plan, so the mitigations board renders its views instead of
// its empty state (#591). It hangs off a dedicated dataset risk that no spec
// asserts on, never off riskId. Idempotent by title.
async function ensureMitigation() {
  const spec = dataset.mitigation;
  if (!spec) return { mitigationId: undefined };
  const list = asArray((await api('GET', '/mitigations')).body);
  const found = list.find((m) => m?.title === spec.title);
  if (found) return { mitigationId: found.id };
  const risk = asArray((await api('GET', '/risks?limit=200')).body).find((r) => r?.title === spec.risk_title);
  // Fail here, not later in a spec as a vague "not visible": the board's views
  // only render when a plan exists.
  if (!risk) throw new Error(`[seed] mitigation: risk "${spec.risk_title}" not found`);
  const res = await api('POST', `/risks/${risk.id}/mitigations`, { title: spec.title });
  if (!res.ok) throw new Error(`[seed] mitigation create -> ${res.status} ${JSON.stringify(res.body)}`);
  console.log(`[seed] mitigation create -> ${res.status}`);
  return { mitigationId: idOf(res.body) };
}

// Provision analyst + auditor as business-role members of the tenant. Recorded
// honestly whether it works or not, with the server's own error when it refuses.
async function tryPersonas() {
  const personas = {
    admin: { usable: true, email: ADMIN.email },
    analyst: { usable: false, reason: 'not attempted' },
    auditor: { usable: false, reason: 'not attempted' },
  };
  for (const [key, spec] of Object.entries(dataset.personas || {})) {
    const created = await api('POST', '/users', {
      email: spec.email,
      username: spec.username,
      full_name: spec.full_name,
      password: spec.password,
      role: 'user',
      business_role: spec.business_role,
      department: 'E2E',
    });
    if (!created.ok && created.status !== 409) {
      const cause = created.body?.error ? ` ${created.body.error}` : '';
      personas[key] = { usable: false, reason: `POST /users -> ${created.status}${cause}`, email: spec.email };
      continue;
    }
    // Can this user actually authenticate into a tenant?
    const loginRes = await api('POST', '/auth/login', { email: spec.email, password: spec.password });
    if (!loginRes.ok || !loginRes.body?.token_pair?.access_token) {
      personas[key] = {
        usable: false,
        reason: `created but cannot log in (${loginRes.status}) — no tenant membership resolved`,
        email: spec.email,
      };
      continue;
    }
    personas[key] = { usable: true, email: spec.email };
  }
  return personas;
}

async function main() {
  console.log(`[seed] API_URL=${API_URL}`);
  await login();
  const risks = await ensureRisks();
  const frameworks = await ensureFrameworks();
  const vulns = await ensureVulnerabilities();
  const incident = await ensureIncident();
  const assets = await ensureAssets();
  const mitigation = await ensureMitigation();
  const personas = await tryPersonas();

  const out = {
    generatedAt: new Date().toISOString(),
    frameworkId: frameworks.frameworkId,
    riskId: risks.riskId,
    incidentId: incident.incidentId,
    mitigationId: mitigation.mitigationId,
    personas,
    counts: {
      risks: risks.count,
      frameworks: frameworks.count,
      vulnerabilities: vulns.count,
      assets: assets.count,
    },
    // Reused by global-setup to build the admin storageState WITHOUT a 2nd login
    // (keeps the rate-limited auth endpoint from wedging repeat runs).
    adminLogin: ADMIN_LOGIN,
    // The TOTP secret this run enrolled (or reused). A second run finds the
    // account already enrolled and answers the challenge with it instead of
    // failing; without this, seeding twice against the same database is a dead
    // end that reads as "invalid code".
    adminMfaSecret: MFA_SECRET || undefined,
  };
  fs.mkdirSync(path.dirname(SEED_IDS_FILE), { recursive: true });
  fs.writeFileSync(SEED_IDS_FILE, JSON.stringify(out, null, 2));
  console.log(`[seed] wrote ${SEED_IDS_FILE}`);
  console.log(`[seed] personas: ${Object.entries(personas).map(([k, v]) => `${k}=${v.usable}`).join(' ')}`);
}

main().catch((err) => {
  console.error('[seed] FAILED:', err.message);
  process.exit(1);
});
