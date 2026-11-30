#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 2 ]]; then
  printf 'usage: %s /path/to/mirage image@sha256:digest\n' "$0" >&2
  exit 2
fi

binary="$1"
image="$2"
root="$(mktemp -d "$HOME/mirage-review-XXXXXXXX")"
workspace="$root/workspace"
mkdir "$workspace"
printf 'Status: draft\n' > "$workspace/README.md"
printf 'Status: draft\n' > "$root/before.expected"
printf 'Status: ready\n' > "$root/after.expected"

set +e
"$binary" edit --yes --workspace "$workspace" --image "$image" \
  --expect-after-sha256 "sha256:$(printf '0%.0s' {1..64})" \
  README.md 'Change Status from draft to ready. Preserve the final newline.' \
  > "$root/digest-reject.log" 2>&1
digest_exit=$?
set -e
if [[ "$digest_exit" -eq 0 ]] || \
   ! grep -Fq 'proposed file does not match the expected SHA-256 digest' "$root/digest-reject.log" || \
   ! cmp -s "$root/before.expected" "$workspace/README.md"; then
  printf 'expected-digest rejection did not fail closed; evidence: %s\n' "$root" >&2
  exit 1
fi

printf 'y\nn\n' > "$root/decline-input"
set +e
"$binary" edit --workspace "$workspace" --image "$image" README.md \
  'Change Status from draft to ready. Preserve the final newline.' \
  < "$root/decline-input" > "$root/decline.log" 2>&1
decline_exit=$?
set -e
if [[ "$decline_exit" -eq 0 ]] || ! grep -Fq 'Apply this verified change?' "$root/decline.log" || \
   ! cmp -s "$root/before.expected" "$workspace/README.md"; then
  printf 'declined edit did not fail closed; evidence: %s\n' "$root" >&2
  exit 1
fi

printf 'y\ny\n' > "$root/approve-input"
"$binary" edit --workspace "$workspace" --image "$image" README.md \
  'Change Status from draft to ready. Preserve the final newline.' \
  < "$root/approve-input" > "$root/approve.log" 2>&1
if ! cmp -s "$root/after.expected" "$workspace/README.md" || \
   ! grep -Fq 'Apply this verified change?' "$root/approve.log"; then
  printf 'approved edit did not commit the expected content; evidence: %s\n' "$root" >&2
  exit 1
fi
preview_workspace="$root/preview-workspace"
mkdir "$preview_workspace"
cp "$root/before.expected" "$preview_workspace/README.md"
"$binary" edit --preview --format json --workspace "$preview_workspace" --image "$image" \
  README.md 'Change Status from draft to ready. Preserve the final newline.' \
  > "$root/preview.json" 2> "$root/preview.log"
if ! cmp -s "$root/before.expected" "$preview_workspace/README.md"; then
  printf 'preview changed the project file; evidence: %s\n' "$root" >&2
  exit 1
fi
before_digest="$(python3 -c 'import json,sys; p=json.load(open(sys.argv[1])); assert p["schema"]=="mirage.edit-preview/v1" and p["diff"]; print(p["before_sha256"])' "$root/preview.json")"
after_digest="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["after_sha256"])' "$root/preview.json")"
"$binary" edit --yes --format json --workspace "$preview_workspace" --image "$image" \
  --expect-before-sha256 "$before_digest" --expect-after-sha256 "$after_digest" \
  README.md 'Change Status from draft to ready. Preserve the final newline.' \
  > "$root/preview-apply.json" 2> "$root/preview-apply.log"
if ! cmp -s "$root/after.expected" "$preview_workspace/README.md"; then
  printf 'approved preview did not commit expected content; evidence: %s\n' "$root" >&2
  exit 1
fi
cp "$root/before.expected" "$preview_workspace/README.md"
printf 'Status: stale\n' > "$preview_workspace/README.md"
set +e
"$binary" edit --yes --workspace "$preview_workspace" --image "$image" \
  --expect-before-sha256 "$before_digest" --expect-after-sha256 "$after_digest" \
  README.md 'Change Status from draft to ready. Preserve the final newline.' \
  > "$root/stale-reject.log" 2>&1
stale_exit=$?
set -e
if [[ "$stale_exit" -eq 0 ]] || ! grep -Fq 'source file does not match the expected SHA-256 digest' "$root/stale-reject.log" || \
   [[ "$(cat "$preview_workspace/README.md")" != 'Status: stale' ]]; then
  printf 'stale-source rejection did not fail closed; evidence: %s\n' "$root" >&2
  exit 1
fi
printf 'review acceptance passed; evidence: %s\n' "$root"
