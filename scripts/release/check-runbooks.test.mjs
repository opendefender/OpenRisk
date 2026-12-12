import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, writeFileSync, mkdirSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { checkRunbook, runbookFiles, commandHeads, incompleteSteps, segments, ROOT } from './check-runbooks.mjs';

// A throwaway repository: a Makefile, one script, one migration pair, one runbook dir.
function repo() {
  const root = mkdtempSync(join(tmpdir(), 'runbooks-'));
  mkdirSync(join(root, 'scripts'));
  mkdirSync(join(root, 'migrations'));
  mkdirSync(join(root, 'docs', 'runbooks'), { recursive: true });
  writeFileSync(join(root, 'Makefile'), 'migrate: ## apply\n\tgo run .\nmigrate-force:\n\techo\nVAR := 1\n');
  writeFileSync(join(root, 'scripts', 'restore.sh'), '#!/bin/sh\n');
  writeFileSync(join(root, 'migrations', '0081_x.up.sql'), '');
  writeFileSync(join(root, 'docs', 'runbooks', 'other.md'), '# other\n');
  return root;
}

function runbook(root, body) {
  const f = join(root, 'docs', 'runbooks', 'rb.md');
  writeFileSync(f, body);
  return f;
}

const GOOD = `# Rollback
<!-- runbook-steps -->
See [the other runbook](other.md) and \`scripts/restore.sh\`, migration \`migrations/0081_x\`.
Prose may say "make a backup" without naming a target.

### 1. Back up
**Run**
\`\`\`bash
NS=openrisk ./scripts/restore.sh backup.tgz && kubectl -n "$NS" get pods
make migrate-force VERSION=81
helm rollback openrisk 1 \\
  --wait
\`\`\`
**Check** — the pods are Ready.
\`\`\`text
whatever-is-printed ./not/a/command
\`\`\`
**Data loss** — none.
`;

test('a runbook whose paths, links, make targets, tools and steps all hold passes', () => {
  const root = repo();
  assert.deepEqual(checkRunbook(runbook(root, GOOD), root), []);
});

test('a dead script path fails, naming the file and line', () => {
  const root = repo();
  const p = checkRunbook(runbook(root, GOOD.replace('`scripts/restore.sh`,', '`scripts/gone.sh`,')), root);
  assert.equal(p.length, 1);
  assert.match(p[0], /rb\.md:3: cites scripts\/gone\.sh, which does not exist/);
});

test('a dead path inside a command fails too', () => {
  const root = repo();
  const p = checkRunbook(runbook(root, GOOD.replace('./scripts/restore.sh backup', './scripts/moved.sh backup')), root);
  assert.ok(p.some((l) => /cites scripts\/moved\.sh/.test(l)), p.join('\n'));
  assert.ok(p.some((l) => /runs `\.\/scripts\/moved\.sh`/.test(l)), p.join('\n'));
});

test('a dead relative link fails', () => {
  const root = repo();
  const p = checkRunbook(runbook(root, GOOD.replace('(other.md)', '(missing.md)')), root);
  assert.deepEqual(p.map((l) => l.replace(/^.*rb\.md/, 'rb.md')), ['rb.md:3: links to missing.md, which does not exist']);
});

test('a make target the Makefile does not define fails; a := variable is not a target', () => {
  const root = repo();
  const p = checkRunbook(runbook(root, GOOD.replace('make migrate-force', 'make migrate-forced')), root);
  assert.equal(p.length, 1);
  assert.match(p[0], /cites make migrate-forced/);
  const q = checkRunbook(runbook(root, GOOD.replace('make migrate-force', 'make VAR')), root);
  assert.equal(q.length, 0, 'uppercase words are make variables, not checked as targets');
});

test('a command that relies on a tool outside the repository fails', () => {
  const root = repo();
  const p = checkRunbook(runbook(root, GOOD.replace('helm rollback', 'pagerduty-cli trigger')), root);
  assert.equal(p.length, 1);
  assert.match(p[0], /runs `pagerduty-cli`/);
});

test('a numbered step without its Data loss line fails; without the marker steps are not checked', () => {
  const root = repo();
  const p = checkRunbook(runbook(root, GOOD.replace('**Data loss** — none.', '')), root);
  assert.equal(p.length, 1);
  assert.match(p[0], /step "1\. Back up" has no \*\*Data loss\*\* line/);
  assert.deepEqual(incompleteSteps(GOOD.replace('<!-- runbook-steps -->', '').replace('**Data loss** — none.', '')), []);
});

test('command heads skip assignments, continuations, comments and text blocks', () => {
  const heads = commandHeads(GOOD).map((h) => h.head);
  assert.deepEqual(heads, ['./scripts/restore.sh', 'kubectl', 'make', 'helm']);
});

test('a | or ; inside quotes does not start a new command', () => {
  assert.deepEqual(segments(`git diff a b | grep -E '(drop |rename );x' || echo "none | ok"; helm list`),
    [`git diff a b`, `grep -E '(drop |rename );x'`, `echo "none | ok"`, `helm list`]);
  const md = "```bash\nlogs x | grep -ciE 'panic|level\":\"(error|fatal)'\n```\n";
  assert.deepEqual(commandHeads(md).map((h) => h.head), ['logs', 'grep']);
});

test('commands after then/do/else and inside $(...) are checked; $( in single quotes is not', () => {
  const heads = (body) => commandHeads('```bash\n' + body + '\n```\n').map((h) => h.head);
  assert.deepEqual(heads('if true; then ssh host; fi'), ['true', 'ssh']);
  assert.deepEqual(heads('for f in a; do sudo rm x; done'), ['for', 'sudo']);
  assert.deepEqual(heads('X=$(sudo rm -rf /)'), ['sudo']);
  assert.deepEqual(heads(`export A="$(helm get values r -o json | jq -r '.a')"`), ['export', 'helm', 'jq']);
  assert.deepEqual(heads(`kubectl run x --overrides='{"command":["pg_dump","$(DATABASE_URL)"]}'`), ['kubectl']);
  const root = repo();
  const p = checkRunbook(runbook(root, GOOD + '\n```bash\nif true; then ssh host; fi\n```\n'), root);
  assert.ok(p.some((l) => /runs `ssh`/.test(l)), p.join('\n'));
});

test('a stem is accepted for a migration only, not for a script', () => {
  const root = repo();
  const p = checkRunbook(runbook(root, GOOD.replace('`scripts/restore.sh`,', '`scripts/restore`,')), root);
  assert.equal(p.length, 1);
  assert.match(p[0], /cites scripts\/restore,/);
});

test('one of the three named runbooks without its marker fails', () => {
  const root = repo();
  const f = join(root, 'docs', 'runbooks', 'rollback.md');
  writeFileSync(f, GOOD.replace('<!-- runbook-steps -->\n', ''));
  assert.deepEqual(checkRunbook(f, root).map((l) => l.replace(/^.*rollback\.md/, 'rollback.md')),
    ['rollback.md:1: has lost its <!-- runbook-steps --> marker, so its steps would not be checked']);
});

test('kubectl logs with a selector and no --tail fails (10 lines per container)', () => {
  const root = repo();
  const bad = GOOD + '\n```bash\nkubectl -n x logs -l app=a --since=24h > a.log\n```\n';
  const p = checkRunbook(runbook(root, bad), root);
  assert.equal(p.length, 1);
  assert.match(p[0], /keeps 10 lines per container/);
  assert.deepEqual(checkRunbook(runbook(root, bad.replace('--since=24h', '--since=24h --tail=-1')), root), []);
});

test('the repository runbooks pass', () => {
  const problems = runbookFiles(ROOT).flatMap((f) => checkRunbook(f, ROOT));
  assert.deepEqual(problems, []);
});
