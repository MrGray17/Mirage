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
printf 'review acceptance passed; evidence: %s\n' "$root"
