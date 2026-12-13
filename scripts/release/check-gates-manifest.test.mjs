// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// node --test scripts/release/check-gates-manifest.test.mjs

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, mkdirSync, readFileSync, writeFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { FAMILIES, parseYaml, jobIds, jobIsConditional, jobContinuesOnError, runsOnEveryPullRequest, validate, renderTable, main } from './check-gates-manifest.mjs';

const here = dirname(fileURLToPath(import.meta.url));
const repoRoot = resolve(here, '..', '..');
const script = join(here, 'check-gates-manifest.mjs');

const CI = `name: CI
on:
  merge_group:
    types: [checks_requested]
  pull_request:
    branches: [develop]
jobs:
  # a comment at job indentation
  unit-tests:
    name: Unit
    runs-on: ubuntu-latest
    steps:
      - run: |
          jobs:
          fake-job:
  lint:
    runs-on: ubuntu-latest
  nightly-only:
    if: github.event_name == 'schedule'
    runs-on: ubuntu-latest
  summary:
    if: always()
    runs-on: ubuntu-latest
    continue-on-error: false
  soft:
    continue-on-error: true
    runs-on: ubuntu-latest
    steps:
      - if: github.event_name == 'schedule'
        continue-on-error: true
        run: echo step-level keys are not job keys
`;
const NIGHTLY = `on:
  schedule:
    - cron: '0 2 * * *'
jobs:
  nightly:
    runs-on: ubuntu-latest
`;
const FILTERED = `on:
  pull_request:
    paths:
      - 'deploy/**'
jobs:
  install:
    runs-on: ubuntu-latest
`;

function manifestYaml(overrides = {}) {
  const fam = FAMILIES.map((id) => {
    const o = overrides[id];
    if (o) return o;
    return `  - id: ${id}
    name: ${id} family
    required: true
    status: enforced
    issue: null
    checks:
      - workflow: .github/workflows/ci.yml
        job: unit-tests
    note: "ok"`;
  });
  return `version: 1\nfamilies:\n${fam.join('\n')}\n`;
}

function fixture(manifest) {
  const root = mkdtempSync(join(tmpdir(), 'gates-'));
  mkdirSync(join(root, '.github/workflows'), { recursive: true });
  mkdirSync(join(root, 'release'), { recursive: true });
  writeFileSync(join(root, '.github/workflows/ci.yml'), CI);
  writeFileSync(join(root, '.github/workflows/nightly.yml'), NIGHTLY);
  writeFileSync(join(root, '.github/workflows/filtered.yml'), FILTERED);
  writeFileSync(join(root, 'release/gates.yaml'), manifest);
  return root;
}

function run(root, ...args) {
  return spawnSync(process.execPath, [script, '--root', root, ...args], { encoding: 'utf8' });
}

// ---- the parser ------------------------------------------------------------

test('the YAML subset reads maps, lists of maps, quoted strings and scalars', () => {
  const doc = parseYaml(`# head
version: 1
families:
  - id: unit   # trailing comment
    required: true
    issue: null
    note: "has: a colon and a \\"quote\\""
    alt: 'it''s'
    checks:
      - workflow: a.yml
        job: b
list:
- x
- 2
`);
  assert.deepEqual(doc, {
    version: 1,
    families: [{ id: 'unit', required: true, issue: null, note: 'has: a colon and a "quote"', alt: "it's", checks: [{ workflow: 'a.yml', job: 'b' }] }],
    list: ['x', 2],
  });
});

test('the YAML subset refuses what it does not understand, with the line', () => {
  assert.throws(() => parseYaml('a: [1, 2]\n'), /line 1: unsupported/);
  assert.throws(() => parseYaml('a: |\n  text\n'), /line 1: unsupported/);
  assert.throws(() => parseYaml('a: x: y\n'), /line 1: .*quote it/);
  assert.throws(() => parseYaml('a: 1\na: 2\n'), /line 2: duplicate key "a"/);
  assert.throws(() => parseYaml('a:\n\tb: 1\n'), /line 2: tabs/);
  assert.throws(() => parseYaml('a: 1\n    b: 2\n'), /line 2: unexpected indentation/);
  assert.throws(() => parseYaml('a: "open\n'), /line 1: unterminated/);
});

// ---- workflows -------------------------------------------------------------

test('job ids are the keys directly under jobs:, not keys inside a run block', () => {
  assert.deepEqual(jobIds(CI), ['unit-tests', 'lint', 'nightly-only', 'summary', 'soft']);
  assert.deepEqual(jobIds('name: x\non: push\n'), []);
});

test('every pull request means merge_group, or pull_request with no path filter', () => {
  assert.equal(runsOnEveryPullRequest(CI), true);
  assert.equal(runsOnEveryPullRequest(NIGHTLY), false);
  assert.equal(runsOnEveryPullRequest(FILTERED), false);
  assert.equal(runsOnEveryPullRequest('on: [push, pull_request]\njobs:\n  a:\n'), true);
  assert.equal(runsOnEveryPullRequest('on: push\njobs:\n  a:\n'), false);
});

test('a job-level if: other than always() makes a job conditional', () => {
  assert.equal(jobIsConditional(CI, 'unit-tests'), false);
  assert.equal(jobIsConditional(CI, 'nightly-only'), true);
  assert.equal(jobIsConditional(CI, 'summary'), false);
  assert.equal(jobIsConditional(CI, 'lint'), false);
});

test('a job-level continue-on-error: true makes a job advisory; a step-level one does not', () => {
  assert.equal(jobContinuesOnError(CI, 'soft'), true);
  assert.equal(jobContinuesOnError(CI, 'summary'), false);
  assert.equal(jobContinuesOnError(CI, 'unit-tests'), false);
});

// ---- criterion 1: the real repository ---------------------------------------

test('the repository manifest passes, one line per family, all eleven present', () => {
  const r = spawnSync(process.execPath, [script], { encoding: 'utf8', cwd: repoRoot });
  assert.equal(r.status, 0, r.stderr + r.stdout);
  const lines = r.stdout.split('\n').filter((l) => l.startsWith('✓ '));
  assert.equal(lines.length, 11);
  for (const id of FAMILIES) assert.ok(lines.some((l) => l.startsWith(`✓ ${id} `)), `no line for ${id}`);
});

test('the committed table is what the manifest generates', () => {
  const manifest = parseYaml(readFileSync(join(repoRoot, 'release/gates.yaml'), 'utf8'));
  assert.equal(readFileSync(join(repoRoot, 'docs/release/GATES.md'), 'utf8'), renderTable(manifest, repoRoot));
});

// ---- criterion 2: a job that does not exist ---------------------------------

test('an entry naming a job that does not exist fails and names the entry', (t) => {
  const root = fixture(manifestYaml({
    e2e: `  - id: e2e
    name: E2E
    required: true
    status: enforced
    issue: null
    checks:
      - workflow: .github/workflows/ci.yml
        job: does-not-exist`,
  }));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  run(root, '--write');
  const r = run(root);
  assert.notEqual(r.status, 0);
  assert.match(r.stderr, /✗ e2e: checks\[0\] \.github\/workflows\/ci\.yml has no job "does-not-exist"/);
});

test('an entry naming a workflow file that does not exist fails and names the entry', (t) => {
  const root = fixture(manifestYaml({
    smoke: `  - id: smoke
    name: Smoke
    required: true
    status: partial
    issue: "#1"
    checks:
      - workflow: .github/workflows/gone.yml
        job: x`,
  }));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const r = run(root, '--write');
  assert.notEqual(r.status, 0);
  assert.match(r.stderr, /✗ smoke: checks\[0\] workflow \.github\/workflows\/gone\.yml does not exist/);
});

// ---- enforced needs a real, blocking, every-PR job; gaps need an owner -------

test('"enforced" with no owner reference, or only on a schedule, path filter, job condition, continue-on-error, command or advisory job, fails', (t) => {
  const entry = (id, checks) => `  - id: ${id}
    name: ${id}
    required: true
    status: enforced
    issue: null
    checks:${checks}`;
  const root = fixture(manifestYaml({
    unit: entry('unit', '\n      - command: make test'),
    integration: entry('integration', '\n      - workflow: .github/workflows/nightly.yml\n        job: nightly'),
    performance: entry('performance', '\n      - workflow: .github/workflows/filtered.yml\n        job: install'),
    security: entry('security', '\n      - workflow: .github/workflows/ci.yml\n        job: lint\n        advisory: true'),
    e2e: entry('e2e', '\n      - workflow: .github/workflows/ci.yml\n        job: nightly-only'),
    migration: entry('migration', '\n      - workflow: .github/workflows/ci.yml\n        job: soft'),
    smoke: `  - id: smoke
    name: smoke
    required: true
    status: enforced
    issue: null
    checks: null`,
  }));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const r = run(root, '--write');
  assert.notEqual(r.status, 0);
  for (const id of ['unit', 'integration', 'performance', 'security', 'e2e', 'migration', 'smoke']) {
    assert.match(r.stderr, new RegExp(`✗ ${id}: is "enforced" but no listed blocking job`), id);
  }
});

test('a missing or partial family must name its owning issue', (t) => {
  const root = fixture(manifestYaml({
    accessibility: `  - id: accessibility
    name: A11y
    required: true
    status: missing
    issue: null
    checks: null`,
  }));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const r = run(root, '--write');
  assert.notEqual(r.status, 0);
  assert.match(r.stderr, /✗ accessibility: is "missing" and names no issue/);
});

test('a family left out, listed twice or unknown fails', () => {
  const m = parseYaml(manifestYaml());
  m.families = m.families.filter((f) => f.id !== 'smoke');
  m.families.push({ ...m.families[0] }, { ...m.families[0], id: 'vibes' });
  const errors = validate(m, '/nonexistent');
  assert.ok(errors.some((e) => e === 'smoke: missing from release/gates.yaml'), errors.join('\n'));
  assert.ok(errors.some((e) => e === 'unit: listed twice'), errors.join('\n'));
  assert.ok(errors.some((e) => e.startsWith('vibes: unknown family id')), errors.join('\n'));
});

// ---- criterion 3: the table ---------------------------------------------------

test('a missing family shows as missing with its issue; the table is checked for drift', (t) => {
  const root = fixture(manifestYaml({
    'backup-restore': `  - id: backup-restore
    name: Backup and restore
    required: true
    status: missing
    issue: "#320"
    checks: null
    note: "nothing runs | yet"`,
  }));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  assert.equal(run(root, '--write').status, 0);
  const table = readFileSync(join(root, 'docs/release/GATES.md'), 'utf8');
  assert.match(table, /\| Backup and restore \(`backup-restore`\) \| yes \| \*\*missing\*\* \| — \| #320 \| nothing runs \\\| yet \|/);
  assert.match(table, /10 enforced · 0 partial · 1 missing, of 11 families/);
  assert.equal(run(root).status, 0);

  writeFileSync(join(root, 'docs/release/GATES.md'), table.replace('**missing**', '**enforced**'));
  const r = run(root);
  assert.notEqual(r.status, 0);
  assert.match(r.stderr, /docs\/release\/GATES\.md is out of date/);
});

// ---- criterion 4: a renamed job ------------------------------------------------

test('renaming a listed job in a workflow fails the check', (t) => {
  const root = fixture(manifestYaml());
  t.after(() => rmSync(root, { recursive: true, force: true }));
  assert.equal(run(root, '--write').status, 0);
  assert.equal(run(root).status, 0);
  writeFileSync(join(root, '.github/workflows/ci.yml'), CI.replace('  unit-tests:', '  unit-test-suite:'));
  const r = run(root);
  assert.notEqual(r.status, 0);
  assert.match(r.stderr, /✗ unit: checks\[0\] \.github\/workflows\/ci\.yml has no job "unit-tests"/);
});

test('main reports a parse error with its line instead of throwing', (t) => {
  const root = fixture('version: 1\nfamilies: [unit]\n');
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const r = main(['--root', root], root);
  assert.equal(r.code, 1);
  assert.match(r.out[0], /release\/gates\.yaml: line 2: unsupported/);
});
