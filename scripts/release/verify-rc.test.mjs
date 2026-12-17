// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// Tests for verify-rc.mjs (#1613). The `gh` client is stubbed with responses
// recorded from the real API (testdata/verify-rc/, see its README): b54cdd92 is a
// develop commit whose merge-queue run was green, dd54989f a merge-queue commit
// whose Frontend Design Tokens job failed. A stub asked for a path it was not
// recorded with throws, so a changed query cannot silently read nothing.

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { cpSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { execFileSync } from 'node:child_process';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { main, parseDate, parseException, jobDisplayName, nameMatcher } from './verify-rc.mjs';

const here = dirname(fileURLToPath(import.meta.url));
const repoRoot = join(here, '..', '..');
const GREEN = 'b54cdd9295d9a3b10e00d5b1cd2eb667fcdaafa7';
const RED = 'dd54989fd8445ea600341e88a34bee244b038001';
const REPO = 'opendefender/OpenRisk';
const TODAY = '2026-12-10';

const recorded = (sha) => JSON.parse(readFileSync(join(here, 'testdata', 'verify-rc', `${sha.slice(0, 8)}.json`), 'utf8'));
const statusPath = (sha) => `repos/${REPO}/commits/${sha}/statuses?per_page=100&page=1`;

function stub(responses) {
  const calls = [];
  const gh = (path) => {
    calls.push(path);
    if (!Object.hasOwn(responses, path)) throw new Error(`stub: no recorded response for ${path}`);
    return structuredClone(responses[path]);
  };
  return { gh, calls };
}

// The recorded statuses of the commit (an empty list), with a staging-verified
// status added in the shape GitHub returns (no real one exists yet, see the README).
function withStaging(responses, sha, state, extra = {}) {
  const r = structuredClone(responses);
  r[statusPath(sha)].unshift({
    url: `https://api.github.com/repos/${REPO}/statuses/${sha}`,
    id: 1, node_id: 'SC_test', state, description: 'e2e 214/214, smoke ok, image sha256:abc',
    target_url: null, context: 'staging-verified',
    created_at: '2026-12-10T08:00:00Z', updated_at: '2026-12-10T08:00:00Z',
    creator: { login: 'staging-deployer', id: 7, type: 'User' },
    ...extra,
  });
  return r;
}

const FAMILIES = {
  unit: `  - id: unit
    name: Unit tests
    required: true
    status: enforced
    issue: null
    checks:
      - workflow: .github/workflows/ci.yml
        job: backend-unit-tests
      - workflow: .github/workflows/ci.yml
        job: frontend-unit-tests
`,
  'multi-tenant': `  - id: multi-tenant
    name: Multi-tenant isolation
    required: true
    status: enforced
    issue: null
    checks:
      - workflow: .github/workflows/ci.yml
        job: cross-tenant-suite
      - workflow: .github/workflows/security.yml
        job: tenant-isolation
`,
  smoke: `  - id: smoke
    name: Smoke tests
    required: true
    status: partial
    issue: "#1255"
    checks:
      - workflow: .github/workflows/selfhost-install.yml
        job: clean-vm-install
      - workflow: .github/workflows/helm-kind.yml
        job: install
`,
  accessibility: `  - id: accessibility
    name: Accessibility
    required: true
    status: partial
    issue: "#232"
    checks:
      - workflow: .github/workflows/ci.yml
        job: frontend-design-system
`,
  e2e: `  - id: e2e
    name: End-to-end tests
    required: true
    status: partial
    issue: "#664"
    checks:
      - workflow: .github/workflows/e2e.yml
        job: e2e
      - workflow: .github/workflows/e2e.yml
        job: e2e-crossbrowser
`,
};

// A git checkout whose one commit holds the real workflows, a manifest of the
// given families, and the given exception files. The verifier reads that commit.
const git = (root, ...args) => execFileSync('git', ['-C', root, '-c', 'user.name=test', '-c', 'user.email=test@example.invalid', '-c', 'commit.gpgsign=false', ...args], { stdio: 'pipe' });

function checkout(families, exceptions = {}, manifest = null) {
  const root = mkdtempSync(join(tmpdir(), 'verify-rc-'));
  cpSync(join(repoRoot, '.github', 'workflows'), join(root, '.github', 'workflows'), { recursive: true });
  mkdirSync(join(root, 'release', 'exceptions'), { recursive: true });
  writeFileSync(join(root, 'release', 'gates.yaml'), manifest ?? `version: 1\nfamilies:\n${families.map((f) => FAMILIES[f]).join('\n')}`);
  for (const [file, text] of Object.entries(exceptions)) writeFileSync(join(root, 'release', 'exceptions', file), text);
  git(root, 'init', '-q');
  git(root, 'add', '.');
  git(root, 'commit', '-q', '-m', 'policy');
  return root;
}

function run(sha, responses, families, exceptions, today = TODAY) {
  const root = checkout(families, exceptions);
  try {
    const { gh } = stub(responses);
    const r = main([sha, '--root', root, '--today', today], root, { gh });
    return { ...r, text: r.out.join('\n') };
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

const line = (text, gate) => text.split('\n').find((l) => new RegExp(`^\\S+\\s+${gate}\\s`).test(l)) ?? '';

const exception = (fields) => Object.entries(fields).map(([k, v]) => `${k}: ${v}`).join('\n') + '\n';
const SMOKE_OK = { gate: 'smoke', reason: 'the deployed-stack smoke suite is not built yet', approver: '@opendefender-owner', expires: '2026-12-20', 'follow-up': '#1255' };

// --- AC 1 -----------------------------------------------------------------------

test('AC1: every required gate green on the recorded green commit -> PASS each, exit 0', () => {
  const r = run(GREEN, withStaging(recorded(GREEN), GREEN, 'success'), ['unit', 'multi-tenant']);
  assert.equal(r.code, 0, r.text);
  assert.match(line(r.text, 'unit'), /^PASS/);
  assert.match(line(r.text, 'multi-tenant'), /^PASS/);
  assert.match(line(r.text, 'staging-verified'), /^PASS/);
  assert.match(r.text, /ci\.yml#backend-unit-tests: success \(run 48378409586, merge_group\)/);
  assert.match(r.text, /commit status staging-verified: success, set by @staging-deployer at 2026-12-10T08:00:00Z/);
  assert.match(r.text, /^Policy read from HEAD = [0-9a-f]{40} /m);
  assert.match(r.text, /^Exceptions judged on 2026-12-10 \(set by --today, not the real date\)$/m);
  assert.match(r.text, /VERDICT: every required gate passed or is excused/);
});

// --- AC 2 -----------------------------------------------------------------------

test('AC2: a gate with no run and no exception -> exit non-zero, and the gate is named', () => {
  const r = run(GREEN, withStaging(recorded(GREEN), GREEN, 'success'), ['unit', 'smoke']);
  assert.equal(r.code, 1);
  assert.match(line(r.text, 'smoke'), /^FAIL/);
  assert.match(r.text, /selfhost-install\.yml#clean-vm-install: no run on this commit/);
  assert.match(r.text, /VERDICT: FAIL — smoke$/m);
});

test('AC2: the staging-verified status of D-100 is a required gate; absent -> FAIL', () => {
  const r = run(GREEN, recorded(GREEN), ['unit']);
  assert.equal(r.code, 1);
  assert.match(line(r.text, 'staging-verified'), /^FAIL/);
  assert.match(r.text, /no staging-verified commit status on this commit/);
});

test('a staging-verified status that is not success -> FAIL with its state', () => {
  const r = run(GREEN, withStaging(recorded(GREEN), GREEN, 'failure'), ['unit']);
  assert.equal(r.code, 1);
  assert.match(r.text, /commit status staging-verified: failure/);
});

test('the recorded red commit: a failed job fails its gate, the green ones still pass', () => {
  const r = run(RED, withStaging(recorded(RED), RED, 'success'), ['unit', 'accessibility']);
  assert.equal(r.code, 1);
  assert.match(line(r.text, 'unit'), /^PASS/);
  assert.match(line(r.text, 'accessibility'), /^FAIL/);
  assert.match(r.text, /ci\.yml#frontend-design-system: failure \(run 48378206851, merge_group\)/);
});

test('a skipped job does not pass its gate (the nightly cross-browser run on a merge-queue commit)', () => {
  const r = run(GREEN, withStaging(recorded(GREEN), GREEN, 'success'), ['e2e']);
  assert.equal(r.code, 1);
  assert.match(r.text, /e2e\.yml#e2e: success/);
  assert.match(r.text, /e2e\.yml#e2e-crossbrowser: skipped/);
});

// --- AC 3 -----------------------------------------------------------------------

test('AC3: a complete exception with a future expiry -> EXCUSED with approver and expiry, exit 0', () => {
  const r = run(GREEN, withStaging(recorded(GREEN), GREEN, 'success'), ['unit', 'smoke'], { 'smoke-2026-12-08.md': `# Exception\n\n${exception(SMOKE_OK)}` });
  assert.equal(r.code, 0, r.text);
  assert.match(line(r.text, 'smoke'), /^EXCUSED/);
  assert.match(r.text, /excused by @opendefender-owner until 2026-12-20 \(follow-up #1255\): .* \[release\/exceptions\/smoke-2026-12-08\.md, added in [0-9a-f]{7,}\]/);
});

test('an exception is valid through its expiry day, and an exception for a green gate changes nothing', () => {
  const r = run(GREEN, withStaging(recorded(GREEN), GREEN, 'success'), ['unit', 'smoke'], {
    'smoke-2026-12-08.md': exception(SMOKE_OK),
    'unit-2026-12-08.md': exception({ ...SMOKE_OK, gate: 'unit' }),
  }, '2026-12-20');
  assert.equal(r.code, 0, r.text);
  assert.match(line(r.text, 'unit'), /^PASS/);
  assert.match(line(r.text, 'smoke'), /^EXCUSED/);
});

// --- AC 4 -----------------------------------------------------------------------

test('AC4: an expired exception -> FAIL', () => {
  const r = run(GREEN, withStaging(recorded(GREEN), GREEN, 'success'), ['smoke'], { 'smoke-2026-12-08.md': exception(SMOKE_OK) }, '2026-12-21');
  assert.equal(r.code, 1);
  assert.match(line(r.text, 'smoke'), /^FAIL/);
  assert.match(r.text, /smoke-2026-12-08\.md excuses nothing: expired on 2026-12-20/);
});

for (const missing of ['approver', 'expires', 'reason', 'follow-up', 'gate']) {
  test(`AC4: an exception without "${missing}" -> FAIL`, () => {
    const fields = { ...SMOKE_OK };
    delete fields[missing];
    const r = run(GREEN, withStaging(recorded(GREEN), GREEN, 'success'), ['smoke'], { 'smoke-2026-12-08.md': exception(fields) });
    assert.equal(r.code, 1);
    assert.match(line(r.text, 'smoke'), /^FAIL/);
    assert.match(r.text, new RegExp(`"${missing}" is missing`));
  });
}

// --- AC 5 -----------------------------------------------------------------------

test('AC5: an expiry more than 14 days after filing is malformed -> FAIL; exactly 14 is accepted', () => {
  const over = run(GREEN, withStaging(recorded(GREEN), GREEN, 'success'), ['smoke'], { 'smoke-2026-12-08.md': exception({ ...SMOKE_OK, expires: '2026-12-23' }) });
  assert.equal(over.code, 1);
  assert.match(over.text, /expires 15 days after filing; the maximum is 14/);
  const max = run(GREEN, withStaging(recorded(GREEN), GREEN, 'success'), ['smoke'], { 'smoke-2026-12-08.md': exception({ ...SMOKE_OK, expires: '2026-12-22' }) });
  assert.equal(max.code, 0, max.text);
});

test('a malformed exception is still listed when a valid one excuses the same gate', () => {
  const r = run(GREEN, withStaging(recorded(GREEN), GREEN, 'success'), ['smoke'], {
    'smoke-2026-12-08.md': exception(SMOKE_OK),
    'smoke-2026-12-09.md': exception({ ...SMOKE_OK, expires: '2026-12-30' }),
  });
  assert.equal(r.code, 0, r.text);
  assert.match(line(r.text, 'smoke'), /^EXCUSED/);
  assert.match(r.text, /smoke-2026-12-09\.md excuses nothing: expires 21 days after filing/);
});

test('a filing date in the future cannot stretch the 14 days', () => {
  const p = parseException('smoke-2027-01-01.md', exception({ ...SMOKE_OK, expires: '2027-01-14' }), TODAY);
  assert.deepEqual(p.problems, ['filing date 2027-01-01 is in the future']);
});

test('exception fields are checked: gate matches the file, approver is a login, follow-up an issue, dates are real', () => {
  const p = parseException('smoke-2026-12-08.md', exception({ ...SMOKE_OK, gate: 'unit', approver: 'the owner', 'follow-up': '1255', expires: '2026-02-30' }), TODAY);
  assert.deepEqual(p.problems, [
    '"gate: unit" does not match the file name',
    '"approver" must be a GitHub login, @name',
    '"follow-up" must be an issue, #<number>',
    '"expires: 2026-02-30" is not a YYYY-MM-DD date',
  ]);
  assert.deepEqual(parseException('smoke.md', '', TODAY).problems, ['file name is not <gate>-<YYYY-MM-DD>.md']);
  assert.match(parseException('smoke-2026-12-08.md', exception(SMOKE_OK) + 'approver: @someone-else\n', TODAY).problems.join(), /"approver" is given twice/);
});

test('an exception naming no required gate excuses nothing and is reported', () => {
  const r = run(GREEN, withStaging(recorded(GREEN), GREEN, 'success'), ['unit'], { 'smoek-2026-12-08.md': exception({ ...SMOKE_OK, gate: 'smoek' }) });
  assert.equal(r.code, 0);
  assert.match(r.text, /warning: release\/exceptions\/smoek-2026-12-08\.md: names no required gate/);
});

// --- Reading the API ----------------------------------------------------------------

// devsecops #1613 F1: a later run on the same head (a pull request built on it, a
// re-push) must not hide a red run of the commit.
test('every run in which a job ran must be green; a newer green run does not hide an older red one', () => {
  const base = withStaging(recorded(RED), RED, 'success');
  const runsPath = Object.keys(base).find((k) => k.includes('/workflows/ci.yml/runs'));
  const jobsPath = Object.keys(base).find((k) => k.includes('/runs/48378206851/jobs'));
  const r = structuredClone(base);
  const newer = { ...r[runsPath].workflow_runs[0], id: 48378409999, event: 'pull_request', created_at: '2026-12-09T19:30:00Z' };
  r[runsPath].workflow_runs.unshift(newer);
  r[runsPath].total_count = 2;
  const newerJobs = structuredClone(r[jobsPath]);
  for (const j of newerJobs.jobs) { j.run_id = newer.id; j.status = 'completed'; j.conclusion = 'success'; }
  r[`repos/${REPO}/actions/runs/48378409999/jobs?filter=latest&per_page=100&page=1`] = newerJobs;
  const out = run(RED, r, ['accessibility']);
  assert.equal(out.code, 1, out.text);
  assert.match(out.text, /ci\.yml#frontend-design-system: failure \(run 48378206851, merge_group\)/);

  // A newer run still in progress, or red, fails too.
  for (const j of newerJobs.jobs) if (j.name === 'Backend Unit Tests') { j.status = 'in_progress'; j.conclusion = null; }
  assert.match(run(RED, r, ['unit']).text, /ci\.yml#backend-unit-tests: in_progress \(run 48378409999, pull_request\)/);

  // A run in which the job was skipped is not counted; the other runs decide.
  for (const j of newerJobs.jobs) if (j.name === 'Backend Unit Tests') { j.status = 'completed'; j.conclusion = 'skipped'; }
  const skipped = run(RED, r, ['unit']);
  assert.equal(skipped.code, 0, skipped.text);
  assert.match(skipped.text, /ci\.yml#backend-unit-tests: success \(run 48378206851, merge_group\)/);

  // Two green runs: both are cited.
  for (const j of newerJobs.jobs) if (j.name === 'Backend Unit Tests') j.conclusion = 'success';
  assert.match(run(RED, r, ['unit']).text, /backend-unit-tests: success \(run 48378409999, pull_request; run 48378206851, merge_group\)/);
});

// devsecops #1613 F2: the policy is read from a commit, never from the working tree.
test('an uncommitted exception file excuses nothing', () => {
  const root = checkout(['smoke']);
  try {
    writeFileSync(join(root, 'release', 'exceptions', 'smoke-2026-12-08.md'), exception(SMOKE_OK));
    const out = main([GREEN, '--root', root, '--today', TODAY], root, { gh: stub(withStaging(recorded(GREEN), GREEN, 'success')).gh });
    assert.equal(out.code, 1);
    assert.match(line(out.out.join('\n'), 'smoke'), /^FAIL/);
    assert.doesNotMatch(out.out.join('\n'), /excused/);

    git(root, 'add', '.');
    git(root, 'commit', '-q', '-m', 'file the exception');
    const sha = git(root, 'rev-parse', '--short', 'HEAD').toString().trim();
    const committed = main([GREEN, '--root', root, '--today', TODAY], root, { gh: stub(withStaging(recorded(GREEN), GREEN, 'success')).gh });
    assert.equal(committed.code, 0, committed.out.join('\n'));
    assert.match(committed.out.join('\n'), new RegExp(`added in ${sha}`));

    // --ref reads another commit: the one before the exception was filed.
    const before = main([GREEN, '--root', root, '--ref', 'HEAD~1', '--today', TODAY], root, { gh: stub(withStaging(recorded(GREEN), GREEN, 'success')).gh });
    assert.equal(before.code, 1);
    assert.match(before.out[1], /^Policy read from HEAD~1 = /);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test('the newest staging-verified status wins and its author is shown', () => {
  const r = withStaging(withStaging(recorded(GREEN), GREEN, 'success'), GREEN, 'failure', { id: 2, updated_at: '2026-12-10T09:00:00Z', creator: { login: 'other-bot' } });
  const out = run(GREEN, r, ['unit']);
  assert.equal(out.code, 1);
  assert.match(out.text, /commit status staging-verified: failure, set by @other-bot at 2026-12-10T09:00:00Z/);
});

test('a run of another commit or another workflow file returned by the API is ignored', () => {
  const r = withStaging(recorded(GREEN), GREEN, 'success');
  const runsPath = Object.keys(r).find((k) => k.includes('/workflows/ci.yml/runs'));
  r[runsPath].workflow_runs[0].head_sha = RED;
  const out = run(GREEN, r, ['unit']);
  assert.equal(out.code, 1);
  assert.match(out.text, /ci\.yml#backend-unit-tests: no run on this commit/);
});

test('lists are paged until total_count is reached', () => {
  const r = withStaging(recorded(GREEN), GREEN, 'success');
  const jobsPath = Object.keys(r).find((k) => k.includes('/runs/48378409586/jobs'));
  const all = r[jobsPath].jobs;
  const filler = Array.from({ length: 100 }, (_, i) => ({ ...all[0], id: i, name: `Filler ${i}` }));
  r[jobsPath] = { total_count: 100 + all.length, jobs: filler };
  r[jobsPath.replace(/&page=1$/, '&page=2')] = { total_count: 100 + all.length, jobs: all };
  const root = checkout(['unit']);
  try {
    const { gh, calls } = stub(r);
    const out = main([GREEN, '--root', root, '--today', TODAY], root, { gh });
    assert.equal(out.code, 0, out.out.join('\n'));
    assert.ok(calls.includes(jobsPath.replace(/&page=1$/, '&page=2')));
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test('a family with only advisory or by-hand checks has nothing to read -> FAIL unless excused', () => {
  const manifest = `version: 1
families:
  - id: security
    name: Security
    required: true
    status: partial
    issue: "#988"
    checks:
      - workflow: .github/workflows/security-scanning.yml
        job: sast
        advisory: true
      - command: make pentest
  - id: performance
    name: Performance
    required: false
    status: missing
    issue: "#231"
    checks: null
`;
  const root = checkout([], {}, manifest);
  try {
    const out = main([GREEN, '--root', root, '--today', TODAY], root, { gh: stub(withStaging(recorded(GREEN), GREEN, 'success')).gh });
    const text = out.out.join('\n');
    assert.equal(out.code, 1);
    assert.match(line(text, 'security'), /^FAIL/);
    assert.match(text, /no workflow job to read/);
    assert.doesNotMatch(text, /performance/, 'a family that is not required is not a gate');
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test('job display names come from the workflow, matrix and expression names included', () => {
  const ci = readFileSync(join(repoRoot, '.github/workflows/ci.yml'), 'utf8');
  assert.equal(jobDisplayName(ci, 'backend-unit-tests'), 'Backend Unit Tests');
  assert.equal(jobDisplayName(ci, 'no-such-job'), null);
  assert.equal(jobDisplayName('jobs:\n  install:\n    runs-on: x\n', 'install'), 'install');
  const m = nameMatcher('install on ${{ matrix.os }}');
  assert.ok(m('install on ubuntu-24.04'));
  assert.ok(!m('install on '));
  const b = nameMatcher('Build Frontend');
  assert.ok(b('Build Frontend') && b('Build Frontend (node 22)') && b('Build Frontend / build'));
  assert.ok(!b('Build Frontend Extra'));
});

test('usage: a full SHA and a real date are required, an API error exits 2', () => {
  const root = checkout(['unit']);
  try {
    assert.equal(main(['b54cdd92', '--root', root], root, { gh: stub({}).gh }).code, 2);
    assert.equal(main([GREEN, '--root', root, '--today', '2026-13-01'], root, { gh: stub({}).gh }).code, 2);
    assert.equal(main([GREEN, '--root', root, '--ref', '--upload-pack=x'], root, { gh: stub({}).gh }).code, 2);
    assert.match(main([GREEN, '--root', root, '--ref', 'no-such-branch'], root, { gh: stub({}).gh }).out.join(), /cannot read no-such-branch/);
    const err = main([GREEN, '--root', root, '--today', TODAY], root, { gh: stub({}).gh });
    assert.equal(err.code, 2);
    assert.match(err.out.join(), /GitHub API error: stub: no recorded response/);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
  assert.equal(parseDate('2026-02-30'), null);
  assert.equal(parseDate('2026-12-22') - parseDate('2026-12-08'), 14);
});
