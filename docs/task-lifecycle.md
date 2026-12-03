# Registered task lifecycle

The executor registers a canonical plan before it can be published.

```sh
mirage task-publication begin --workspace /project --policy /trusted/policy.json \
  --request /exchange/request.json --plan /exchange/plan.json --ledger /executor/private-ledger

mirage task-publication status --workspace /project --plan /exchange/plan.json \
  --ledger /executor/private-ledger

mirage task-publication abort --workspace /project --plan /exchange/plan.json \
  --ledger /executor/private-ledger
```

Begin reconstructs the plan and stores it durably. Abort creates an irreversible
abort marker for this plan identity before publication intent. Publish requires
PREPARED and holds the same nonblocking ledger lock from the final state check
through intent, ref publication and acknowledgement. A new plan requires new
approval. Abort cannot remove refs or clear a spent nonce; uncertain outcomes
must be inspected. Status reports ledger state, not a live ref observation.

Use one trusted executor-owned ledger on a supported local Linux filesystem
for a repository, with protected ancestors. Separate ledgers or hostile host
writers are not coordinated by this advisory lock. Registration grants no
authority; operator signing, validation and replay protection remain mandatory.
The separate signer need not have access to the executor's private ledger.
This lifecycle records preparation, abort and publication intent/acknowledgement,
not running agent processes or all intermediate validation failures.
