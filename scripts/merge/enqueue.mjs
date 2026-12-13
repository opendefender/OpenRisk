#!/usr/bin/env node
// Puts a PR into the develop merge queue when, and only when, every condition of
// scripts/merge/conditions.mjs holds on its head commit (#1280, #1251, D-088).
// The merge queue then re-runs the required checks on the merged result and merges.
//
//   node scripts/merge/enqueue.mjs --pr <n> [--dry-run]
//   node scripts/merge/enqueue.mjs --all [--dry-run]      every open PR into develop
//
// Exit 0: enqueued, already queued, or (--all) done. Exit 3: refused, with every unmet
// condition printed. AUTOMERGE_ENABLED=false (the default until the owner switches it on)
// makes every PR refused.
//
// Two modes. In GitHub Actions (bot): the review is the bot's statuses (D-095) and the kill
// switch is the env var. Anywhere else (local, #1652, D-143): `/work` runs it from the
// owner's session; the review is the **Review** line of the latest report written by an
// account with write access, which must cite the head commit, and the kill switch is the
// repository variable AUTOMERGE_ENABLED, read from GitHub rather than from the session's env
// (guard-bash.sh blocks writing it from a session; the owner sets it). --all is Actions-only.

import { gql } from '../board/lib.mjs';
import { R, OWNER, REPO, rest, restAll, statuses, comments, arg, BOT_LOGIN } from '../review/gh.mjs';
import { mayEnqueue, bodyAtClaim, followUpRefs, trustedComments } from './conditions.mjs';
import { judgeAll } from './run.mjs';

const DRY = process.argv.includes('--dry-run');
const MODE = process.env.GITHUB_ACTIONS ? 'bot' : 'local';

async function enabled() {
  if (MODE === 'bot') return (process.env.AUTOMERGE_ENABLED ?? 'false').toLowerCase() === 'true';
  const v = await rest('GET', `${R}/actions/variables/AUTOMERGE_ENABLED`);
  return String(v?.value ?? 'false').toLowerCase() === 'true';
}

async function checkRuns(sha) {
  const out = {};
  let page = 1;
  for (;;) {
    const d = await rest('GET', `${R}/commits/${sha}/check-runs?per_page=100&page=${page}`);
    for (const c of d?.check_runs ?? []) {
      if (!(c.name in out)) out[c.name] = c.status === 'completed' ? c.conclusion : c.status; // newest first
    }
    if (!d || d.check_runs.length < 100) break;
    page += 1;
  }
  return out;
}

// The issue body when it was claimed (#1304), from GitHub's edit history and label timeline,
// which no agent can rewrite: only markers already there then may defer a criterion.
async function claimedBody(n) {
  const d = await gql(`query($o: String!, $r: String!, $n: Int!) { repository(owner: $o, name: $r) { issue(number: $n) {
    body
    userContentEdits(first: 100) { totalCount nodes { editedAt deletedAt diff } }
    timelineItems(itemTypes: [LABELED_EVENT], first: 100) { nodes { ... on LabeledEvent { createdAt label { name } } } }
  } } }`, { o: OWNER, r: REPO, n: Number(n) });
  const i = d.repository?.issue;
  if (!i) return null;
  return bodyAtClaim({
    body: i.body,
    edits: i.userContentEdits.nodes,
    totalEdits: i.userContentEdits.totalCount,
    labelEvents: i.timelineItems.nodes.map((e) => ({ createdAt: e.createdAt, label: e.label?.name })),
  });
}

async function facts(pr) {
  const p = await rest('GET', `${R}/pulls/${pr}`);
  if (!p) throw new Error(`PR #${pr} not found`);
  const issueNo = /\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\s+#(\d+)\b/i.exec(p.body || '')?.[1];
  const issue = issueNo ? await rest('GET', `${R}/issues/${issueNo}`) : null;
  const all = issueNo ? await comments(issueNo) : [];
  return {
    p,
    f: {
      mode: MODE,
      enabled: await enabled(),
      headSha: p.head.sha,
      // A rename counts under both names, so moving a file out of a security path still counts.
      changedFiles: MODE === 'local' ? (await restAll(`${R}/pulls/${pr}/files`)).flatMap((x) => [x.filename, x.previous_filename].filter(Boolean)) : [],
      issueLabels: (issue?.labels ?? []).map((l) => l.name),
      pr: { draft: p.draft, fork: p.head.repo?.full_name !== p.base.repo.full_name, body: p.body, baseRef: p.base.ref },
      contexts: await checkRuns(p.head.sha),
      // D-095: agent-review and Red gate count only when the bot wrote them.
      statuses: await statuses(p.head.sha, { onlyFrom: BOT_LOGIN }),
      issueBody: issue?.body ?? '',
      // Local: only reports from accounts with write access count (#1652).
      issueComments: MODE === 'local' ? trustedComments(all) : all.map((c) => c.body),
      issueBodyAtClaim: issueNo ? await claimedBody(issueNo) : null,
      followUps: Object.fromEntries(await Promise.all(followUpRefs(p.body).map(async (m) => {
        const i = await rest('GET', `${R}/issues/${m}`);
        return [m, i && !i.pull_request ? { state: i.state, body: i.body ?? '' } : { state: 'missing', body: '' }];
      }))),
    },
  };
}

async function one(pr) {
  const { p, f } = await facts(pr);
  if (p.state !== 'open') return { pr, result: 'not open' };
  const q = await gql(`query($id: ID!) { node(id: $id) { ... on PullRequest { mergeQueueEntry { state position } } } }`, { id: p.node_id });
  if (q.node?.mergeQueueEntry) return { pr, result: `already queued (${q.node.mergeQueueEntry.state}, position ${q.node.mergeQueueEntry.position})` };
  const v = mayEnqueue(f);
  if (!v.ok) return { pr, result: 'refused', reasons: v.reasons };
  if (DRY) return { pr, result: 'would enqueue' };
  // Local mode enqueues with the caller's account, the owner's (D-143 overturns D-092 here).
  // expectedHeadOid pins the commit that was judged: a push after facts() read the PR makes
  // GitHub refuse the enqueue, so an unreviewed head never enters the queue (#1330).
  await gql(`mutation($id: ID!, $sha: GitObjectID!) { enqueuePullRequest(input: { pullRequestId: $id, expectedHeadOid: $sha }) { mergeQueueEntry { position } } }`, { id: p.node_id, sha: p.head.sha });
  return { pr, result: 'enqueued' };
}

const print = (o) => {
  console.log(`#${o.pr}: ${o.result}`);
  for (const r of o.reasons ?? []) console.log(`  - ${r}`);
};

try {
  if (process.argv.includes('--all') && MODE === 'local') {
    console.error('enqueue: --all runs only in Actions; /work enqueues its own PR with --pr <n>');
    process.exit(2);
  }
  if (process.argv.includes('--all')) {
    const prs = await restAll(`${R}/pulls?state=open&base=develop`);
    const errored = await judgeAll(prs.map((p) => p.number), one);
    if (errored) {
      console.error(`enqueue: ${errored} PR(s) could not be judged; the next run retries them`);
      process.exit(1);
    }
  } else {
    const pr = Number(arg('pr'));
    if (!pr) { console.error('usage: enqueue.mjs --pr <n> | --all [--dry-run]'); process.exit(2); }
    const o = await one(pr);
    print(o);
    if (o.result === 'refused') process.exit(3);
  }
} catch (e) {
  console.error(`enqueue: ${e.message}`);
  process.exit(1);
}
