// When may a PR enter the develop merge queue (#1280, #1251, ADR 0009, D-088)?
// Pure functions: the decision is a script's, never a model's. No I/O here.

export const REQUIRED_CONTEXTS = [
  'Licence gate', 'CI Status', 'Tenant Isolation Coverage Gate', 'Dependency gate',
  'E2E (chromium + Mobile Chrome)', 'Signed-off-by trailer', 'Frontend Design Tokens', 'Secret Detection',
];

// Criteria marks in the mandatory report: "**Criteria** — 1 ✅ · 2 ✅ · 3 ❌ (reason)".
// → { marks: Map<number, string> } from the most recent report comment, or null.
export function latestCriteria(commentBodies) {
  let found = null;
  for (const body of commentBodies) {
    const line = String(body || '').split('\n').find((l) => /^\s*\*\*Criteria\*\*/.test(l));
    if (!line) continue;
    const marks = new Map();
    for (const m of line.matchAll(/(\d+)[a-z]?\s*(✅|❌|🟡|⏳|🔧|⚠️)/gu)) marks.set(Number(m[1]), m[2]);
    if (marks.size) found = marks;
  }
  return found;
}

// A criterion that can only be checked once the change is on develop (a measurement a day
// after, a run on the next release) ends with `(after merge)` in the issue (#1304). It does
// not hold the merge, under three conditions that keep an agent from exempting itself:
// - the marker ends the line, so prose that mentions it does not count;
// - the same line, marker included, was already in the issue body when the issue was first
//   set `status:in-progress` (read from GitHub's edit history by enqueue.mjs), so a marker
//   added or a criterion reworded during the work still holds the merge;
// - at least one criterion stays unmarked, and the PR names an open follow-up issue
//   (`After merge: #<m>`) that stays open until the criterion is met, because `Closes #<n>`
//   closes the issue itself on merge.
const AFTER_MERGE = /\((?:after merge|après (?:le )?merge)\)\s*$/i;

// Numbered acceptance criteria of the issue body → { count, afterMerge: Map<number, line> }.
export function criteriaOf(issueBody) {
  const lines = String(issueBody || '').split('\n');
  let inSection = false;
  let max = 0;
  const afterMerge = new Map();
  for (const raw of lines) {
    const l = raw.trimEnd();
    if (/^#{2,3}\s/.test(l)) inSection = /^#{2,3}\s+(acceptance criteria|critères? d['’]acceptation)/i.test(l);
    else if (inSection) {
      const m = /^(\d+)[.)]\s+\S/.exec(l);
      if (m) {
        max = Math.max(max, Number(m[1]));
        if (AFTER_MERGE.test(l)) afterMerge.set(Number(m[1]), l);
      }
    }
  }
  return { count: max, afterMerge };
}

// Criteria that may skip the ✅ check: marked now, and marked with the very same line when
// the issue was claimed. No body at claim (unknown, or a revision deleted) → none.
export function exemptCriteria(issueBody, issueBodyAtClaim) {
  const now = criteriaOf(issueBody).afterMerge;
  if (issueBodyAtClaim == null) return new Set();
  const then = criteriaOf(issueBodyAtClaim).afterMerge;
  return new Set([...now].filter(([i, line]) => then.get(i) === line).map(([i]) => i));
}

// The issue body as it stood when `status:in-progress` was first added, from GitHub's own
// history: `labelEvents` [{ createdAt, label }] oldest first, `edits` [{ editedAt, diff }]
// newest first (the oldest one is the original body), `totalEdits` their real count.
// Anything incomplete → null, which exempts nothing.
export function bodyAtClaim({ body, edits, totalEdits, labelEvents }) {
  const events = labelEvents || [];
  // A label deleted since leaves events with no name: the anchor could have been moved by
  // deleting and recreating `status:in-progress`, so the history is not trusted.
  if (events.some((e) => !e?.label)) return null;
  const claim = events.find((e) => e.label === 'status:in-progress')?.createdAt;
  if (!claim) return null;
  if (!totalEdits) return body ?? null;
  // Newest first, so the first revision strictly before the claim is the one in force, even
  // when older pages were not read. An edit in the same second as the claim does not count
  // as before it. Not found in a partial read, or deleted → unknown.
  const at = (edits || []).find((e) => Date.parse(e.editedAt) < Date.parse(claim));
  if (!at || at.deletedAt) return null;
  return at.diff ?? null;
}

// `After merge: #<m>` lines of the PR body → [m, …].
export function followUpRefs(prBody) {
  return [...String(prBody || '').matchAll(/^\s*After merge:\s*#(\d+)\b/gim)].map((m) => Number(m[1]));
}

// Every issue the PR body closes (`Closes`, `Fixes`, `Resolves` #n) → [n, …].
export function closingRefs(prBody) {
  return [...String(prBody || '').matchAll(/\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\s+#(\d+)\b/gi)].map((m) => Number(m[1]));
}

// Comments written by the account that enqueues (#1652). D-147 trusts the owner's own
// session; a comment from anyone else, a read-only collaborator included, counts for nothing.
export const trustedComments = (comments, login) =>
  (comments || []).filter((c) => login && c?.user?.login === login).map((c) => c.body);

// Paths that may skip devsecops: prose, images and translations only (docs/openapi.yaml
// and mockups are not prose). Everything else needs its PASS
// (an allowlist, so a new directory is security until said otherwise).
export const NON_SECURITY_PATHS = /^(docs\/.*\.(md|png|jpe?g|svg)$|frontend\/src\/locales\/|\.claude\/agent-memory\/|(?!CLAUDE\.md$)[^/]+\.md$)/;
export const isSecurityPath = (f) => !NON_SECURITY_PATHS.test(f);
// The merge gate itself and the rules around it: never enqueued from a session; the owner
// merges such a PR by hand, so a PR cannot judge itself with its own copy of the gate.
export const GATE_PATHS = /^(scripts\/(merge|review|board)\/|\.claude\/(hooks|settings[^/]*)(\/|$)|\.github\/)/;
// Labels that need devsecops whatever the paths (CLAUDE.md loop step 5).
export const SECURITY_LABELS = ['area:backend', 'area:infra', 'type:security'];

// The local review verdicts of the latest **Review** line (#1652, D-147). Used when /work
// enqueues from the owner's session, where the bot statuses of the deleted review workflows
// never come. Each verdict must cite the head commit it read, so a later push is unreviewed.
//   "**Review** — code-reviewer PASS (abc1234def56) · devsecops PASS (abc1234def56)"
//   "**Review** — code-reviewer PASS (abc1234def56) · devsecops not needed (docs only)"
// A citation is at least 12 hex characters, so grinding a matching commit is out of reach.
// → reasons: string[] (empty when the review covers headSha).
export function localReviewReasons(commentBodies, headSha, changedFiles = [], labels = []) {
  let line = null;
  for (const body of commentBodies || []) {
    const l = String(body || '').split('\n').find((x) => /^\s*\*\*Review\*\*/.test(x));
    if (l) line = l;
  }
  if (!line) return ['no progress report with a **Review** line on the issue'];
  const reasons = [];
  if (/\b(BLOCK|BLOCKED|FAIL|FAILED)\b/i.test(line)) reasons.push(`the latest review is not a pass: ${line.trim()}`);
  const sha = String(headSha || '').toLowerCase();
  const cites = (who) => {
    const m = new RegExp(`${who}\\s+PASS\\s*\\(([0-9a-f]{12,40})\\)`, 'i').exec(line);
    return m && sha.startsWith(m[1].toLowerCase());
  };
  if (!cites('code-reviewer')) reasons.push(`code-reviewer PASS on the head commit ${sha.slice(0, 12)} is missing from the latest **Review** line`);
  const gate = (changedFiles || []).filter((f) => GATE_PATHS.test(f));
  if (gate.length) reasons.push(`the PR changes the merge gate or its rules (${gate.slice(0, 3).join(', ')}${gate.length > 3 ? ', …' : ''}): the owner merges it by hand`);
  const security = (changedFiles || []).filter(isSecurityPath);
  const label = (labels || []).find((l) => SECURITY_LABELS.includes(l));
  if ((security.length || label) && !cites('devsecops')) {
    const why = label ? `the issue carries ${label}` : `the PR changes ${security.slice(0, 3).join(', ')}${security.length > 3 ? ', …' : ''}`;
    reasons.push(`devsecops PASS on ${sha.slice(0, 12)} is required: ${why}`);
  }
  return reasons;
}

// The highest numbered criterion (kept for callers that only need the count).
export function criteriaCount(issueBody) {
  return criteriaOf(issueBody).count;
}

// facts = {
//   pr: { draft, fork, body, baseRef }, contexts: { name: 'success'|... },
//   statuses: { context: state }, issueBody, issueComments: [bodies], enabled: boolean,
//   issueBodyAtClaim: string | null,      body when status:in-progress was first set
//   followUps: { [issueNumber]: { state: 'open' | 'closed' | 'missing', body } }   named by `After merge: #m`
//   mode: 'bot' | 'local',                 local (#1652): the review comes from the report, not statuses
//   headSha, changedFiles: [paths], issueLabels: [names]   local mode only
// }
// → { ok: boolean, reasons: string[] } — reasons lists every unmet condition.
export function mayEnqueue(f) {
  const reasons = [];
  if (!f.enabled) reasons.push('automatic merging is switched off (AUTOMERGE_ENABLED=false)');
  if (f.pr.fork) reasons.push('the PR comes from a fork: never merged automatically');
  if (f.pr.draft) reasons.push('the PR is a draft');
  if (f.pr.baseRef !== 'develop') reasons.push(`the PR targets ${f.pr.baseRef}, not develop`);
  if (!/\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\s+#\d+\b/i.test(f.pr.body || '')) reasons.push('the PR body has no `Closes #<n>`');

  for (const c of REQUIRED_CONTEXTS) {
    const s = f.contexts[c];
    if (s !== 'success' && s !== 'skipped') reasons.push(`required check "${c}" is ${s || 'missing'}`);
  }
  if (f.mode === 'local') {
    // D-147: the owner's session enqueues; the local review verdicts stand in for the bot's.
    // Not enforced here: Risk class and Red gate, whose workflows were deleted (2026-11-06).
    // The devsecops floor on security paths and labels stands in for the red-class review.
    reasons.push(...localReviewReasons(f.issueComments, f.headSha, f.changedFiles, f.issueLabels));
  } else {
    const review = f.statuses['agent-review'];
    if (review !== 'success') reasons.push(`agent-review is ${review || 'missing'} (#1271)`);
    const risk = f.contexts['Risk class'];
    const red = f.statuses['Red gate'];
    if (risk !== 'success') reasons.push(`Risk class is ${risk || 'missing'} (#1250)`);
    if (red !== 'success') reasons.push(`Red gate is ${red || 'missing'}: a red-class PR needs the stricter review`);
  }

  const { count: n, afterMerge } = criteriaOf(f.issueBody);
  const exempt = exemptCriteria(f.issueBody, f.issueBodyAtClaim);
  const marks = latestCriteria(f.issueComments || []);
  if (!n) reasons.push('the issue has no numbered acceptance criteria');
  else if (!marks) reasons.push('no progress report with a **Criteria** line on the issue');
  else {
    const notDone = [];
    const deferred = [];
    for (let i = 1; i <= n; i++) {
      if (marks.get(i) === '✅') continue;
      if (exempt.has(i)) { deferred.push(i); continue; }
      const late = afterMerge.has(i) ? ' (marked after merge only after the issue was claimed: does not count)' : '';
      notDone.push(`${i} ${marks.get(i) || 'missing'}${late}`);
    }
    if (notDone.length) reasons.push(`acceptance criteria not all ✅ in the latest report: ${notDone.join(', ')}`);
    if (exempt.size >= n) reasons.push('every criterion is marked (after merge): at least one must be proven before the merge');
    else if (deferred.length) {
      // A follow-up is an open issue the merge does not close, and whose body names the issue
      // it follows (`#<n>`), so an unrelated open issue does not stand in for it.
      const closes = closingRefs(f.pr.body);
      const main = closes[0];
      const open = followUpRefs(f.pr.body).filter((m) => {
        const u = f.followUps?.[m];
        return !closes.includes(m) && u?.state === 'open' && new RegExp(`#${main}\\b`).test(u.body || '');
      });
      if (!open.length) reasons.push(`criteria ${deferred.join(', ')} are left for after the merge, but the PR names no open follow-up issue that refers to #${main} (\`After merge: #<m>\` in its body)`);
    }
  }
  return { ok: reasons.length === 0, reasons };
}
