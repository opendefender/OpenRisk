#!/usr/bin/env node
// Checks the operator runbooks under docs/runbooks/ (#1614). An untested runbook
// fails at the worst moment; a runbook that names a script, a chart or a workflow
// that has since moved fails the same way. This refuses both, in CI.
//
//   node scripts/release/check-runbooks.mjs            # every docs/runbooks/*.md
//   node scripts/release/check-runbooks.mjs <file.md>  # only these files
//
// For every runbook it checks:
//   1. each repository path it cites (in backticks or in a code block, or as a
//      relative Markdown link) exists, so a renamed script or workflow fails here;
//   2. each `make <target>` it cites is a target of the Makefile;
//   3. the first word of each command in a ```bash or ```sh block is a tool the
//      runbooks may rely on (ALLOWED_TOOLS) or a script of the repository, so no
//      step leans on a tool that is neither in the repository nor in
//      docs/DECISIONS.md (#1614 criterion 5);
//   4. in a file that declares `<!-- runbook-steps -->`, each numbered step
//      (`### <n>. …`) has a **Run**, a **Check** and a **Data loss** line
//      (#1614 criterion 1).
// Exit 0 when all hold; exit 1 with one line per problem otherwise.

import { readFileSync, existsSync, readdirSync } from 'node:fs';
import { basename, dirname, join, resolve, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

export const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '..', '..');

// The tools a runbook step may call. Each is already used by the repository:
// helm and kubectl by helm-kind.yml and the chart, kind by helm-kind.yml, docker by
// the compose files and scripts/backup.sh, gh by every workflow and CLAUDE.md, curl by
// the health checks, node/npm/npx by the E2E suite, psql/pg_dump inside the
// postgres images the stacks run. Adding a tool here is a D-089 decision.
export const ALLOWED_TOOLS = new Set([
  'helm', 'kubectl', 'kind', 'docker', 'git', 'gh', 'curl', 'make', 'node', 'npm', 'npx',
  'jq', 'yq', 'openssl', 'base64', 'psql', 'pg_dump', 'go',
  // POSIX shell built-ins and core utilities.
  'cd', 'echo', 'printf', 'export', 'test', '[', 'grep', 'sed', 'awk', 'cat', 'head',
  'tail', 'sort', 'ls', 'cp', 'mv', 'mkdir', 'rm', 'date', 'sleep', 'tee', 'wc', 'diff',
  'set', 'unset', 'umask', 'read', 'true', 'false', 'for', 'do', 'done', 'if', 'then', 'else',
  'fi', 'while', 'until', 'case', 'esac', 'trap', 'exit', 'tr', 'cut', 'xargs', 'seq',
]);

// Paths the checker treats as repository references when they appear in backticks
// or in a command. Anything else in backticks (a value, a flag, a URL) is ignored.
const REPO_PATH = /^(?:\.\/)?((?:scripts|helm|docs|migrations|deploy\/selfhost|backend|frontend|tests|\.github)\/[A-Za-z0-9_.\/-]*[A-Za-z0-9_-]|Makefile|Dockerfile|VERSION|ROADMAP\.md|CHANGELOG\.md|SECURITY\.md|docker-compose(?:\.[a-z]+)?\.ya?ml)$/;

const STEP_MARKER = '<!-- runbook-steps -->';

// The runbooks #1614 requires to have Run, Check and Data loss on every step. Losing
// the marker in one of them would switch that check off silently, so it is required.
export const STEP_RUNBOOKS = ['rollback.md', 'staged-rollout.md', 'incident-response.md'];

// Shell words that open a command rather than name one: the command follows them.
const CONTROL = new Set(['then', 'do', 'else', 'elif', 'if', 'while', 'until', '!', 'time']);

/** Repository paths cited by a runbook, with the line each is on. */
export function citedPaths(md) {
  const out = [];
  const lines = md.split('\n');
  let inCode = false;
  lines.forEach((line, i) => {
    if (/^\s*```/.test(line)) { inCode = !inCode; return; }
    const candidates = [];
    if (inCode) {
      for (const tok of line.split(/[\s"'(),;|<>]+/)) candidates.push(tok);
    } else {
      for (const m of line.matchAll(/`([^`]+)`/g)) {
        for (const tok of m[1].split(/[\s"'(),;|<>]+/)) candidates.push(tok);
      }
    }
    for (let tok of candidates) {
      // NAME=value and --flag=value: the value is what may be a path.
      tok = tok.slice(tok.lastIndexOf('=') + 1).replace(/[.:]+$/, '');
      if (tok.includes('<') || tok.includes('*') || tok.includes('$')) continue;
      const m = tok.match(REPO_PATH);
      if (m) out.push({ path: m[1], line: i + 1 });
    }
  });
  return out;
}

/** Relative Markdown links ([text](path)), resolved against the runbook's folder. */
export function citedLinks(md) {
  const out = [];
  md.split('\n').forEach((line, i) => {
    for (const m of line.matchAll(/\]\(([^)\s]+)\)/g)) {
      const target = m[1].split('#')[0];
      if (!target || /^[a-z]+:/i.test(target)) continue;
      out.push({ path: target, line: i + 1 });
    }
  });
  return out;
}

/** `make <target>` mentions in code blocks and backticks (prose "make a" is not one). */
export function citedMakeTargets(md) {
  const out = [];
  let inCode = false;
  md.split('\n').forEach((line, i) => {
    if (/^\s*```/.test(line)) { inCode = !inCode; return; }
    const spans = inCode ? [line] : [...line.matchAll(/`([^`]+)`/g)].map((m) => m[1]);
    for (const span of spans) {
      for (const m of span.matchAll(/(?:^|[\s;&|(])make\s+([a-z][a-z0-9-]*)/g)) out.push({ target: m[1], line: i + 1 });
    }
  });
  return out;
}

/** A path exists, or names a migration by its stem (`migrations/0060_x` for its .up.sql/.down.sql). */
export function pathExists(root, path) {
  const full = join(root, path);
  if (existsSync(full)) return true;
  if (!/^migrations\/[^/]+$/.test(path)) return false;
  const dir = dirname(full);
  const stem = full.slice(dir.length + 1) + '.';
  return existsSync(dir) && readdirSync(dir).some((f) => f.startsWith(stem));
}

/** The Makefile's targets. */
export function makeTargets(makefile) {
  const t = new Set();
  for (const m of makefile.matchAll(/^([a-z][a-z0-9-]*)\s*:(?!=)/gm)) t.add(m[1]);
  return t;
}

/**
 * The first word of every command in ```bash / ```sh blocks. Continuation lines,
 * comments and leading VAR=value assignments are skipped; `sudo` is not allowed.
 */
export function commandHeads(md) {
  const out = [];
  let lang = null;
  let continued = false;
  md.split('\n').forEach((raw, i) => {
    const fence = raw.match(/^\s*```\s*([a-z]*)/);
    if (fence) {
      lang = lang === null ? fence[1] || '' : null;
      continued = false;
      return;
    }
    if (lang !== 'bash' && lang !== 'sh') return;
    const line = raw.trim();
    const wasContinued = continued;
    continued = /\\$/.test(line) || /(\||&&|\|\|)$/.test(line);
    if (wasContinued || !line || line.startsWith('#')) return;
    // One line may chain commands, and $(...) runs more: each one's head is checked.
    const text = line.replace(/\s*\\$/, '');
    const subs = substitutions(text);
    for (const cmd of [masked(text, subs), ...subs]) {
      for (const seg of segments(cmd)) {
        const words = seg.replace(/^[({]\s*/, '').split(/\s+/).filter(Boolean);
        for (;;) {
          while (words.length && /^[A-Za-z_][A-Za-z0-9_]*=/.test(words[0])) words.shift();
          if (words.length && CONTROL.has(words[0])) { words.shift(); continue; }
          break;
        }
        if (!words.length) continue;
        const head = words[0];
        if (head === '}' || head === ')' || head === 'fi' || head === 'done' || head.startsWith('#')) continue;
        out.push({ head, line: i + 1 });
      }
    }
  });
  return out;
}

/** The line with each top-level `$(...)` replaced by `$SUB`, so its words are not the line's. */
function masked(line, subs) {
  let out = line;
  for (const inner of subs) out = out.replace(`$(${inner})`, '$SUB');
  return out;
}

/**
 * The commands inside `$(...)` on a line, nested ones included. A `$(` inside single
 * quotes is text for the shell (Kubernetes expands `$(VAR)` itself) and is skipped;
 * `$((` is arithmetic.
 */
export function substitutions(line) {
  const out = [];
  let single = false;
  for (let i = 0; i < line.length; i++) {
    const c = line[i];
    if (c === "'" ) { single = !single; continue; }
    if (single || c !== '$' || line[i + 1] !== '(' || line[i + 2] === '(') continue;
    let depth = 1;
    let j = i + 2;
    let q = null;
    for (; j < line.length && depth > 0; j++) {
      const d = line[j];
      if (q) { if (d === q) q = null; continue; }
      if (d === "'" || d === '"') q = d;
      else if (d === '(') depth++;
      else if (d === ')') depth--;
    }
    const inner = line.slice(i + 2, j - 1);
    out.push(inner, ...substitutions(inner));
    i = j - 1;
  }
  return out;
}

/** Splits a shell line on unquoted `&&`, `||`, `;` and `|`: a pattern in quotes is one word. */
export function segments(line) {
  const out = [];
  let cur = '';
  let quote = null;
  for (let i = 0; i < line.length; i++) {
    const c = line[i];
    if (quote) {
      if (c === quote) quote = null;
      cur += c;
    } else if (c === "'" || c === '"') {
      quote = c;
      cur += c;
    } else if (c === ';' || c === '|' || (c === '&' && line[i + 1] === '&')) {
      if ((c === '|' || c === '&') && line[i + 1] === c) i++;
      out.push(cur.trim());
      cur = '';
    } else {
      cur += c;
    }
  }
  out.push(cur.trim());
  return out.filter(Boolean);
}

/** `kubectl logs -l …` lines without `--tail`: with a selector kubectl keeps 10 lines per container. */
export function selectorLogsWithoutTail(md) {
  const out = [];
  md.split('\n').forEach((line, i) => {
    if (/kubectl\b.*\blogs\b.*(\s-l\s|\s--selector[\s=])/.test(line) && !/--tail[\s=]/.test(line)) out.push({ line: i + 1 });
  });
  return out;
}

/** Numbered steps (`### <n>. …`) missing a Run, Check or Data loss line. */
export function incompleteSteps(md) {
  if (!md.includes(STEP_MARKER)) return [];
  const out = [];
  const lines = md.split('\n');
  let step = null;
  const close = () => {
    if (!step) return;
    for (const field of ['Run', 'Check', 'Data loss']) {
      if (!step.body.some((l) => l.includes(`**${field}**`))) out.push({ step: step.title, line: step.line, missing: field });
    }
  };
  lines.forEach((line, i) => {
    if (/^#{1,3}\s/.test(line)) {
      close();
      step = /^###\s+\d+\.\s/.test(line) ? { title: line.replace(/^###\s+/, ''), line: i + 1, body: [] } : null;
      return;
    }
    if (step) step.body.push(line);
  });
  close();
  return out;
}

/** Every problem in one runbook, as printable lines. */
export function checkRunbook(file, root = ROOT) {
  const md = readFileSync(file, 'utf8');
  const rel = relative(root, file);
  const problems = [];
  for (const { path, line } of citedPaths(md)) {
    if (!pathExists(root, path)) problems.push(`${rel}:${line}: cites ${path}, which does not exist`);
  }
  for (const { path, line } of citedLinks(md)) {
    if (!existsSync(resolve(dirname(file), path))) problems.push(`${rel}:${line}: links to ${path}, which does not exist`);
  }
  const makefile = join(root, 'Makefile');
  const targets = existsSync(makefile) ? makeTargets(readFileSync(makefile, 'utf8')) : new Set();
  for (const { target, line } of citedMakeTargets(md)) {
    if (!targets.has(target)) problems.push(`${rel}:${line}: cites make ${target}, which the Makefile does not define`);
  }
  for (const { head, line } of commandHeads(md)) {
    if (ALLOWED_TOOLS.has(head)) continue;
    const asPath = head.replace(/^\.\//, '');
    if (REPO_PATH.test(asPath) && existsSync(join(root, asPath))) continue;
    problems.push(`${rel}:${line}: runs \`${head}\`, which is neither an allowed tool nor a script of the repository`);
  }
  if (STEP_RUNBOOKS.includes(basename(file)) && !md.includes(STEP_MARKER)) {
    problems.push(`${rel}:1: has lost its ${STEP_MARKER} marker, so its steps would not be checked`);
  }
  for (const { line } of selectorLogsWithoutTail(md)) {
    problems.push(`${rel}:${line}: kubectl logs with a label selector keeps 10 lines per container unless --tail is set`);
  }
  for (const { step, line, missing } of incompleteSteps(md)) {
    problems.push(`${rel}:${line}: step "${step}" has no **${missing}** line`);
  }
  return problems;
}

export function runbookFiles(root = ROOT) {
  const dir = join(root, 'docs', 'runbooks');
  return readdirSync(dir).filter((f) => f.endsWith('.md')).sort().map((f) => join(dir, f));
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const args = process.argv.slice(2);
  const files = args.length ? args.map((f) => resolve(f)) : runbookFiles();
  const problems = files.flatMap((f) => checkRunbook(f));
  if (problems.length) {
    for (const p of problems) console.log(p);
    console.log(`❌ ${problems.length} problem(s) in ${files.length} runbook(s)`);
    process.exit(1);
  }
  console.log(`✅ ${files.length} runbook(s): every cited path, make target and tool exists`);
}
