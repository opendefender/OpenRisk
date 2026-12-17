#!/usr/bin/env node
// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// #1615: demonstration data stays out of production. Two checks, both read from
// the repository, no network:
//
// 1. The production deployment profiles never turn DEMO_MODE on. A profile may
//    leave it out or set it to a literal false. Anything else fails, including a
//    compose interpolation such as ${DEMO_MODE:-false}: that hands the switch to
//    whoever writes the install's .env, which is the thing this check forbids.
// 2. No image and no Go binary carries the fixtures. The backend reads
//    dev/fixtures/demo.json from disk (internal/infrastructure/demoseed); this
//    fails if a Dockerfile copies dev/ or a fixtures directory, if the backend's
//    build-context ignore file lets dev/ in, or if a //go:embed names a demo
//    fixture.
//
// The profiles are scanned line by line rather than parsed as YAML (the repo
// root has no YAML dependency), and the scan fails closed: every line naming
// DEMO_MODE must be one of the shapes it can read as off (map key, compose list
// item, Kubernetes name/value pair, each with a literal false or nothing).
// Anything else, flow style or a pass-through included, fails.
// docs/release/DEMO_DATA_POLICY.md is the policy this enforces.
//
//   node scripts/release/check-demo-profiles.mjs

import { readFileSync, readdirSync, existsSync, statSync } from 'node:fs';
import { join, dirname, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

export const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..', '..');

// The profiles a customer or self-hosted production install is built from.
export const PRODUCTION_PROFILES = [
  'helm/values-prod.yaml',
  'helm/openrisk/values.yaml',
  'deploy/selfhost/docker-compose.yml',
];

// The chart's templates: a hard-coded DEMO_MODE env entry there would reach
// every Kubernetes install whatever the values say.
export const HELM_TEMPLATES = 'helm/openrisk/templates';

export const BACKEND_DOCKERIGNORE = 'backend/Dockerfile.dockerignore';

function stripComment(line) {
  // A # starts a comment at the line start or after whitespace (YAML and
  // compose agree on that); a # inside a value such as a URL fragment is kept.
  const m = line.match(/(^|\s)#/);
  return m ? line.slice(0, m.index) : line;
}

function unquote(v) {
  const t = v.trim();
  if (t.length >= 2 && ((t[0] === '"' && t.at(-1) === '"') || (t[0] === "'" && t.at(-1) === "'"))) {
    return t.slice(1, -1).trim();
  }
  return t;
}

const indent = (l) => l.match(/^\s*/)[0].length;

// Every place a text mentions DEMO_MODE, as { line, value } with line 1-based.
//
// Fail-closed: any line that names DEMO_MODE outside a comment is reported. The
// shapes below are read for their value; every other shape (a bare compose
// pass-through `- DEMO_MODE`, YAML flow style `{ DEMO_MODE: "true" }`, a value
// on the next line) comes back as an unrecognised value, which isOff refuses.
// So a shape this scanner does not understand fails the check rather than
// slipping past it.
export function demoSettings(text) {
  const lines = text.split(/\r?\n/).map(stripComment);
  const found = [];
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (!/\bDEMO_MODE\b/.test(line)) continue;
    const at = { line: i + 1 };

    // Compose list item quoted whole: `- "DEMO_MODE=false"`.
    const quotedItem = line.match(/^\s*-\s*(["'])DEMO_MODE=(.*)\1\s*$/);
    if (quotedItem) { found.push({ ...at, value: quotedItem[2].trim() }); continue; }

    // Map key or compose list item: `DEMO_MODE: x`, `- DEMO_MODE=x`, quoted key too.
    const kv = line.match(/^\s*(?:-\s*)?(["']?)DEMO_MODE\1\s*[:=](.*)$/);
    if (kv) {
      let value = unquote(kv[2]);
      // An empty value is YAML null only when no more-indented line continues it.
      if (value === '') {
        const next = lines.slice(i + 1).find((l) => l.trim() !== '');
        if (next !== undefined && indent(next) > indent(line)) value = '<value on a following line>';
      }
      found.push({ ...at, value });
      continue;
    }

    // Kubernetes env entry: `- name: DEMO_MODE`, value on one of the next lines.
    if (/^\s*(?:-\s*)?name:\s*["']?DEMO_MODE["']?\s*$/.test(line)) {
      let value = null;
      for (let j = i + 1; j < Math.min(lines.length, i + 4); j++) {
        const v = lines[j].match(/^\s*value:(.*)$/);
        if (v) { value = unquote(v[1]); break; }
        if (/^\s*-\s/.test(lines[j])) break; // next list item
      }
      // valueFrom (a secret or config map) is as open as an interpolation, and
      // an empty `value:` is either a following-line value or a template hole:
      // neither is a proven false.
      if (value === '') value = '<empty or following-line value>';
      found.push({ ...at, value: value ?? '<valueFrom>' });
      continue;
    }

    found.push({ ...at, value: `<unrecognised: ${line.trim()}>` });
  }
  return found;
}

// Absent, empty (YAML null) or a literal false. Everything else could be true.
// In a compose file an empty value is not null: `DEMO_MODE:` with nothing after
// it takes the value from the host environment, so only a literal false is off.
export function isOff(value, { compose = false } = {}) {
  if (value.toLowerCase() === 'false') return true;
  return !compose && (value === '' || value === '~' || value.toLowerCase() === 'null');
}

const isCompose = (p) => /compose[^/]*\.ya?ml$/.test(p);

export function checkProfiles(root = ROOT, profiles = PRODUCTION_PROFILES) {
  const problems = [];
  for (const p of profiles) {
    const file = join(root, p);
    if (!existsSync(file)) {
      problems.push(`${p}: production profile not found (moved? update PRODUCTION_PROFILES and the policy)`);
      continue;
    }
    const text = readFileSync(file, 'utf8');
    for (const s of demoSettings(text)) {
      if (!isOff(s.value, { compose: isCompose(p) })) {
        problems.push(`${p}:${s.line}: DEMO_MODE is "${s.value}"; a production profile may only omit it or set it to false`);
      }
    }
    if (isCompose(p)) {
      text.split(/\r?\n/).map(stripComment).forEach((l, i) => {
        if (/^\s*env_file\s*:/.test(l)) {
          problems.push(`${p}:${i + 1}: env_file hands every variable, DEMO_MODE included, to the install's file`);
        }
      });
    }
  }
  const templates = join(root, HELM_TEMPLATES);
  if (existsSync(templates)) {
    for (const f of filesUnder(templates)) {
      for (const s of demoSettings(readFileSync(f, 'utf8'))) {
        if (!isOff(s.value)) problems.push(`${relative(root, f)}:${s.line}: a chart template sets DEMO_MODE ("${s.value}")`);
      }
    }
  }
  return problems;
}

// Dockerfile instructions with `\` continuations joined, as { line, text }.
function instructions(text) {
  const out = [];
  const lines = text.split(/\r?\n/);
  for (let i = 0; i < lines.length; i++) {
    const start = i;
    let joined = lines[i];
    while (/\\\s*$/.test(joined) && i + 1 < lines.length) {
      joined = joined.replace(/\\\s*$/, ' ') + lines[++i];
    }
    if (/^\s*#/.test(joined)) continue;
    out.push({ line: start + 1, text: joined });
  }
  return out;
}

// The source paths of a COPY or ADD, shell form or JSON form, flags dropped.
function copySources(instruction) {
  const rest = instruction.trim().replace(/^(COPY|ADD)\s+/i, '');
  let args;
  if (rest.replace(/^(--\S+\s+)*/, '').startsWith('[')) {
    try { args = JSON.parse(rest.replace(/^(--\S+\s+)*/, '')); } catch { args = null; }
  }
  args ??= rest.split(/\s+/).filter((a) => a && !a.startsWith('--'));
  return args.slice(0, -1);
}

const WHOLE_CONTEXT = new Set(['.', './', '*', '/']);

function bringsFixtures(src) {
  if (/(^|\/)dev(\/|$)/.test(src) || /fixtures/i.test(src) || /demo/i.test(src)) return true;
  if (WHOLE_CONTEXT.has(src)) return true;
  if (src.startsWith('<<')) return true; // heredoc: the content is written inline, unchecked
  // A glob at the top of the context could match dev/ (dev*, d?v, [d]ev, *).
  return /^\.?\/?[^/]*[*?[]/.test(src);
}

// COPY or ADD instructions that bring dev/, a fixtures directory or the whole
// context into an image, as { line, sources }.
export function fixtureCopies(text) {
  return instructions(text)
    .filter((ins) => /^\s*(COPY|ADD)\s/i.test(ins.text) && !/--from=/i.test(ins.text))
    .map((ins) => ({ line: ins.line, sources: copySources(ins.text) }))
    .filter((c) => c.sources.some(bringsFixtures));
}

function filesUnder(dir, acc = []) {
  for (const name of readdirSync(dir)) {
    if (name === 'node_modules' || name === 'vendor' || name.startsWith('.')) continue;
    const p = join(dir, name);
    if (statSync(p).isDirectory()) filesUnder(p, acc);
    else acc.push(p);
  }
  return acc;
}

// Every Dockerfile in the repository, not a fixed list, so a new image is covered.
export function dockerfiles(root = ROOT) {
  return filesUnder(root)
    .map((f) => relative(root, f))
    .filter((f) => /^Dockerfile(\.[^/]+)?$/.test(f.split(/[\\/]/).pop()) && !f.endsWith('.dockerignore'));
}

export function checkNotEmbedded(root = ROOT) {
  const problems = [];
  for (const d of dockerfiles(root)) {
    const file = join(root, d);
    // frontend/Dockerfile builds from frontend/ as its context, so its `COPY . .`
    // and `COPY package*.json ./` see frontend/ only; the root Dockerfile and the
    // backend ones use the repository root.
    const copies = fixtureCopies(readFileSync(file, 'utf8')).filter((c) =>
      d !== 'frontend/Dockerfile' || c.sources.some((s) => /(^|\/)dev(\/|$)|fixtures|demo/i.test(s) || s.startsWith('..')));
    for (const c of copies) problems.push(`${d}:${c.line}: copies dev/, a fixtures directory or the whole repository into an image`);
  }
  const ignore = join(root, BACKEND_DOCKERIGNORE);
  if (existsSync(ignore)) {
    readFileSync(ignore, 'utf8').split('\n').forEach((l, i) => {
      if (/^\s*!\s*(dev|\*\*\/dev|.*fixtures)/.test(l)) {
        problems.push(`${BACKEND_DOCKERIGNORE}:${i + 1}: lets dev/ or fixtures into the backend build context`);
      }
    });
    if (!/^\s*\*\s*$/m.test(readFileSync(ignore, 'utf8'))) {
      problems.push(`${BACKEND_DOCKERIGNORE}: no longer starts from "*" (deny all), so dev/ may enter the backend build context`);
    }
  }
  const backend = join(root, 'backend');
  if (existsSync(backend)) {
    const files = filesUnder(backend);
    // Go cannot embed outside its module, so dev/fixtures is out of reach of a
    // //go:embed in backend/; a copy of the dataset inside backend/ is not.
    for (const f of files.filter((p) => /^demo.*\.json$/i.test(p.split(/[\\/]/).pop()))) {
      problems.push(`${relative(root, f)}: a demo dataset inside the backend module could be embedded; it belongs in dev/fixtures/`);
    }
    for (const f of files.filter((p) => p.endsWith('.go'))) {
      readFileSync(f, 'utf8').split('\n').forEach((l, i) => {
        if (/^\s*\/\/go:embed\s/.test(l) && /(fixtures|demo)/i.test(l)) {
          problems.push(`${relative(root, f)}:${i + 1}: embeds demo fixtures into the binary`);
        }
      });
    }
  }
  return problems;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const problems = [...checkProfiles(), ...checkNotEmbedded()];
  if (problems.length) {
    console.error('Demo data policy (docs/release/DEMO_DATA_POLICY.md) violated:');
    for (const p of problems) console.error(`  - ${p}`);
    process.exit(1);
  }
  console.log(`Demo data policy holds: ${PRODUCTION_PROFILES.length} production profiles leave DEMO_MODE off; no image or binary carries the fixtures.`);
}
