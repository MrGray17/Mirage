#!/usr/bin/env bash
# Capture real xterm pixels in a disposable Linux environment; no rendered transcripts.
set -euo pipefail
export LC_ALL=C.UTF-8
out=${1:?Usage: capture-readme-screenshots.sh OUTPUT_DIRECTORY}
mkdir -p "$out"
out=$(realpath "$out")
work=$(mktemp -d /home/mirage-capture.XXXXXX)
Xvfb -displayfd 3 -screen 0 1600x900x24 -nolisten tcp \
  3> "$work/display" > "$work/xvfb.log" 2>&1 &
display_pid=$!
terminal_pid=''
trap '[[ -z "$terminal_pid" ]] || kill "$terminal_pid" 2>/dev/null || true; kill "$display_pid" 2>/dev/null || true' EXIT
for _ in {1..50}; do
  if [[ -s "$work/display" ]]; then break; fi
  sleep 0.1
done
[[ -s "$work/display" ]]
export DISPLAY=":$(cat "$work/display")"
xdpyinfo >/dev/null
mkdir -p "$work/project"
printf '# My project\n\nAn AI coding project.\n' > "$work/project/README.md"
printf '%s\n' '{"file":"README.md","content":"# My project\n\nReview every AI-proposed change before applying it.\n"}' > "$work/proposal.json"
before=$(sha256sum "$work/project/README.md")
export PS1='mirage-demo$ '
export PROMPT_COMMAND=''
xterm -geometry 106x27+0+0 -fa 'DejaVu Sans Mono' -fs 14 \
  -bg '#101827' -fg '#e5e7eb' -cr '#93c5fd' -b 24 \
  -xrm 'XTerm*allowTitleOps: false' -title 'Mirage v1.5.1' \
  -e script -q -f "$work/terminal.log" -c 'bash --noprofile --norc -i' > "$work/xterm.log" 2>&1 &
terminal_pid=$!
window=$(xdotool search --sync --onlyvisible --name '^Mirage v1.5.1$' | head -1)
xdotool windowfocus --sync "$window"
wait_for_output() {
  for _ in {1..100}; do
    if grep -qF "$1" "$work/terminal.log"; then return; fi
    sleep 0.1
  done
  printf 'Expected terminal output missing: %s\n' "$1" >&2
  return 1
}
xdotool type --clearmodifiers --delay 20 'mirage version; mirage check'
xdotool key Return
wait_for_output 'SECURITY BOUNDARY'
sleep 0.5
import -window "$window" "$out/mcp-check.png"
xdotool type --clearmodifiers --delay 1 "cd $work"
xdotool key Return
sleep 0.2
xdotool key ctrl+l
xdotool type --clearmodifiers --delay 15 'mirage review-proposal --workspace ./project --request proposal.json'
xdotool key Return
wait_for_output 'Type apply and press Enter to commit this exact change:'
sleep 0.5
import -window "$window" "$out/proposal-review.png"
# Decline after the capture; never approve or apply the example change.
xdotool type --clearmodifiers --delay 30 'cancel'
xdotool key Return
sleep 0.5
[[ "$(sha256sum "$work/project/README.md")" == "$before" ]]
mirage version --json > "$out/capture-version.json"
printf 'Captured two real terminal windows. Example project unchanged.\n'
