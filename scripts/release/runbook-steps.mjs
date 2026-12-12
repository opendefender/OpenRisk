#!/usr/bin/env node
// Prints, as one shell script, the ```bash blocks of a runbook: those before its
// first numbered step (the shared settings) and those of the steps asked for, in
// order (#1614). The rollback rehearsal runs this output, so it follows the runbook
// verbatim: a command fixed in the rehearsal but not in the runbook cannot exist.
//
//   node scripts/release/runbook-steps.mjs docs/runbooks/rollback.md 1-7 > rehearsal.sh
//
// Steps are the `### <n>. …` headings. Exit 2 on bad arguments or an unknown step.

import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

/** "1-7" or "1,3,5-6" → [1, 2, …]. */
export function parseSteps(spec) {
  const out = [];
  for (const part of String(spec).split(',')) {
    const m = part.trim().match(/^(\d+)(?:-(\d+))?$/);
    if (!m) throw new Error(`bad step range: ${part}`);
    const a = Number(m[1]);
    const b = m[2] ? Number(m[2]) : a;
    if (b < a) throw new Error(`bad step range: ${part}`);
    for (let n = a; n <= b; n++) out.push(n);
  }
  return out;
}

/** The bash blocks of the preamble and of the given steps, as a script. */
export function stepScript(md, steps) {
  const wanted = new Set(steps);
  const found = new Set();
  const out = [];
  let section = 0; // 0: before the first numbered step; null: a part not asked for
  let block = null;
  for (const line of md.split('\n')) {
    if (block === null && /^#{1,3}\s/.test(line)) {
      const m = line.match(/^###\s+(\d+)\.\s/);
      if (m) {
        const n = Number(m[1]);
        section = wanted.has(n) ? n : null;
        if (section !== null) { found.add(n); out.push(`\n# ---- ${line.replace(/^###\s+/, '')}`); }
      } else if (section === 0 && /^##\s/.test(line)) {
        // Unnumbered sections before the first step stay in the preamble.
      } else if (section !== 0) {
        section = null;
      }
      continue;
    }
    const fence = line.match(/^\s*```\s*([a-z]*)/);
    if (fence) {
      if (block === null) block = fence[1];
      else {
        block = null;
      }
      continue;
    }
    if (section !== null && block === 'bash') out.push(line);
  }
  const missing = steps.filter((n) => !found.has(n));
  if (missing.length) throw new Error(`no step ${missing.join(', ')} in the runbook`);
  return out.join('\n').trim() + '\n';
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const [file, spec] = process.argv.slice(2);
  if (!file || !spec) { console.error('usage: runbook-steps.mjs <runbook.md> <steps, e.g. 1-7>'); process.exit(2); }
  try {
    process.stdout.write(stepScript(readFileSync(file, 'utf8'), parseSteps(spec)));
  } catch (e) {
    console.error(e.message);
    process.exit(2);
  }
}
