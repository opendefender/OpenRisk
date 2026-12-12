#!/usr/bin/env node
// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// Checks release/gates.yaml, the release gate manifest (#1612, #233), against the
// repository: every family is present once, every workflow file and job id it
// names exists, a family is `enforced` only when a blocking job that runs on every
// pull request backs it, and docs/release/GATES.md is the table this manifest
// generates. A manifest that claims a gate that does not run is worse than none.
//
//   node scripts/release/check-gates-manifest.mjs            check, one line per family
//   node scripts/release/check-gates-manifest.mjs --write    regenerate docs/release/GATES.md
//   ... --root <dir>                                         check another checkout (tests)
//
// No dependency: the manifest is a strict YAML subset parsed here, and workflow
// job ids, job conditions and triggers are read from the line structure GitHub
// Actions files use.

import { existsSync, readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

export const FAMILIES = [
  'unit', 'integration', 'api-contract', 'e2e', 'accessibility', 'security',
  'performance', 'multi-tenant', 'migration', 'backup-restore', 'smoke',
];
export const STATUSES = ['enforced', 'partial', 'missing'];
export const MANIFEST = 'release/gates.yaml';
export const TABLE = 'docs/release/GATES.md';

// ---------------------------------------------------------------------------
// Strict YAML subset: block maps, block lists, single-line scalars. Anything
// else (flow collections, block scalars, anchors, tags, tabs) is refused with
// its line number rather than guessed at.

export function parseYaml(src) {
  const lines = [];
  src.split('\n').forEach((raw, i) => {
    if (raw.includes('\t')) throw lineError(i + 1, 'tabs are not allowed');
    const text = raw.trimEnd();
    const body = text.trimStart();
    if (body === '' || body.startsWith('#')) return;
    lines.push({ n: i + 1, indent: text.length - body.length, text: body });
  });
  if (lines.length === 0) return null;
  let pos = 0;
  const isDash = (t) => t === '-' || t.startsWith('- ');

  function block(indent) {
    return isDash(lines[pos].text) ? list(indent) : map(indent);
  }

  function map(indent) {
    const obj = {};
    while (pos < lines.length && lines[pos].indent === indent && !isDash(lines[pos].text)) {
      const { n, text } = lines[pos];
      const m = /^([A-Za-z0-9_-]+):(?:\s+(.*))?$/.exec(text);
      if (!m) throw lineError(n, `expected "key: value", got "${text}"`);
      if (Object.hasOwn(obj, m[1])) throw lineError(n, `duplicate key "${m[1]}"`);
      pos++;
      const inline = m[2] === undefined ? '' : m[2];
      if (inline !== '' && !inline.startsWith('#')) obj[m[1]] = scalar(inline, n);
      else if (pos < lines.length && lines[pos].indent > indent) obj[m[1]] = block(lines[pos].indent);
      else if (pos < lines.length && lines[pos].indent === indent && isDash(lines[pos].text)) obj[m[1]] = list(indent);
      else obj[m[1]] = null;
    }
    return obj;
  }

  function list(indent) {
    const arr = [];
    while (pos < lines.length && lines[pos].indent === indent && isDash(lines[pos].text)) {
      const { n, text } = lines[pos];
      const rest = text.slice(1).trimStart();
      if (rest === '') throw lineError(n, 'an empty "-" item is not supported');
      if (/^[A-Za-z0-9_-]+:(\s|$)/.test(rest)) {
        const childIndent = indent + (text.length - rest.length);
        lines[pos] = { n, indent: childIndent, text: rest };
        arr.push(map(childIndent));
      } else {
        arr.push(scalar(rest, n));
        pos++;
      }
    }
    return arr;
  }

  const root = block(lines[0].indent);
  if (pos < lines.length) throw lineError(lines[pos].n, 'unexpected indentation');
  return root;
}

function scalar(s, n) {
  if (s.startsWith('"')) {
    let i = 1;
    while (i < s.length && s[i] !== '"') i += s[i] === '\\' ? 2 : 1;
    if (i >= s.length) throw lineError(n, 'unterminated double-quoted string');
    trailing(s.slice(i + 1), n);
    try { return JSON.parse(s.slice(0, i + 1)); } catch { throw lineError(n, 'invalid escape in a double-quoted string'); }
  }
  if (s.startsWith("'")) {
    let out = '';
    let i = 1;
    for (;;) {
      if (i >= s.length) throw lineError(n, 'unterminated single-quoted string');
      if (s[i] === "'") {
        if (s[i + 1] === "'") { out += "'"; i += 2; continue; }
        break;
      }
      out += s[i++];
    }
    trailing(s.slice(i + 1), n);
    return out;
  }
  if (/^[[{|>&*!%@`]/.test(s)) throw lineError(n, `unsupported YAML syntax "${s[0]}": quote the value`);
  const v = s.replace(/\s+#.*$/, '').trim();
  if (/:(\s|$)/.test(v)) throw lineError(n, `a plain value may not contain ": " — quote it`);
  if (v === 'true') return true;
  if (v === 'false') return false;
  if (v === 'null' || v === '~') return null;
  if (/^-?\d+$/.test(v)) return Number(v);
  return v;
}

function trailing(rest, n) {
  const r = rest.trim();
  if (r !== '' && !r.startsWith('#')) throw lineError(n, `unexpected text after a quoted string: "${r}"`);
}

function lineError(n, msg) {
  return new Error(`line ${n}: ${msg}`);
}

// ---------------------------------------------------------------------------
// GitHub Actions workflows: the job ids under `jobs:`, and whether the workflow
// runs on every pull request (merge_group, or pull_request with no path filter).

function significant(text) {
  return text.split('\n')
    .map((raw) => raw.replace(/\s+$/, ''))
    .filter((l) => l.trim() !== '' && !l.trimStart().startsWith('#'))
    .map((l) => ({ indent: l.length - l.trimStart().length, text: l.trimStart() }));
}

function topLevelChildren(text, key) {
  const lines = significant(text);
  const start = lines.findIndex((l) => l.indent === 0 && new RegExp(`^["']?${key}["']?:`).test(l.text));
  if (start < 0) return { inline: null, children: [] };
  const inline = lines[start].text.replace(/^[^:]+:/, '').replace(/\s+#.*$/, '').trim();
  const children = [];
  for (let i = start + 1; i < lines.length && lines[i].indent > 0; i++) children.push(lines[i]);
  return { inline, children };
}

export function jobIds(workflowText) {
  const { children } = topLevelChildren(workflowText, 'jobs');
  if (children.length === 0) return [];
  const indent = children[0].indent;
  return children
    .filter((l) => l.indent === indent)
    .map((l) => /^["']?([A-Za-z_][A-Za-z0-9_-]*)["']?:/.exec(l.text))
    .filter(Boolean)
    .map((m) => m[1]);
}

// A job-level `if:` can keep a job off pull requests (`github.event_name ==
// 'schedule'`). Reading the expression would be guessing, so any condition other
// than `always()` makes the job conditional, and it cannot make a family enforced.
export function jobIsConditional(workflowText, job) {
  return jobKey(workflowText, job, 'if', (v) => !/^(\$\{\{\s*)?always\(\)(\s*\}\})?$/.test(v));
}

// A job-level `continue-on-error: true` cannot fail the run: it counts as advisory.
export function jobContinuesOnError(workflowText, job) {
  return jobKey(workflowText, job, 'continue-on-error', (v) => v !== 'false');
}

function jobKey(workflowText, job, key, test) {
  const { children } = topLevelChildren(workflowText, 'jobs');
  if (children.length === 0) return false;
  const indent = children[0].indent;
  const escaped = job.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const start = children.findIndex((l) => l.indent === indent && new RegExp(`^["']?${escaped}["']?:`).test(l.text));
  if (start < 0) return false;
  const keyIndent = start + 1 < children.length ? children[start + 1].indent : null;
  for (let i = start + 1; i < children.length && children[i].indent > indent; i++) {
    const m = new RegExp(`^${key}:\\s*(.*)$`).exec(children[i].text);
    if (children[i].indent === keyIndent && m) return test(m[1].replace(/\s+#.*$/, '').trim());
  }
  return false;
}

export function runsOnEveryPullRequest(workflowText) {
  const { inline, children } = topLevelChildren(workflowText, 'on');
  if (inline) {
    const events = inline.replace(/^\[|\]$/g, '').split(',').map((e) => e.trim());
    return events.includes('pull_request') || events.includes('merge_group');
  }
  if (children.length === 0) return false;
  const indent = children[0].indent;
  let current = null;
  const events = {};
  for (const l of children) {
    if (l.indent === indent) {
      current = l.text.replace(/:.*$/, '');
      events[current] = { filtered: false };
    } else if (current && /^paths(-ignore)?:/.test(l.text)) {
      events[current].filtered = true;
    }
  }
  if (events.merge_group) return true;
  return Boolean(events.pull_request && !events.pull_request.filtered);
}

// ---------------------------------------------------------------------------
// Validation. Every problem names the family it belongs to.

const FAMILY_KEYS = ['id', 'name', 'required', 'status', 'issue', 'checks', 'note'];
const CHECK_KEYS = ['workflow', 'job', 'command', 'advisory'];

export function validate(manifest, root) {
  const errors = [];
  const workflows = new Map();
  const readWorkflow = (file) => {
    if (!workflows.has(file)) {
      const path = join(root, file);
      workflows.set(file, existsSync(path) ? readFileSync(path, 'utf8') : null);
    }
    return workflows.get(file);
  };

  if (!manifest || typeof manifest !== 'object' || Array.isArray(manifest)) {
    return [`${MANIFEST}: the document must be a map`];
  }
  if (manifest.version !== 1) errors.push(`${MANIFEST}: version must be 1`);
  const families = manifest.families;
  if (!Array.isArray(families)) return [...errors, `${MANIFEST}: "families" must be a list`];

  const seen = new Set();
  families.forEach((f, i) => {
    const label = f && typeof f.id === 'string' ? f.id : `families[${i}]`;
    const err = (msg) => errors.push(`${label}: ${msg}`);
    if (!f || typeof f !== 'object' || Array.isArray(f)) return err('must be a map');
    for (const k of Object.keys(f)) if (!FAMILY_KEYS.includes(k)) err(`unknown key "${k}"`);
    if (!FAMILIES.includes(f.id)) err(`unknown family id; expected one of ${FAMILIES.join(', ')}`);
    else if (seen.has(f.id)) err('listed twice');
    seen.add(f.id);
    if (typeof f.name !== 'string' || f.name === '') err('"name" must be a non-empty string');
    if (typeof f.required !== 'boolean') err('"required" must be true or false');
    if (!STATUSES.includes(f.status)) err(`"status" must be one of ${STATUSES.join(', ')}`);
    if (f.issue !== null && (typeof f.issue !== 'string' || !/^#\d+$/.test(f.issue))) err('"issue" must be "#<number>" or null');
    if (f.note !== undefined && typeof f.note !== 'string') err('"note" must be a string');
    if (f.checks !== null && !Array.isArray(f.checks)) return err('"checks" must be a list');
    const checks = f.checks || [];

    let blocking = 0;
    checks.forEach((c, j) => {
      const at = `checks[${j}]`;
      if (!c || typeof c !== 'object' || Array.isArray(c)) return err(`${at} must be a map`);
      for (const k of Object.keys(c)) if (!CHECK_KEYS.includes(k)) err(`${at} has an unknown key "${k}"`);
      if (c.advisory !== undefined && typeof c.advisory !== 'boolean') err(`${at} "advisory" must be true or false`);
      if (c.command !== undefined) {
        if (c.workflow !== undefined || c.job !== undefined) err(`${at} names a command and a workflow job; pick one`);
        if (typeof c.command !== 'string' || c.command === '') err(`${at} "command" must be a non-empty string`);
        return;
      }
      if (typeof c.workflow !== 'string' || typeof c.job !== 'string') return err(`${at} needs "workflow" and "job", or "command"`);
      if (!/^\.github\/workflows\/[^/]+\.ya?ml$/.test(c.workflow)) return err(`${at} "${c.workflow}" is not a file under .github/workflows/`);
      const text = readWorkflow(c.workflow);
      if (text === null) return err(`${at} workflow ${c.workflow} does not exist`);
      if (!jobIds(text).includes(c.job)) return err(`${at} ${c.workflow} has no job "${c.job}"`);
      if (c.advisory !== true && runsOnEveryPullRequest(text) && !jobIsConditional(text, c.job) && !jobContinuesOnError(text, c.job)) blocking++;
    });

    if (f.status === 'enforced' && blocking === 0) {
      err('is "enforced" but no listed blocking job runs on every pull request or merge-queue run (scheduled, path-filtered, conditional, continue-on-error, advisory and by-hand checks do not count)');
    }
    if ((f.status === 'partial' || f.status === 'missing') && f.issue === null) {
      err(`is "${f.status}" and names no issue that owns the gap`);
    }
    if (f.status === 'partial' && checks.length === 0) err('is "partial" but lists no check; use "missing"');
  });

  for (const id of FAMILIES) if (!seen.has(id)) errors.push(`${id}: missing from ${MANIFEST}`);
  return errors;
}

// ---------------------------------------------------------------------------
// The generated table.

const cell = (s) => String(s).replace(/\|/g, '\\|').replace(/\n/g, ' ');

// The marker a check carries in the table: by hand, advisory, or conditional.
export function checkMarker(c, root) {
  if (c.command !== undefined) return 'by hand';
  if (c.advisory) return 'advisory';
  const path = join(root, c.workflow);
  const text = existsSync(path) ? readFileSync(path, 'utf8') : '';
  if (jobContinuesOnError(text, c.job)) return 'advisory';
  if (jobIsConditional(text, c.job)) return 'conditional';
  return null;
}

export function renderTable(manifest, root) {
  const rows = manifest.families.map((f) => {
    const checks = (f.checks || []).map((c) => {
      const what = c.command !== undefined
        ? `\`${c.command}\``
        : `\`${c.workflow.replace(/^\.github\/workflows\//, '')}\` › \`${c.job}\``;
      const marker = checkMarker(c, root);
      return marker ? `${what} (${marker})` : what;
    });
    return `| ${cell(f.name)} (\`${f.id}\`) | ${f.required ? 'yes' : 'no'} | **${f.status}** | ${checks.length ? checks.join('<br>') : '—'} | ${f.issue ?? '—'} | ${cell(f.note ?? '')} |`;
  });
  const count = (s) => manifest.families.filter((f) => f.status === s).length;
  return [
    '# Release gates',
    '',
    '<!-- Generated from release/gates.yaml by `node scripts/release/check-gates-manifest.mjs --write`.',
    '     Do not edit by hand: CI fails when this file and the manifest disagree. -->',
    '',
    'The test families a release candidate must have passed before `staging` is merged into',
    '`master` (#233), and where each one runs. The source is [`release/gates.yaml`](../../release/gates.yaml);',
    'CI checks that every workflow job it names exists (#1612).',
    '',
    '- **enforced**: a listed job runs on every pull request or merge-queue run, with no job-level condition, and fails it.',
    '- **partial**: something runs, but not on every change or not over the whole family. The issue closes the gap.',
    '- **missing**: nothing runs. The issue builds it.',
    '- **advisory**: the job runs but does not fail on a finding (or has job-level `continue-on-error`).',
    '- **conditional**: a job-level `if:` keeps the job off some runs (for example the merge queue or pull requests).',
    '',
    '`enforced` says a blocking job exists and runs on pull requests. It does not say the job is a required',
    'check of the branch ruleset, nor that it was green on a given commit: the release candidate verifier reads that (#1613).',
    '',
    `${count('enforced')} enforced · ${count('partial')} partial · ${count('missing')} missing, of ${manifest.families.length} families.`,
    '',
    '| Family | Required | Status | Checks (workflow › job) | Owner issue | Note |',
    '|---|---|---|---|---|---|',
    ...rows,
    '',
  ].join('\n');
}

// ---------------------------------------------------------------------------

export function main(argv, defaultRoot) {
  const out = [];
  const rootFlag = argv.indexOf('--root');
  const root = rootFlag >= 0 ? resolve(argv[rootFlag + 1]) : defaultRoot;
  const write = argv.includes('--write');

  const manifestPath = join(root, MANIFEST);
  if (!existsSync(manifestPath)) return { code: 1, out: [`✗ ${MANIFEST} not found under ${root}`] };
  let manifest;
  try {
    manifest = parseYaml(readFileSync(manifestPath, 'utf8'));
  } catch (e) {
    return { code: 1, out: [`✗ ${MANIFEST}: ${e.message}`] };
  }

  const errors = validate(manifest, root);
  if (errors.length) {
    return { code: 1, out: [...errors.map((e) => `✗ ${e}`), `${errors.length} problem(s) in ${MANIFEST}`] };
  }

  for (const f of manifest.families) {
    const jobs = (f.checks || []).map((c) => {
      const marker = checkMarker(c, root);
      const what = c.command !== undefined ? c.command : `${c.workflow.replace(/^\.github\/workflows\//, '')}#${c.job}`;
      return marker ? `${what}(${marker})` : what;
    });
    out.push(`✓ ${f.id.padEnd(15)} ${f.status.padEnd(9)} ${f.required ? 'required' : 'optional'}  ${f.issue ?? '-'}  ${jobs.join(', ') || '-'}`);
  }

  const table = renderTable(manifest, root);
  const tablePath = join(root, TABLE);
  if (write) {
    mkdirSync(dirname(tablePath), { recursive: true });
    writeFileSync(tablePath, table);
    out.push(`wrote ${TABLE}`);
  } else if (!existsSync(tablePath) || readFileSync(tablePath, 'utf8') !== table) {
    out.push(`✗ ${TABLE} is out of date with ${MANIFEST}. Run: node scripts/release/check-gates-manifest.mjs --write`);
    return { code: 1, out };
  }
  out.push(`${manifest.families.length} families, manifest consistent with the workflows`);
  return { code: 0, out };
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..', '..');
  const { code, out } = main(process.argv.slice(2), repoRoot);
  (code === 0 ? console.log : console.error)(out.join('\n'));
  process.exit(code);
}
