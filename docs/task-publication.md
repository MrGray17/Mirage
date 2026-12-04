# Experimental validated local task publication

Requires validation before signing or publication. Use an ordinary clean
attached Git SHA-1 repository on a trusted Linux host with the supported
rootless Docker backend. Protect the signer and executor accounts, policy,
keys, recipe configuration, ledger and all ancestors. The agent must not
control them or have direct access to the real Git repository.

Prepare the canonical plan, then authorize and publish with the same
independently configured validation recipe:

```sh
mirage task-publication prepare --workspace /project --policy /trusted/policy.json \
  --request /exchange/request.json > /exchange/plan.json

mirage task-publication begin --workspace /project --policy /trusted/policy.json \
  --request /exchange/request.json --plan /exchange/plan.json --ledger /executor/private-ledger

mirage task-publication authorize --workspace /project --policy /trusted/policy.json \
  --request /exchange/request.json --plan /exchange/plan.json \
  --key /signer/private.pem --approval /exchange/approval.json \
  --validation-image IMAGE_AT_SHA256 --validation-helper HELPER_AT_SHA256 \
  --validation-arg /absolute/test-command --validation-timeout 2m

mirage task-publication publish --workspace /project --policy /trusted/policy.json \
  --request /exchange/request.json --plan /exchange/plan.json \
  --key /executor/public.pem --approval /exchange/approval.json \
  --ledger /executor/private-ledger \
  --validation-image IMAGE_AT_SHA256 --validation-helper HELPER_AT_SHA256 \
  --validation-arg /absolute/test-command --validation-timeout 2m
```

Repeat --validation-arg for each argument, in order. Do not accept the
recipe from an agent or pass secrets in argv. Use the existing
`mirage attest keygen` to generate keys; the ledger must already exist with
mode 0700 and be owned by the executor.

The signer validates a private copy before terminal review. Its complete Git
projection must match the candidate tree, including unchanged files. Extra
files, missing tracked files, unsupported objects and empty directories fail
closed. Projects containing untracked/generated files or deletions leaving
empty directories may be rejected. The copy normalizes writable modes and
omits Git metadata; this is Git file-content and executable-bit equivalence,
not identical filesystem metadata or proof of code correctness.

The signed envelope binds the publication identity and complete validation
report hash. The executor reconstructs the exact plan, requires the same
trusted recipe, verifies the signature and durably spends the nonce, then
retains the intent and validation envelope before Git object writes. The
old experimental-unvalidated flag and raw unvalidated tokens are rejected.

Publication creates a new local branch only. No checkout, index modification,
force update, or remote push. The Git object database and new ref necessarily
change. Unreachable objects may remain after failure. Never automatically
retry or assume lost acknowledgement means no ref was created. Inspect:

```sh
mirage task-publication inspect --workspace /project --plan /exchange/plan.json \
  --ledger /executor/private-ledger
```

The observation describes current ref state, not attribution or power-loss
durability. Keep raw ledger files private. Separate-account deployment and
live rootless acceptance of this combined workflow remain mandatory before
relying on it. No hostile host-writer resistance is claimed.

See [registered task lifecycle](task-lifecycle.md) for status and abort.

Reserve `refs/heads/mirage/*` exclusively for the executor. Another host writer
must not modify that namespace concurrently. Git may replace a dangling target
symbolic ref inserted after the final absence check with the exact authorized
direct ref; this does not redirect publication to the symbolic ref's target.
Mirage does not protect this namespace against concurrent hostile host writers.
See the [independent beta review](reviews/v1.6-beta-adversarial-authorization.md).
