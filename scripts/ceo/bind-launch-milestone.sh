#!/usr/bin/env bash
# Apply D-152 (docs/DECISIONS.md): bind milestone "v1.0 — Launch" to its critical path.
# Dry run by default: prints what would change. Pass --apply to edit issues.
# Nothing is closed. Every change is reversible by setting the milestone back.
set -euo pipefail

REPO="opendefender/OpenRisk"
LAUNCH_MS="v1.0 — Launch"
AFTER_MS="Phase 1 — Adoption et pilotes"
APPLY=0
[[ "${1:-}" == "--apply" ]] && APPLY=1

# Join the launch milestone (from "Backlog — deferred (Tier 5)").
MOVE_IN=(494 1090 560 561)
# Leave the launch milestone for the first milestone after it.
MOVE_OUT=(1667 1669 1670 1671 1606 1374 1505 1188 1599 1621 1644)

milestone_number() {
  local title="$1" n
  n=$(gh api "repos/$REPO/milestones?state=open&per_page=100" \
        --jq ".[] | select(.title == \"$title\") | .number")
  [[ -n "$n" ]] || { echo "Milestone not found: $title" >&2; exit 1; }
  echo "$n"
}

set_milestone() {
  local issue="$1" ms_number="$2" ms_title="$3" state current
  state=$(gh api "repos/$REPO/issues/$issue" --jq '.state')
  current=$(gh api "repos/$REPO/issues/$issue" --jq '.milestone.title // "-"')
  if [[ "$state" != "open" ]]; then echo "skip #$issue ($state)"; return; fi
  if [[ "$current" == "$ms_title" ]]; then echo "skip #$issue (already in $ms_title)"; return; fi
  if (( APPLY )); then
    gh api -X PATCH "repos/$REPO/issues/$issue" -F milestone="$ms_number" \
      --jq '"#\(.number) -> \(.milestone.title)"'
  else
    echo "DRY-RUN: #$issue: $current -> $ms_title"
  fi
}

LAUNCH_N=$(milestone_number "$LAUNCH_MS")
AFTER_N=$(milestone_number "$AFTER_MS")

echo "== Join \"$LAUNCH_MS\""
for n in "${MOVE_IN[@]}"; do set_milestone "$n" "$LAUNCH_N" "$LAUNCH_MS"; done

echo "== Move to \"$AFTER_MS\""
for n in "${MOVE_OUT[@]}"; do set_milestone "$n" "$AFTER_N" "$AFTER_MS"; done

echo "== Open issues left in \"$LAUNCH_MS\" (moved ones excluded)"
gh api "repos/$REPO/issues?milestone=$LAUNCH_N&state=open&per_page=100" \
  --jq '.[] | select(.pull_request | not) | "\(.number)\t\(.title)"' |
while IFS=$'\t' read -r num title; do
  skip=0
  for n in "${MOVE_OUT[@]}"; do [[ "$num" == "$n" ]] && skip=1; done
  (( skip )) || printf '#%s\t%s\n' "$num" "$title"
done
