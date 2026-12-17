#!/usr/bin/env bash
# Opens a new Claude Code session on an issue, in a new terminal window (#1652).
#
#   scripts/work/next-session.sh <issue-number>
#
# Called by /work once the owner said yes to chaining. The session starts in the main
# checkout, which /work's own step 2 leaves for a worktree of its own. Order: tmux (when
# run inside it), ptyxis, gnome-terminal, x-terminal-emulator. Without any, or without a
# display, it prints the command to run and exits 2.
set -euo pipefail

n="${1:-}"
[[ "$n" =~ ^[0-9]+$ ]] || { echo "usage: $0 <issue-number>" >&2; exit 64; }

root="$(git -C "$(dirname "$0")" worktree list --porcelain | sed -n '1s/^worktree //p')"
[[ -d "$root" ]] || { echo "next-session: cannot find the main checkout" >&2; exit 1; }
cmd="cd $(printf '%q' "$root") && claude $(printf '%q' "/work $n"); exec \"\${SHELL:-bash}\""

if [[ -n "${TMUX:-}" ]] && command -v tmux >/dev/null; then
  tmux new-window -n "work-$n" -c "$root" "bash -lc $(printf '%q' "$cmd")"
elif [[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]] && command -v ptyxis >/dev/null; then
  setsid ptyxis --new-window -T "/work $n" -d "$root" -x "bash -lc $(printf '%q' "$cmd")" >/dev/null 2>&1 &
elif [[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]] && command -v gnome-terminal >/dev/null; then
  setsid gnome-terminal --title="/work $n" --working-directory="$root" -- bash -lc "$cmd" >/dev/null 2>&1 &
elif [[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]] && command -v x-terminal-emulator >/dev/null; then
  setsid x-terminal-emulator -e bash -lc "$cmd" >/dev/null 2>&1 &
else
  echo "no terminal to open; run it yourself:"
  echo "  cd $root && claude \"/work $n\""
  exit 2
fi
echo "asked the terminal to open a new session on #$n in $root (best effort: if no window appears, run: cd $root && claude \"/work $n\")"
