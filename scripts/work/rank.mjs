// Which issue should /work take next (#1652)? Pure functions: the script filters and ranks,
// po-openrisk then picks among the first few and says why. No I/O here.

const PRIORITY = { 'priority:P0-critical': 0, 'priority:P1-high': 1, 'priority:P2-medium': 2, 'priority:P3-low': 3 };
const TIER = { 'tier:0-trust': 0, 'tier:1-product-engine': 1, 'tier:2-killer-workflow': 2, 'tier:3-ecosystem': 3, 'tier:4-ux': 4 };
const SIZE = { S: 0, M: 1, L: 2 };
const NOT_WORKABLE = ['status:in-progress', 'status:in-review', 'status:blocked', 'status:needs-refinement', 'tier:5-deferred'];

const labelsOf = (i) => (i.labels || []).map((l) => (typeof l === 'string' ? l : l.name));
const rankOf = (table, labels, missing) => Math.min(missing, ...labels.map((l) => table[l] ?? missing));

// "Blocked by #12", "Depends on #12, #13", "Requires #12" → [12, 13].
export function blockersOf(body) {
  const out = new Set();
  for (const m of String(body || '').matchAll(/(?<!\bnot\s)\b(?:blocked by|depends on|requires|after)\s+((?:#\d+[\s,and&]*)+)/gi)) {
    for (const n of m[1].matchAll(/#(\d+)/g)) out.add(Number(n[1]));
  }
  return [...out];
}

// "## Estimate\nS — …" → 'S' | 'M' | 'L' | null.
export function estimateOf(body) {
  const m = /^#{2,3}\s*Estimate\s*\n+\s*\**([SML])\b/im.exec(String(body || ''));
  return m ? m[1] : null;
}

// The issue a branch name or PR body points at: `feat/123-x` → 123; `Closes #123` → 123.
export function claimedBy({ openPrs = [], worktrees = [] }) {
  const out = new Set();
  for (const p of openPrs) {
    const b = /^[a-z]+\/(\d+)-/.exec(p.head || '');
    if (b) out.add(Number(b[1]));
    for (const m of String(p.body || '').matchAll(/\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\s+#(\d+)\b/gi)) out.add(Number(m[1]));
  }
  for (const w of worktrees) {
    const m = /OpenRisk-wt-(\d+)$/.exec(w) || /(?:^|\/)[a-z]+\/(\d+)-[^/]*$/.exec(w);
    if (m) out.add(Number(m[1]));
  }
  return out;
}

// issues: [{ number, title, body, labels, milestone: { title, due_on } | null, pull_request? }]
// openStates: { [n]: 'open' | 'closed' } for every blocker referenced
// claimed: Set<number>, exclude: number[]
// → { ranked: [{ number, title, why, ... }], skipped: [{ number, reason }] }
export function rank(issues, { openStates = {}, claimed = new Set(), exclude = [] } = {}) {
  const ranked = [];
  const skipped = [];
  for (const i of issues) {
    if (i.pull_request) continue;
    const labels = labelsOf(i);
    const skip = (reason) => skipped.push({ number: i.number, reason });
    if (exclude.includes(i.number)) { skip('excluded'); continue; }
    if (!labels.includes('status:ready')) { skip('not status:ready'); continue; }
    const bad = labels.find((l) => NOT_WORKABLE.includes(l));
    if (bad) { skip(bad); continue; }
    if (claimed.has(i.number)) { skip('claimed by an open PR or a worktree'); continue; }
    const open = blockersOf(i.body).filter((n) => n !== i.number && openStates[n] === 'open');
    if (open.length) { skip(`blocked by open ${open.map((n) => `#${n}`).join(', ')}`); continue; }
    const priority = rankOf(PRIORITY, labels, 4);
    const tier = rankOf(TIER, labels, 5);
    const size = estimateOf(i.body);
    ranked.push({
      number: i.number,
      title: i.title,
      priority,
      tier,
      size,
      milestone: i.milestone?.title ?? null,
      due: i.milestone?.due_on ?? null,
      labels,
    });
  }
  const due = (x) => (x.due ? Date.parse(x.due) : Infinity);
  ranked.sort((a, b) =>
    a.priority - b.priority
    || a.tier - b.tier
    || due(a) - due(b)
    || (SIZE[a.size] ?? 3) - (SIZE[b.size] ?? 3)
    || a.number - b.number);
  return { ranked, skipped };
}

export function line(c) {
  const p = c.priority < 4 ? `P${c.priority}` : 'P?';
  const t = c.tier < 5 ? `tier ${c.tier}` : 'tier ?';
  return `#${c.number} · ${p} · ${t} · ${c.size ?? '?'} · ${c.milestone ?? 'no milestone'}${c.due ? ` (due ${c.due.slice(0, 10)})` : ''} · ${c.title}`;
}
