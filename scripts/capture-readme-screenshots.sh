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
mkdir -p "$work/checkout"
printf 'def shipping_cost(subtotal):\n    return 0 if subtotal > 50 else 5\n' > "$work/checkout/shipping.py"
printf '{"timeout":30}\n' > "$work/checkout/settings.json"
printf '%s\n' '{"file":"shipping.py","content":"def shipping_cost(subtotal):\n    return 0 if subtotal >= 50 else 5\n"}' > "$work/fix.json"
git -C "$work/checkout" init -q
git -C "$work/checkout" add .
git -C "$work/checkout" -c user.name='Mirage demo' -c user.email='demo@example.invalid' commit -qm 'Sample checkout'
before=$(sha256sum "$work/checkout/shipping.py")
cat > "$work/bashrc" <<'RC'
PS1='\[\e[1;36m\]demo\[\e[0m\] $ '
PROMPT_COMMAND=''
scene() {
  clear
  printf '\n\n\033[1;36mMIRAGE\033[0m  /  live CLI walkthrough\n'
  printf '\033[1;97m%s\033[0m\n\n' "$1"
}
RC
export MIRAGE_CAPTURE_RC="$work/bashrc"
xterm -geometry 106x27+0+0 -fa 'DejaVu Sans Mono' -fs 14 \
  -bg '#101827' -fg '#e5e7eb' -cr '#93c5fd' -b 24 \
  -xrm 'XTerm*allowTitleOps: false' -title 'Mirage v1.5.1' \
  -e script -q -f "$work/terminal.log" -c 'bash --noprofile --rcfile "$MIRAGE_CAPTURE_RC" -i' > "$work/xterm.log" 2>&1 &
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
xdotool type --clearmodifiers --delay 1 "cd $work; scene '01 / Review the exact change. Keep the final say.'"
xdotool key Return
sleep 0.2
xdotool type --clearmodifiers --delay 15 'mirage review-proposal --workspace ./checkout --request fix.json'
xdotool key Return
wait_for_output 'Type apply and press Enter to commit this exact change:'
sleep 0.5
import -window "$window" "$out/proposal-review.png"
# Decline after the capture; never approve or apply the example change.
xdotool type --clearmodifiers --delay 30 'cancel'
xdotool key Return
sleep 0.5
wait_for_output 'operator did not approve; no apply requested'
[[ "$(sha256sum "$work/checkout/shipping.py")" == "$before" ]]
git -C "$work/checkout" diff --exit-code
[[ -z "$(git -C "$work/checkout" ls-files --others --exclude-standard)" ]]
xdotool type --clearmodifiers --delay 10 "git -C checkout diff --exit-code && printf 'Working tree unchanged. Nothing applied.\n'"
xdotool key Return
wait_for_output 'Working tree unchanged. Nothing applied.'
sleep 0.3
import -window "$window" "$out/cancel-keeps-code.png"
# Save a real preview with simulated fixture approval, then make it stale.
# This is a negative test: it must never commit or touch the target file.
python3 - "$work" <<'PY'
import json, pathlib, subprocess, sys
root = pathlib.Path(sys.argv[1])
request = json.loads((root / 'fix.json').read_text())
request['mode'] = 'preview'
preview = json.loads(subprocess.check_output(
    ['mirage', 'propose', '--workspace', str(root / 'checkout')],
    input=json.dumps(request), text=True))['preview']
request.update(mode='apply', approved=True,
               **{k: preview[k] for k in ['before_sha256', 'after_sha256', 'plan_hash']})
(root / 'saved-approval.json').write_text(json.dumps(request))
PY
xdotool type --clearmodifiers --delay 1 "scene '02 / The project changed? The old approval stops here.'"
xdotool key Return
sleep 0.2
xdotool type --clearmodifiers --delay 10 '# Simulate a developer changing another file after the preview.'
xdotool key Return
xdotool type --clearmodifiers --delay 10 "printf '{\"timeout\":60}\\n' > checkout/settings.json"
xdotool key Return
xdotool type --clearmodifiers --delay 15 'mirage propose --workspace ./checkout < saved-approval.json'
xdotool key Return
wait_for_output 'proposal differs from the approved preview or the workspace changed'
xdotool type --clearmodifiers --delay 15 'git -C checkout -c color.ui=always diff -- settings.json'
xdotool key Return
sleep 0.3
xdotool type --clearmodifiers --delay 15 'cat checkout/shipping.py'
xdotool key Return
sleep 0.5
[[ "$(sha256sum "$work/checkout/shipping.py")" == "$before" ]]
[[ "$(cat "$work/checkout/settings.json")" == '{"timeout":60}' ]]
sleep 1
import -window "$window" "$out/stale-approval-blocked.png"
mirage version --json > "$out/capture-version.json"
printf 'Captured four real terminal windows. Cancel and stale-approval assertions passed.\n'
