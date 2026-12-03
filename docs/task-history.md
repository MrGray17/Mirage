# Experimental task history and safe inverse proposals

```sh
mirage task-publication history --ledger /executor/private-ledger
```

Lists bounded prepared plans and retained intents in the private executor ledger,
without printing raw diffs or approval tokens. Recorded states distinguish
prepared, expired, aborted, intent-only, validation recorded with uncertain
outcome, and recorded acknowledgement. They are **not** fresh ref observations, authenticated
historical proofs, or proof of power-loss durability. Use task-publication
inspect for the exact current ref. Corrupt records fail closed. Registered but unpublished tasks are included; unregistered previews are not.

To generate an inverse proposal, manually check out the original published
task branch at its exact commit, with clean tracked/index state. Preserve
the original canonical plan and executor ledger:

```sh
mirage task-publication revert-request --workspace /project --policy /trusted/policy.json \
  --plan /exchange/original-plan.json --ledger /executor/private-ledger \
  > /exchange/inverse-request.json
```

The command verifies physical repository identity, original commit/parent,
reviewed before and after bytes, and the entire inverse candidate tree.
It refuses later commits, dirty files, unsupported modes or denied paths.
It writes no files, refs or Git objects itself. Submit the generated request
through a fresh prepare, validation, approval and publication. This creates
a new branch, never rewrites the original branch or silently undoes newer
developer work. No authorization is inherited from the original task.
