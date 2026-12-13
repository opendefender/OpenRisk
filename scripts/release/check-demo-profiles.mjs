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
// The profiles are scanned line by line rather than parsed as YAML: the repo
// root has no YAML dependency, and the three shapes an env var takes in these
// files (map key, compose list item, Kubernetes name/value pair) are all
// line-local. docs/release/DEMO_DATA_POLICY.md is the policy this enforces.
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

export const DOCKERFILES = [
  'Dockerfile',
  'backend/Dockerfile',
  'frontend/Dockerfile',
  'deployment/docker/Dockerfile.render',
];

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

// Every place a text sets DEMO_MODE, as { line, value } with line 1-based.
export function demoSettings(text) {
  const lines = text.split('\n').map(stripComment);
  const found = [];
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    // Map key or compose list item: `DEMO_MODE: x`, `- DEMO_MODE=x`, quoted keys too.
    const kv = line.match(/^\s*(?:-\s*)?["']?DEMO_MODE["']?\s*[:=](.*)$/);
    if (kv) {
      found.push({ line: i + 1, value: unquote(kv[1]) });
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
      // valueFrom (a secret or config map) is as open as an interpolation.
      found.push({ line: i + 1, value: value ?? '<valueFrom>' });
    }
  }
  return found;
}

// Absent, empty (YAML null) or a literal false. Everything else could be true.
export function isOff(value) {
  return value === '' || value.toLowerCase() === 'false' || value === '~' || value.toLowerCase() === 'null';
}

export function checkProfiles(root = ROOT, profiles = PRODUCTION_PROFILES) {
  const problems = [];
  for (const p of profiles) {
    const file = join(root, p);
    if (!existsSync(file)) {
      problems.push(`${p}: production profile not found (moved? update PRODUCTION_PROFILES and the policy)`);
      continue;
    }
    for (const s of demoSettings(readFileSync(file, 'utf8'))) {
      if (!isOff(s.value)) {
        problems.push(`${p}:${s.line}: DEMO_MODE is "${s.value}"; a production profile may only omit it or set it to false`);
      }
    }
  }
  return problems;
}

// COPY or ADD lines that bring dev/ or a fixtures directory into an image.
export function fixtureCopies(text) {
  const out = [];
  text.split('\n').forEach((raw, i) => {
    const line = stripComment(raw);
    if (!/^\s*(COPY|ADD)\s/i.test(line)) return;
    const args = line.trim().split(/\s+/).slice(1).filter((a) => !a.startsWith('--'));
    const sources = args.slice(0, -1);
    if (sources.some((s) => /(^|\/)dev(\/|$)/.test(s) || /fixtures/i.test(s) || s === '.' || s === './')) {
      out.push(i + 1);
    }
  });
  return out;
}

function goFiles(dir, acc = []) {
  for (const name of readdirSync(dir)) {
    if (name === 'node_modules' || name === 'vendor' || name.startsWith('.')) continue;
    const p = join(dir, name);
    if (statSync(p).isDirectory()) goFiles(p, acc);
    else if (name.endsWith('.go')) acc.push(p);
  }
  return acc;
}

export function checkNotEmbedded(root = ROOT) {
  const problems = [];
  for (const d of DOCKERFILES) {
    const file = join(root, d);
    if (!existsSync(file)) continue;
    const text = readFileSync(file, 'utf8');
    // frontend/Dockerfile builds from frontend/ as its context, so its `COPY . .`
    // is frontend/ only; the root Dockerfile and the backend ones use the repo root.
    const lines = fixtureCopies(text).filter((n) => {
      if (d !== 'frontend/Dockerfile') return true;
      const src = stripComment(text.split('\n')[n - 1]).trim().split(/\s+/).slice(1).filter((a) => !a.startsWith('--')).slice(0, -1);
      return src.some((s) => s !== '.' && s !== './');
    });
    for (const n of lines) problems.push(`${d}:${n}: copies dev/, a fixtures directory or the whole repository into an image`);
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
    for (const f of goFiles(backend)) {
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
