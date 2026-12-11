import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, mkdirSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { missingCitations } from './check-readme-paths.mjs';

function repo() {
  const root = mkdtempSync(join(tmpdir(), 'readme-paths-'));
  mkdirSync(join(root, 'backend/pkg/scoring'), { recursive: true });
  mkdirSync(join(root, 'docs'), { recursive: true });
  writeFileSync(join(root, 'backend/pkg/scoring/engine.go'), 'package scoring\n');
  writeFileSync(join(root, 'backend/pkg/scoring/scorer_test.go'), 'package scoring\nfunc TestCalculate(t *testing.T) {}\n');
  writeFileSync(join(root, 'docs/A.md'), '# A\n');
  return root;
}

test('a README whose citations all exist passes', () => {
  const root = repo();
  const md = [
    '[A](docs/A.md#section) and [site](https://example.com)',
    '| x | `backend/pkg/scoring/` › `scorer_test.go` (`TestCalculate`) · `backend/pkg/scoring/*.go` |',
    'Not a path: `tenant_id`, `GET /api/v1/x`, `smart_score`',
  ].join('\n');
  assert.deepEqual(missingCitations(md, root), []);
});

test('a missing path, link, relative test file or test name is reported', () => {
  const root = repo();
  const md = [
    '[B](docs/B.md)',
    '`backend/pkg/scoring/gone.go`',
    '`backend/pkg/scoring/` › `gone_test.go`',
    '`TestNobodyWroteThis`',
    '`backend/pkg/nowhere/*.go`',
  ].join('\n');
  const miss = missingCitations(md, root);
  assert.equal(miss.length, 5, miss.join('\n'));
  assert.match(miss[0], /link docs\/B\.md/);
  assert.match(miss[1], /path backend\/pkg\/scoring\/gone\.go/);
  assert.match(miss[2], /backend\/pkg\/scoring\/gone_test\.go/);
  assert.match(miss[3], /test TestNobodyWroteThis/);
  assert.match(miss[4], /backend\/pkg\/nowhere/);
});

test('a bare test file with no folder before it on the line fails', () => {
  const miss = missingCitations('`scorer_test.go`', repo());
  assert.equal(miss.length, 1);
  assert.match(miss[0], /no folder before it/);
});

test('code fences are not checked', () => {
  assert.deepEqual(missingCitations('```\n`backend/gone.go`\n```', repo()), []);
});
