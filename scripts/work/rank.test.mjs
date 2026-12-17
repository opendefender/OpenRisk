import { test } from 'node:test';
import assert from 'node:assert/strict';
import { rank, blockersOf, estimateOf, claimedBy, line } from './rank.mjs';

const issue = (number, labels, body = '## Estimate\nM — x', milestone = null) => ({
  number, title: `issue ${number}`, body, labels: labels.map((name) => ({ name })), milestone,
});
const READY = ['status:ready', 'priority:P2-medium', 'tier:1-product-engine'];

test('each exclusion is reported with its reason', () => {
  const issues = [
    issue(1, ['priority:P1-high']),
    issue(2, [...READY, 'status:in-progress']),
    issue(3, [...READY, 'status:blocked']),
    issue(4, ['status:ready', 'priority:P1-high', 'tier:5-deferred']),
    issue(5, READY),
    issue(6, READY, 'Blocked by #99\n## Estimate\nS'),
    issue(7, READY),
    issue(8, READY),
    { ...issue(9, READY), pull_request: {} },
  ];
  const { ranked, skipped } = rank(issues, { openStates: { 99: 'open' }, claimed: new Set([5]), exclude: [7] });
  assert.deepEqual(ranked.map((c) => c.number), [8]);
  assert.deepEqual(Object.fromEntries(skipped.map((s) => [s.number, s.reason])), {
    1: 'not status:ready',
    2: 'status:in-progress',
    3: 'status:blocked',
    4: 'tier:5-deferred',
    5: 'claimed by an open PR or a worktree',
    6: 'blocked by open #99',
    7: 'excluded',
  });
});

test('a closed blocker no longer blocks', () => {
  const { ranked } = rank([issue(6, READY, 'Depends on #99, #98')], { openStates: { 99: 'closed', 98: 'closed' } });
  assert.deepEqual(ranked.map((c) => c.number), [6]);
});

test('ranking: priority, then tier, then milestone due date, then size, then age', () => {
  const soon = { title: 'soon', due_on: '2026-12-20T00:00:00Z' };
  const later = { title: 'later', due_on: '2027-02-01T00:00:00Z' };
  const issues = [
    issue(10, ['status:ready', 'priority:P2-medium', 'tier:0-trust']),
    issue(11, ['status:ready', 'priority:P1-high', 'tier:3-ecosystem']),
    issue(12, ['status:ready', 'priority:P1-high', 'tier:0-trust'], '## Estimate\nL', later),
    issue(13, ['status:ready', 'priority:P1-high', 'tier:0-trust'], '## Estimate\nL', soon),
    issue(14, ['status:ready', 'priority:P1-high', 'tier:0-trust'], '## Estimate\nS', soon),
    issue(15, ['status:ready', 'priority:P0-critical', 'tier:4-ux']),
    issue(16, ['status:ready']),
    issue(9, ['status:ready', 'priority:P1-high', 'tier:0-trust'], '## Estimate\nS', soon),
  ];
  assert.deepEqual(rank(issues).ranked.map((c) => c.number), [15, 9, 14, 13, 12, 11, 10, 16]);
});

test('blockersOf, estimateOf, claimedBy, line', () => {
  assert.deepEqual(blockersOf('Blocked by #1 and #2. Depends on #3, #4\nrequires #5. refs #6'), [1, 2, 3, 4, 5]);
  assert.deepEqual(blockersOf('This is not blocked by #7. After merge: #8'), []);
  assert.equal(estimateOf('## Estimate\n\n**S** — small'), 'S');
  assert.equal(estimateOf('## Estimate\nL'), 'L');
  assert.equal(estimateOf('no estimate'), null);
  const c = claimedBy({
    openPrs: [{ head: 'feat/101-x', body: '' }, { head: 'whatever', body: 'Closes #102' }],
    worktrees: ['/home/a/OpenRisk-wt-103', 'fix/104-y', '/home/a/OpenRisk'],
  });
  assert.deepEqual([...c].sort(), [101, 102, 103, 104]);
  const [only] = rank([issue(20, ['status:ready', 'priority:P1-high', 'tier:0-trust'], '## Estimate\nS', { title: 'v1', due_on: '2026-12-20T00:00:00Z' })]).ranked;
  assert.equal(line(only), '#20 · P1 · tier 0 · S · v1 (due 2026-12-20) · issue 20');
});
