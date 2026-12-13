import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mayEnqueue, latestCriteria, criteriaCount, criteriaOf, exemptCriteria, followUpRefs, closingRefs, bodyAtClaim, REQUIRED_CONTEXTS, localReviewReasons, trustedComments, isSecurityPath, GATE_PATHS } from './conditions.mjs';

const ISSUE = '## Problem\n\nx\n\n## Acceptance criteria\n\n1. a\n2. b\n3. c\n\n## Definition of Done\n\nd\n';
const REPORT = '### backend-go — 2026-11-05\n**Done** — x\n**Criteria** — 1 ✅ · 2 ✅ · 3 ✅\n**Next** — none';
const green = () => ({
  enabled: true,
  pr: { draft: false, fork: false, body: 'Closes #42', baseRef: 'develop' },
  contexts: { ...Object.fromEntries(REQUIRED_CONTEXTS.map((c) => [c, 'success'])), 'Risk class': 'success' },
  statuses: { 'agent-review': 'success', 'Red gate': 'success' },
  issueBody: ISSUE,
  issueComments: [REPORT],
});

test('every condition met → may enqueue', () => {
  assert.deepEqual(mayEnqueue(green()), { ok: true, reasons: [] });
});

test('one fixture per refusal', () => {
  const cases = [
    ['kill switch', (f) => { f.enabled = false; }, /switched off/],
    ['fork', (f) => { f.pr.fork = true; }, /fork/],
    ['draft', (f) => { f.pr.draft = true; }, /draft/],
    ['wrong base', (f) => { f.pr.baseRef = 'master'; }, /targets master/],
    ['no closing ref', (f) => { f.pr.body = 'Refs #42'; }, /Closes/],
    ['a required check failing', (f) => { f.contexts['CI Status'] = 'failure'; }, /CI Status" is failure/],
    ['a required check missing', (f) => { delete f.contexts['Secret Detection']; }, /Secret Detection" is missing/],
    ['agent-review pending', (f) => { f.statuses['agent-review'] = 'pending'; }, /agent-review is pending/],
    ['risk class failed', (f) => { f.contexts['Risk class'] = 'failure'; }, /Risk class is failure/],
    ['red gate pending', (f) => { f.statuses['Red gate'] = 'pending'; }, /Red gate is pending/],
    ['a criterion not ✅', (f) => { f.issueComments = ['**Criteria** — 1 ✅ · 2 ❌ (x) · 3 ✅']; }, /2 ❌/],
    ['a criterion not reported', (f) => { f.issueComments = ['**Criteria** — 1 ✅ · 2 ✅']; }, /3 missing/],
    ['no report', (f) => { f.issueComments = ['just a comment']; }, /no progress report/],
    ['no numbered criteria', (f) => { f.issueBody = '## Problem\nx\n'; }, /no numbered/],
  ];
  for (const [name, mutate, re] of cases) {
    const f = green();
    mutate(f);
    const r = mayEnqueue(f);
    assert.equal(r.ok, false, name);
    assert.match(r.reasons.join(' | '), re, name);
  }
});

test('the latest report wins; skipped required checks count as passing', () => {
  const f = green();
  f.issueComments = ['**Criteria** — 1 ❌ · 2 ❌ · 3 ❌', REPORT];
  f.contexts['Frontend Design Tokens'] = 'skipped';
  assert.equal(mayEnqueue(f).ok, true);
});

test('criteria parsing: count and marks', () => {
  assert.equal(criteriaCount(ISSUE), 3);
  assert.equal(criteriaCount("## Critères d'acceptation\n1. a\n2) b\n   3. nested is ignored\n"), 2);
  assert.deepEqual([...latestCriteria(['**Criteria** — 1 ✅ · 2 🟡 · 3 ⏳']).entries()], [[1, '✅'], [2, '🟡'], [3, '⏳']]);
  assert.equal(latestCriteria(['nothing']), null);
});

// #1304: (after merge) criteria.
const body = (third, heading = '## Acceptance criteria') => `## Problem\n\nx\n\n${heading}\n\n1. a\n2. b\n3. ${third}\n\n## Definition of Done\n\nd\n`;
const DEFERRED = 'measured a day later (after merge)';
const deferredPr = () => {
  const f = green();
  f.issueBody = body(DEFERRED);
  f.issueBodyAtClaim = body(DEFERRED);
  f.issueComments = ['**Criteria** — 1 ✅ · 2 ✅ · 3 ⏳'];
  f.pr.body = 'Closes #42\n\nAfter merge: #77\n';
  f.followUps = { 77: { state: 'open', body: 'Measure the change of #42 a day after the merge.' } };
  return f;
};

test('after merge: a criterion marked at claim time does not hold the merge; the others still do', () => {
  assert.deepEqual(mayEnqueue(deferredPr()), { ok: true, reasons: [] });
  const f = deferredPr();
  f.issueComments = ['**Criteria** — 1 ✅ · 2 ❌ · 3 ⏳'];
  assert.match(mayEnqueue(f).reasons.join(), /2 ❌/);
  const g = deferredPr();
  g.issueComments = ['**Criteria** — 1 ✅ · 3 ⏳'];
  assert.match(mayEnqueue(g).reasons.join(), /2 missing/);
});

test('after merge: the French spellings count, through mayEnqueue', () => {
  for (const mark of ['(après merge)', '(après le merge)', '(After Merge)']) {
    const f = deferredPr();
    f.issueBody = f.issueBodyAtClaim = body(`mesuré le lendemain ${mark}`, "## Critères d'acceptation");
    assert.equal(mayEnqueue(f).ok, true, mark);
  }
});

test('after merge: a marker added after the claim, or a criterion reworded, still holds the merge', () => {
  const added = deferredPr();
  added.issueBodyAtClaim = body('measured a day later');
  assert.match(mayEnqueue(added).reasons.join(), /3 ⏳ \(marked after merge only after the issue was claimed/);
  const reworded = deferredPr();
  reworded.issueBody = body('something easier (after merge)');
  assert.match(mayEnqueue(reworded).reasons.join(), /3 ⏳/);
  const unknown = deferredPr();
  unknown.issueBodyAtClaim = null;
  assert.equal(mayEnqueue(unknown).ok, false);
});

test('after merge: the marker must end the line', () => {
  const f = deferredPr();
  f.issueBody = f.issueBodyAtClaim = body('the (after merge) path must not be accepted');
  assert.match(mayEnqueue(f).reasons.join(), /3 ⏳/);
  assert.equal(criteriaOf(body('x (after merge)  ')).afterMerge.size, 1, 'trailing spaces are fine');
});

test('after merge: every criterion marked → refused', () => {
  const all = '## Acceptance criteria\n\n1. a (after merge)\n2. b (after merge)\n';
  const f = deferredPr();
  f.issueBody = f.issueBodyAtClaim = all;
  f.issueComments = ['**Criteria** — 1 ⏳ · 2 ⏳'];
  assert.match(mayEnqueue(f).reasons.join(), /every criterion is marked/);
});

test('after merge: a deferred criterion needs an open follow-up issue named in the PR', () => {
  const none = deferredPr();
  none.pr.body = 'Closes #42';
  assert.match(mayEnqueue(none).reasons.join(), /names no open follow-up issue/);
  const closed = deferredPr();
  closed.followUps = { 77: { state: 'closed', body: 'Follows #42' } };
  assert.match(mayEnqueue(closed).reasons.join(), /names no open follow-up issue/);
  const self = deferredPr();
  self.pr.body = 'Closes #42\n\nAfter merge: #42\n';
  self.followUps = { 42: { state: 'open', body: 'Follows #42' } };
  assert.match(mayEnqueue(self).reasons.join(), /names no open follow-up issue/);
  const alsoClosed = deferredPr();
  alsoClosed.pr.body = 'Closes #42, closes #77\n\nAfter merge: #77\n';
  assert.match(mayEnqueue(alsoClosed).reasons.join(), /names no open follow-up issue/, 'any closed ref is excluded');
  const unrelated = deferredPr();
  unrelated.followUps = { 77: { state: 'open', body: 'An epic about #420' } };
  assert.match(mayEnqueue(unrelated).reasons.join(), /refers to #42/, 'the follow-up must name the issue it follows');
  assert.deepEqual(closingRefs('Closes #1, fixes #2 and Resolved #3; refs #4'), [1, 2, 3]);
  const done = deferredPr();
  done.pr.body = 'Closes #42';
  done.issueComments = ['**Criteria** — 1 ✅ · 2 ✅ · 3 ✅'];
  assert.equal(mayEnqueue(done).ok, true, 'met before merge: no follow-up needed');
  assert.deepEqual(followUpRefs('Closes #1\nAfter merge: #9\n after merge: #10 and more'), [9, 10]);
});

test('bodyAtClaim: the revision in force when status:in-progress was first added', () => {
  const labelEvents = [
    { createdAt: '2026-11-01T10:00:00Z', label: 'type:feature' },
    { createdAt: '2026-11-02T10:00:00Z', label: 'status:in-progress' },
    { createdAt: '2026-11-03T10:00:00Z', label: 'status:in-progress' },
  ];
  const edits = [
    { editedAt: '2026-11-04T09:00:00Z', diff: 'v3 (marker added during the work)' },
    { editedAt: '2026-11-01T12:00:00Z', diff: 'v2' },
    { editedAt: '2026-11-01T09:00:00Z', diff: 'v1 original' },
  ];
  assert.equal(bodyAtClaim({ body: 'v3', edits, totalEdits: 3, labelEvents }), 'v2');
  assert.equal(bodyAtClaim({ body: 'only', edits: [], totalEdits: 0, labelEvents }), 'only', 'never edited');
  assert.equal(bodyAtClaim({ body: 'v3', edits: edits.slice(0, 2), totalEdits: 3, labelEvents }), 'v2', 'a later page is not needed when found');
  assert.equal(bodyAtClaim({ body: 'v3', edits: edits.slice(0, 1), totalEdits: 3, labelEvents }), null, 'history not fully read');
  assert.equal(bodyAtClaim({ body: 'v3', edits, totalEdits: 3, labelEvents: labelEvents.slice(0, 1) }), null, 'never claimed');
  const deleted = [{ editedAt: '2026-11-04T09:00:00Z', diff: 'v3' }, { editedAt: '2026-11-01T12:00:00Z', diff: null }];
  assert.equal(bodyAtClaim({ body: 'v3', edits: deleted, totalEdits: 2, labelEvents }), null, 'revision deleted');
  const marked = [{ editedAt: '2026-11-01T12:00:00Z', deletedAt: '2026-11-04T00:00:00Z', diff: 'v2' }];
  assert.equal(bodyAtClaim({ body: 'v3', edits: marked, totalEdits: 1, labelEvents }), null, 'revision marked deleted');
  const tie = [{ editedAt: '2026-11-02T10:00:00Z', diff: 'same second' }, ...edits.slice(1)];
  assert.equal(bodyAtClaim({ body: 'x', edits: tie, totalEdits: 3, labelEvents }), 'v2', 'an edit in the claim second is not before it');
  const relabelled = [{ createdAt: '2026-11-01T10:00:00Z', label: null }, ...labelEvents];
  assert.equal(bodyAtClaim({ body: 'v3', edits, totalEdits: 3, labelEvents: relabelled }), null, 'a deleted label makes the anchor untrusted');
});

test('exemptCriteria: same number and same line at claim time only', () => {
  assert.deepEqual([...exemptCriteria(body(DEFERRED), body(DEFERRED))], [3]);
  assert.deepEqual([...exemptCriteria(body(DEFERRED), body('other (after merge)'))], []);
  assert.deepEqual([...exemptCriteria(body(DEFERRED), null)], []);
});

// Local mode (#1652, D-147): /work enqueues from the owner's session.
const HEAD = 'abc1234def5678900000000000000000000000ab';
const C = 'abc1234def56';
const rev = (line) => [`${REPORT}\n**Review** — ${line}`];
const localGreen = () => ({
  ...green(),
  mode: 'local',
  statuses: {},
  contexts: Object.fromEntries(REQUIRED_CONTEXTS.map((c) => [c, 'success'])),
  headSha: HEAD,
  changedFiles: ['docs/guide.md'],
  issueLabels: ['type:docs', 'area:docs'],
  issueComments: rev(`code-reviewer PASS (${C}) · devsecops not needed (docs only)`),
});

test('local mode: the report review stands in for the bot statuses', () => {
  assert.deepEqual(mayEnqueue(localGreen()), { ok: true, reasons: [] });
});

test('local mode: one fixture per refusal', () => {
  const cases = [
    ['kill switch', (f) => { f.enabled = false; }, /switched off/],
    ['no review line', (f) => { f.issueComments = [REPORT]; }, /no progress report with a \*\*Review\*\*/],
    ['review blocked', (f) => { f.issueComments = rev(`code-reviewer BLOCK (${C})`); }, /not a pass/],
    ['lowercase blocked', (f) => { f.issueComments = rev(`code-reviewer PASS (${C}) · devsecops blocked (${C})`); }, /not a pass/],
    ['review of an older head', (f) => { f.issueComments = rev('code-reviewer PASS (111111111111)'); }, /head commit abc1234def56/],
    ['a 7-character citation', (f) => { f.issueComments = rev('code-reviewer PASS (abc1234)'); }, /head commit abc1234def56/],
    ['review with no sha', (f) => { f.issueComments = rev('code-reviewer PASS'); }, /head commit/],
    ['backend path without devsecops', (f) => { f.changedFiles = ['internal/api/http/x.go']; }, /devsecops PASS on abc1234def56 is required/],
    ['security label without devsecops', (f) => { f.issueLabels = ['area:infra']; }, /carries area:infra/],
    ['devsecops failed', (f) => { f.changedFiles = ['cmd/server/main.go']; f.issueComments = rev(`code-reviewer PASS (${C}) · devsecops FAIL (${C})`); }, /not a pass/],
    ['the gate changes itself', (f) => { f.changedFiles = ['scripts/merge/conditions.mjs']; f.issueComments = rev(`code-reviewer PASS (${C}) · devsecops PASS (${C})`); }, /owner merges it by hand/],
    ['a required check failing', (f) => { f.contexts['CI Status'] = 'failure'; }, /CI Status" is failure/],
  ];
  for (const [name, mutate, re] of cases) {
    const f = localGreen();
    mutate(f);
    const v = mayEnqueue(f);
    assert.equal(v.ok, false, name);
    assert.match(v.reasons.join('\n'), re, name);
  }
});

test('local mode: the latest review line wins; a security change passes with devsecops on the head', () => {
  const f = localGreen();
  f.changedFiles = ['internal/x.go', 'frontend/src/features/a.tsx'];
  f.issueLabels = ['area:backend'];
  f.issueComments = [...rev('code-reviewer BLOCK (111111111111)'), ...rev(`code-reviewer PASS (${HEAD}) · devsecops PASS (${C.toUpperCase()})`)];
  assert.deepEqual(mayEnqueue(f), { ok: true, reasons: [] });
});

test('security paths are an allowlist of prose and translations', () => {
  for (const p of ['docs/a.md', 'docs/adr/0014.md', 'docs/img/x.png', 'README.md', 'ROADMAP.md', 'frontend/src/locales/fr.json', '.claude/agent-memory/x/MEMORY.md']) assert.equal(isSecurityPath(p), false, p);
  for (const p of ['CLAUDE.md', 'agent/main.go', 'Dockerfile', 'package.json', 'frontend/src/features/auth/x.tsx', '.claude/skills/work/SKILL.md', 'install.sh', 'scripts/work/next.mjs', 'docs', 'docs/openapi.yaml', 'docs/mockups/a.html']) assert.equal(isSecurityPath(p), true, p);
  for (const p of ['scripts/merge/enqueue.mjs', 'scripts/review/gh.mjs', 'scripts/board/lib.mjs', '.claude/hooks/guard-bash.sh', '.claude/settings.json', '.claude/settings.local.json', '.github/workflows/ci.yml']) assert.match(p, GATE_PATHS, p);
  assert.doesNotMatch('scripts/work/next.mjs', GATE_PATHS);
});

test('trustedComments keeps only the enqueuing account', () => {
  const all = [
    { user: { login: 'owner' }, author_association: 'OWNER', body: 'a' },
    { user: { login: 'reader' }, author_association: 'COLLABORATOR', body: 'forged' },
    { user: { login: 'owner' }, author_association: 'OWNER', body: 'c' },
  ];
  assert.deepEqual(trustedComments(all, 'owner'), ['a', 'c']);
  assert.deepEqual(trustedComments(all, undefined), [], 'unknown caller trusts nobody');
});
