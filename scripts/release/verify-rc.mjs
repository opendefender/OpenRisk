#!/usr/bin/env node
// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// Release candidate verifier (#1613, #233). For one exact commit, says whether every
// required release gate passed, and if not, which gates are missing and which are
// excused, until when and by whom.
//
//   node scripts/release/verify-rc.mjs <40-hex sha>
//     --repo <owner/name>   repository to query (default opendefender/OpenRisk)
//     --root <dir>          checkout holding release/ and .github/workflows/ (tests)
//     --today <YYYY-MM-DD>  the date exceptions are judged against (default: today, UTC)
//
// Exit 0 when every required gate is PASS or EXCUSED, 1 when one is FAIL, 2 on a
// usage or API error. Run by the owner or in a /work session; no workflow runs it
// and it blocks nothing on its own (D-101).
//
// A gate is one family of release/gates.yaml with `required: true`, plus the
// `staging-verified` commit status of D-100. A family PASSES when every
// non-advisory workflow job it lists has a successful job on this commit. Jobs are
// read from the Actions API (runs of that workflow file whose head_sha is the
// commit, then their latest attempt's jobs), because a check run alone does not
// say which workflow file it came from. For each listed job, the most recent run in
// which it ran decides; a run in which it was skipped does not count. Anything other
// than `success` (failure, cancelled, in progress, skipped, absent) does not pass.
// A family that lists no workflow job, or only advisory or by-hand checks, has
// nothing to read and FAILS unless excused.
//
// An exception is a file release/exceptions/<gate>-<YYYY-MM-DD>.md, the date being
// the day it was filed, holding these lines:
//
//   gate: e2e
//   reason: why shipping with this gate unmet is accepted
//   approver: @github-login
//   expires: YYYY-MM-DD       at most 14 days after the filing date, valid through that day (UTC)
//   follow-up: #<issue>
//
// A gate that is not green is EXCUSED by a well-formed exception that has not
// expired. An expired or malformed exception excuses nothing, and the gate FAILS.
//
// No dependency: `gh api` does the HTTP and the manifest parser is the one
// check-gates-manifest.mjs uses.

import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { MANIFEST, parseYaml } from './check-gates-manifest.mjs';

export const EXCEPTIONS_DIR = 'release/exceptions';
export const STAGING_GATE = 'staging-verified';
export const MAX_EXCEPTION_DAYS = 14;
const DEFAULT_REPO = 'opendefender/OpenRisk';
const PER_PAGE = 100;

// ---------------------------------------------------------------------------
// Dates. Calendar dates only, compared as UTC days.

const DATE_RE = /^(\d{4})-(\d{2})-(\d{2})$/;

export function parseDate(s) {
  const m = typeof s === 'string' ? DATE_RE.exec(s) : null;
  if (!m) return null;
  const t = Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  // Refuse dates that roll over (2026-02-30).
  return new Date(t).toISOString().slice(0, 10) === s ? t / 86400000 : null;
}

// ---------------------------------------------------------------------------
// Exceptions.

const EXCEPTION_FIELDS = ['gate', 'reason', 'approver', 'expires', 'follow-up'];
const FILE_RE = /^([a-z0-9-]+)-(\d{4}-\d{2}-\d{2})\.md$/;

// Returns { file, gate, approver, expires, followUp, reason, problems: [] }. Every
// problem makes the exception unusable; `expired` is a problem too.
export function parseException(file, text, today) {
  const problems = [];
  const out = { file, gate: null, reason: null, approver: null, expires: null, followUp: null, problems };
  const name = FILE_RE.exec(file);
  if (!name) {
    problems.push('file name is not <gate>-<YYYY-MM-DD>.md');
    return out;
  }
  const fields = {};
  for (const line of text.split('\n')) {
    const m = /^([a-z-]+):\s*(.*?)\s*$/.exec(line);
    if (!m || !EXCEPTION_FIELDS.includes(m[1])) continue;
    if (Object.hasOwn(fields, m[1])) problems.push(`"${m[1]}" is given twice`);
    else fields[m[1]] = m[2];
  }
  for (const k of EXCEPTION_FIELDS) if (!fields[k]) problems.push(`"${k}" is missing`);

  out.gate = fields.gate || null;
  out.reason = fields.reason || null;
  out.approver = fields.approver || null;
  out.expires = fields.expires || null;
  out.followUp = fields['follow-up'] || null;

  if (out.gate && out.gate !== name[1]) problems.push(`"gate: ${out.gate}" does not match the file name`);
  if (out.approver && !/^@[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$/.test(out.approver)) problems.push('"approver" must be a GitHub login, @name');
  if (out.followUp && !/^#\d+$/.test(out.followUp)) problems.push('"follow-up" must be an issue, #<number>');

  const filed = parseDate(name[2]);
  const now = parseDate(today);
  if (filed === null) problems.push(`filing date ${name[2]} is not a calendar date`);
  else if (filed > now) problems.push(`filing date ${name[2]} is in the future`);
  if (out.expires) {
    const exp = parseDate(out.expires);
    if (exp === null) problems.push(`"expires: ${out.expires}" is not a YYYY-MM-DD date`);
    else if (filed !== null) {
      if (exp < filed) problems.push('expires before it was filed');
      else if (exp - filed > MAX_EXCEPTION_DAYS) problems.push(`expires ${exp - filed} days after filing; the maximum is ${MAX_EXCEPTION_DAYS}`);
      else if (exp < now) problems.push(`expired on ${out.expires}`);
    }
  }
  return out;
}

export function readExceptions(root, today) {
  const dir = join(root, EXCEPTIONS_DIR);
  if (!existsSync(dir)) return [];
  return readdirSync(dir)
    .filter((f) => f.endsWith('.md') && f !== 'README.md')
    .sort()
    .map((f) => parseException(f, readFileSync(join(dir, f), 'utf8'), today));
}

// ---------------------------------------------------------------------------
// Workflows: the display name GitHub gives a job's check run.

export function jobDisplayName(workflowText, job) {
  const lines = workflowText.split('\n')
    .map((raw) => raw.replace(/\s+$/, ''))
    .filter((l) => l.trim() !== '' && !l.trimStart().startsWith('#'))
    .map((l) => ({ indent: l.length - l.trimStart().length, text: l.trimStart() }));
  const start = lines.findIndex((l) => l.indent === 0 && /^["']?jobs["']?:/.test(l.text));
  if (start < 0) return null;
  const jobIndent = start + 1 < lines.length ? lines[start + 1].indent : 0;
  const escaped = job.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const at = lines.findIndex((l, i) => i > start && l.indent === jobIndent && new RegExp(`^["']?${escaped}["']?:`).test(l.text));
  if (at < 0) return null;
  const keyIndent = at + 1 < lines.length ? lines[at + 1].indent : null;
  for (let i = at + 1; i < lines.length && lines[i].indent > jobIndent; i++) {
    const m = /^name:\s*(.*)$/.exec(lines[i].text);
    if (lines[i].indent === keyIndent && m) return unquote(m[1].replace(/\s+#.*$/, '').trim());
  }
  return job;
}

function unquote(s) {
  if (s.length >= 2 && (s[0] === '"' || s[0] === "'") && s.at(-1) === s[0]) return s.slice(1, -1);
  return s;
}

// A job's check run is its display name; GitHub appends " (<matrix values>)" for a
// matrix and " / <job>" for a reusable workflow. An expression in the name matches
// any text there.
export function nameMatcher(display) {
  const pattern = display
    .split(/\$\{\{.*?\}\}/)
    .map((part) => part.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
    .join('.+');
  const re = new RegExp(`^${pattern}(?: \\(.+\\)| / .+)?$`);
  return (name) => re.test(name);
}

// ---------------------------------------------------------------------------
// The API, through an injected client: gh(path) -> parsed JSON.

export function realGh(path) {
  const out = execFileSync('gh', ['api', '-H', 'Accept: application/vnd.github+json', path], {
    encoding: 'utf8', maxBuffer: 64 * 1024 * 1024, stdio: ['ignore', 'pipe', 'pipe'],
  });
  return JSON.parse(out);
}

function paged(gh, path, key) {
  const items = [];
  for (let page = 1; ; page++) {
    const sep = path.includes('?') ? '&' : '?';
    const body = gh(`${path}${sep}per_page=${PER_PAGE}&page=${page}`);
    const batch = body[key];
    if (!Array.isArray(batch)) throw new Error(`${path}: the response has no "${key}" list`);
    items.push(...batch);
    const total = typeof body.total_count === 'number' ? body.total_count : null;
    if (batch.length < PER_PAGE || (total !== null && items.length >= total)) return { body, items };
  }
}

// Latest-attempt jobs of every run of one workflow file on one commit, newest run first.
function workflowJobs(gh, repo, sha, workflowFile, cache) {
  if (cache.has(workflowFile)) return cache.get(workflowFile);
  const file = workflowFile.replace(/^\.github\/workflows\//, '');
  const { items: runs } = paged(gh, `repos/${repo}/actions/workflows/${encodeURIComponent(file)}/runs?head_sha=${sha}`, 'workflow_runs');
  const result = runs
    .filter((r) => r.head_sha === sha && r.path === workflowFile)
    .sort((a, b) => (a.created_at < b.created_at ? 1 : a.created_at > b.created_at ? -1 : b.id - a.id))
    .map((r) => ({
      run: r,
      jobs: paged(gh, `repos/${repo}/actions/runs/${r.id}/jobs?filter=latest`, 'jobs').items,
    }));
  cache.set(workflowFile, result);
  return result;
}

// The verdict of one listed check: { ok, text }.
function judgeCheck(check, runs, workflowText) {
  const label = `${check.workflow.replace(/^\.github\/workflows\//, '')}#${check.job}`;
  const display = workflowText === null ? null : jobDisplayName(workflowText, check.job);
  if (display === null) return { ok: false, text: `${label}: job not found in the local workflow file` };
  const matches = nameMatcher(display);
  let skipped = false;
  for (const { run, jobs } of runs) {
    const mine = jobs.filter((j) => matches(j.name));
    if (mine.length === 0) continue;
    if (mine.every((j) => j.conclusion === 'skipped')) { skipped = true; continue; }
    const bad = mine.filter((j) => !(j.status === 'completed' && j.conclusion === 'success'));
    if (bad.length === 0) return { ok: true, text: `${label}: success (run ${run.id})` };
    const why = bad.map((j) => (j.status === 'completed' ? j.conclusion : j.status)).join(', ');
    return { ok: false, text: `${label}: ${why} (run ${run.id})` };
  }
  return { ok: false, text: `${label}: ${skipped ? 'skipped' : 'no run on this commit'}` };
}

// ---------------------------------------------------------------------------

// Returns { gates: [{ id, name, result: PASS|EXCUSED|FAIL, details: [] }], warnings: [], code }.
export function verify({ sha, repo, manifest, readWorkflow, exceptions, gh }) {
  const cache = new Map();
  const gates = [];
  for (const f of manifest.families.filter((x) => x.required === true)) {
    const checks = (f.checks || []).filter((c) => c.command === undefined && c.advisory !== true);
    if (checks.length === 0) {
      gates.push({ id: f.id, name: f.name, green: false, details: ['no workflow job to read (missing, by hand or advisory only)'] });
      continue;
    }
    const verdicts = checks.map((c) => judgeCheck(c, workflowJobs(gh, repo, sha, c.workflow, cache), readWorkflow(c.workflow)));
    gates.push({ id: f.id, name: f.name, green: verdicts.every((v) => v.ok), details: verdicts.map((v) => v.text) });
  }

  const { items: statuses } = paged(gh, `repos/${repo}/commits/${sha}/status`, 'statuses');
  const staging = statuses.find((s) => s.context === STAGING_GATE);
  gates.push({
    id: STAGING_GATE,
    name: 'Local proof on the staging stack (D-100)',
    green: Boolean(staging && staging.state === 'success'),
    details: [staging ? `commit status ${STAGING_GATE}: ${staging.state}${staging.description ? ` — ${staging.description}` : ''}` : `no ${STAGING_GATE} commit status on this commit`],
  });

  const ids = new Set(gates.map((g) => g.id));
  const warnings = exceptions
    .filter((e) => !ids.has(e.gate ?? FILE_RE.exec(e.file)?.[1]))
    .map((e) => `${EXCEPTIONS_DIR}/${e.file}: names no required gate; it excuses nothing`);

  for (const g of gates) {
    if (g.green) { g.result = 'PASS'; continue; }
    const mine = exceptions.filter((e) => (e.gate ?? FILE_RE.exec(e.file)?.[1]) === g.id);
    const valid = mine.filter((e) => e.problems.length === 0).sort((a, b) => (a.expires < b.expires ? 1 : -1));
    if (valid.length > 0) {
      const e = valid[0];
      g.result = 'EXCUSED';
      g.details.push(`excused by ${e.approver} until ${e.expires} (follow-up ${e.followUp}): ${e.reason} [${EXCEPTIONS_DIR}/${e.file}]`);
    } else {
      g.result = 'FAIL';
    }
    for (const e of mine.filter((x) => x.problems.length > 0)) g.details.push(`${EXCEPTIONS_DIR}/${e.file} excuses nothing: ${e.problems.join('; ')}`);
  }
  return { gates, warnings, code: gates.some((g) => g.result === 'FAIL') ? 1 : 0 };
}

export function render({ sha, repo, gates, warnings, code }) {
  const out = [`Release candidate ${sha} (${repo})`, ''];
  const w = Math.max(...gates.map((g) => g.id.length));
  for (const g of gates) {
    out.push(`${g.result.padEnd(7)}  ${g.id.padEnd(w)}  ${g.name}`);
    for (const d of g.details) out.push(`${' '.repeat(9 + w + 2)}${d}`);
  }
  if (warnings.length) out.push('', ...warnings.map((x) => `warning: ${x}`));
  const n = (r) => gates.filter((g) => g.result === r).length;
  out.push('', `${n('PASS')} PASS · ${n('EXCUSED')} EXCUSED · ${n('FAIL')} FAIL of ${gates.length} required gates`);
  out.push(code === 0 ? 'VERDICT: every required gate passed or is excused' : `VERDICT: FAIL — ${gates.filter((g) => g.result === 'FAIL').map((g) => g.id).join(', ')}`);
  return out;
}

export function main(argv, defaultRoot, { gh = realGh, now = new Date() } = {}) {
  const flag = (name) => {
    const i = argv.indexOf(name);
    return i >= 0 ? argv[i + 1] : undefined;
  };
  const sha = argv.find((a, i) => !a.startsWith('--') && (i === 0 || !argv[i - 1].startsWith('--')));
  const repo = flag('--repo') ?? DEFAULT_REPO;
  const root = flag('--root') ? resolve(flag('--root')) : defaultRoot;
  const today = flag('--today') ?? now.toISOString().slice(0, 10);

  if (!sha || !/^[0-9a-f]{40}$/.test(sha)) return { code: 2, out: ['usage: verify-rc.mjs <full 40-hex commit sha> [--repo owner/name] [--root dir] [--today YYYY-MM-DD]'] };
  if (!/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(repo)) return { code: 2, out: [`--repo "${repo}" is not owner/name`] };
  if (parseDate(today) === null) return { code: 2, out: [`--today "${today}" is not a YYYY-MM-DD date`] };

  const manifestPath = join(root, MANIFEST);
  if (!existsSync(manifestPath)) return { code: 2, out: [`${MANIFEST} not found under ${root}`] };
  let manifest;
  try {
    manifest = parseYaml(readFileSync(manifestPath, 'utf8'));
  } catch (e) {
    return { code: 2, out: [`${MANIFEST}: ${e.message}`] };
  }
  if (!manifest || !Array.isArray(manifest.families)) return { code: 2, out: [`${MANIFEST}: no "families" list; run check-gates-manifest.mjs`] };

  const readWorkflow = (file) => {
    const p = join(root, file);
    return existsSync(p) ? readFileSync(p, 'utf8') : null;
  };
  let result;
  try {
    result = verify({ sha, repo, manifest, readWorkflow, exceptions: readExceptions(root, today), gh });
  } catch (e) {
    return { code: 2, out: [`GitHub API error: ${String(e.stderr || e.message).trim()}`] };
  }
  return { code: result.code, out: render({ sha, repo, ...result }) };
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..', '..');
  const { code, out } = main(process.argv.slice(2), repoRoot);
  (code === 0 ? console.log : console.error)(out.join('\n'));
  process.exit(code);
}
