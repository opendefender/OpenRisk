import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { parseSteps, stepScript } from './runbook-steps.mjs';
import { ROOT } from './check-runbooks.mjs';

const MD = `# Runbook
\`\`\`bash
export A=1
\`\`\`
## Before you start
\`\`\`bash
export B=2
\`\`\`
### 1. One
**Run**
\`\`\`bash
echo one
\`\`\`
\`\`\`text
### 9. not a heading inside a block
\`\`\`
### 2. Two
\`\`\`bash
echo two
\`\`\`
## Path C
### C1. Not numbered
\`\`\`bash
echo c1
\`\`\`
### 3. Three
\`\`\`sh
echo three-sh-is-not-bash
\`\`\`
`;

test('ranges parse; a reversed or bad range is refused', () => {
  assert.deepEqual(parseSteps('1-3,5'), [1, 2, 3, 5]);
  assert.throws(() => parseSteps('3-1'));
  assert.throws(() => parseSteps('x'));
});

test('the preamble and the chosen steps, in order, bash blocks only', () => {
  const s = stepScript(MD, [1, 3]);
  assert.match(s, /export A=1\nexport B=2/);
  assert.match(s, /# ---- 1\. One\necho one/);
  assert.doesNotMatch(s, /echo two|echo c1|three-sh|not a heading/);
});

test('a step the runbook does not have is an error', () => {
  assert.throws(() => stepScript(MD, [1, 4]), /no step 4/);
});

test('the rollback runbook yields steps 1 to 7 with the force before the rollback', () => {
  const s = stepScript(readFileSync(join(ROOT, 'docs/runbooks/rollback.md'), 'utf8'), parseSteps('1-7'));
  const force = s.indexOf('migrate force');
  const rollback = s.indexOf('helm -n "$HELM_NS" rollback');
  assert.ok(force > 0 && rollback > force, 'step 5 must come before step 6');
  assert.doesNotMatch(s, /gh issue create/, 'step 8 is not part of 1-7');
});
