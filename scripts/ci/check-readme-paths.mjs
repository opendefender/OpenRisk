#!/usr/bin/env node
// Fails when the README cites a path or a Go test that does not exist (#405).
//
// The README rates every capability with the evidence behind it: a claim-matrix row
// or a file path plus a test. A cited file that was renamed or deleted turns a line
// of evidence into a line of fiction, so every citation is checked on each PR:
//
//   - markdown link targets that are relative (`[x](docs/A.md)`, anchors ignored);
//   - code spans that start with a repository root folder (`backend/…`, `docs/…`),
//     a `*` in the last segment matching at least one file;
//   - a bare file name in a code span (`create_risk_test.go`) resolved against the
//     last folder span before it on the same line (`backend/internal/application/risk/`);
//   - a Go test name in a code span (`TestXxx`) declared as `func TestXxx(` in a
//     `_test.go` file of the repository.
//
//   node scripts/ci/check-readme-paths.mjs [README.md README.fr.md …]
// Exit 0: every citation resolves. Exit 1: each missing one is printed.

import { readFileSync, existsSync, readdirSync, statSync } from 'node:fs';
import { join, dirname, basename } from 'node:path';

export const ROOTS = ['backend/', 'frontend/', 'docs/', 'scripts/', 'tests/', 'migrations/',
  'helm/', 'deploy/', 'deployment/', '.github/', 'security/'];
const FILE_EXT = /\.(go|ts|tsx|mjs|js|sql|md|yml|yaml|json|sh)$/;
const TEST_NAME = /^Test[A-Za-z0-9_]+$/;

function globExists(root, rel) {
  const dir = join(root, dirname(rel));
  const pattern = basename(rel);
  if (!pattern.includes('*')) return existsSync(join(root, rel));
  if (!existsSync(dir)) return false;
  const re = new RegExp('^' + pattern.split('*').map((s) => s.replace(/[.+?^${}()|[\]\\]/g, '\\$&')).join('.*') + '$');
  return readdirSync(dir).some((f) => re.test(f));
}

function walkGoTests(dir, out) {
  if (!existsSync(dir)) return out;
  for (const name of readdirSync(dir)) {
    if (name === 'node_modules' || name === '.git' || name === 'vendor') continue;
    const p = join(dir, name);
    const st = statSync(p);
    if (st.isDirectory()) walkGoTests(p, out);
    else if (name.endsWith('_test.go')) {
      for (const m of readFileSync(p, 'utf8').matchAll(/^func (Test[A-Za-z0-9_]+)\(/gm)) out.add(m[1]);
    }
  }
  return out;
}

// Returns every citation of `text` that does not resolve under `root`.
export function missingCitations(text, root, goTests = null) {
  const missing = [];
  let tests = goTests;
  const lines = text.split('\n');
  let inFence = false;
  lines.forEach((line, i) => {
    if (/^\s*```/.test(line)) { inFence = !inFence; return; }
    if (inFence) return;
    const where = `line ${i + 1}`;

    for (const m of line.matchAll(/\]\(([^)\s]+)\)/g)) {
      const target = m[1].split('#')[0];
      if (!target || /^[a-z]+:/i.test(m[1]) || m[1].startsWith('#')) continue;
      if (!existsSync(join(root, target))) missing.push(`${where}: link ${target}`);
    }

    let lastDir = null;
    for (const m of line.matchAll(/`([^`\s]+)`/g)) {
      const span = m[1];
      if (ROOTS.some((r) => span.startsWith(r))) {
        if (!globExists(root, span)) missing.push(`${where}: path ${span}`);
        else if (span.endsWith('/')) lastDir = span;
        continue;
      }
      if (FILE_EXT.test(span) && !span.includes('/') && span.includes('_test.')) {
        if (!lastDir) missing.push(`${where}: file ${span} has no folder before it`);
        else if (!existsSync(join(root, lastDir, span))) missing.push(`${where}: path ${lastDir}${span}`);
        continue;
      }
      if (TEST_NAME.test(span)) {
        if (!tests) tests = walkGoTests(root, new Set());
        if (!tests.has(span)) missing.push(`${where}: test ${span}`);
      }
    }
  });
  return missing;
}

if (process.argv[1]?.endsWith('check-readme-paths.mjs')) {
  const root = process.cwd();
  const files = process.argv.slice(2).length ? process.argv.slice(2) : ['README.md', 'README.fr.md'];
  const goTests = walkGoTests(root, new Set());
  let failed = 0;
  for (const f of files) {
    if (!existsSync(f)) { console.error(`${f}: not found`); failed++; continue; }
    const miss = missingCitations(readFileSync(f, 'utf8'), root, goTests);
    for (const m of miss) console.error(`${f} ${m}`);
    failed += miss.length;
    if (!miss.length) console.log(`${f}: every cited path and test exists`);
  }
  process.exit(failed ? 1 : 0);
}
