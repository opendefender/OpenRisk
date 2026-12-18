#!/usr/bin/env node
// Lists the issues /work may take next, best first (#1652). po-openrisk picks among them.
//
//   node scripts/work/next.mjs [--limit 5] [--exclude <n>] [--json]
//
// Read-only: it changes nothing on GitHub. Excluded: not status:ready, in progress, in
// review, blocked, tier:5-deferred, claimed by an open PR or a local worktree, or blocked
// by an open issue named in the body ("Blocked by #n", "Depends on #n").

import { execFileSync } from 'node:child_process';
import { R, rest, restAll, arg } from '../review/gh.mjs';
import { rank, blockersOf, claimedBy, line } from './rank.mjs';

const limit = Number(arg('limit') || 5);
const exclude = (arg('exclude') || '').split(',').filter(Boolean).map(Number);

function worktrees() {
  try {
    return execFileSync('git', ['worktree', 'list', '--porcelain'], { encoding: 'utf8' })
      .split('\n').filter((l) => l.startsWith('worktree ') || l.startsWith('branch '))
      .map((l) => l.replace(/^(worktree|branch) (refs\/heads\/)?/, ''));
  } catch {
    return [];
  }
}

try {
  const issues = await restAll(`${R}/issues?state=open&labels=${encodeURIComponent('status:ready')}`);
  const prs = await restAll(`${R}/pulls?state=open`);
  const claimed = claimedBy({ openPrs: prs.map((p) => ({ head: p.head?.ref, body: p.body })), worktrees: worktrees() });
  const refs = [...new Set(issues.flatMap((i) => blockersOf(i.body)))];
  const openStates = {};
  for (const n of refs) openStates[n] = (await rest('GET', `${R}/issues/${n}`))?.state ?? 'missing';
  const { ranked, skipped } = rank(issues, { openStates, claimed, exclude });
  const top = ranked.slice(0, limit);
  if (process.argv.includes('--json')) {
    console.log(JSON.stringify({ candidates: top, skipped }, null, 2));
  } else if (!top.length) {
    console.log('no workable issue: nothing is status:ready, unclaimed and unblocked');
    for (const s of skipped) console.log(`  skipped #${s.number}: ${s.reason}`);
  } else {
    for (const c of top) console.log(line(c));
    console.log(`(${ranked.length} workable, ${skipped.length} skipped)`);
  }
} catch (e) {
  console.error(`next: ${e.message}`);
  process.exit(1);
}
