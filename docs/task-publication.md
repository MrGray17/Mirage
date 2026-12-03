# Experimental signed local task publication

This is a deliberately narrow first branch publication path. It is **not**
the production cooperative MCP workflow, a complete task orchestrator, a
remote publication feature, or an integrated validation gate.

Use an ordinary clean attached Git SHA-1 repository on a supported Linux
host. The repository, Git executable, filesystem and host administrator
must be trusted; ensure exclusive trusted writes for the operation. Do not
use a repository whose Git configuration or administrative paths are under
agent control. Native Windows and macOS are not supported.

## Operator workflow

Store the exact batch request, policy, plan, signing key, pinned executor
public key and private executor ledger outside the workspace. Protect their
ancestors. Use the existing `mirage attest keygen` to generate the Ed25519
key pair. For independent authorization, run the signer and executor under
separately protected accounts or processes; the agent must have no access
to the private key, executor configuration, ledger or real Git repository.
A shared agent/operator OS account is not an independent security boundary.

```sh
mirage task-publication prepare --workspace /project --policy /trusted/policy.json \
  --request /exchange/request.json > /exchange/plan.json

mirage task-publication authorize --workspace /project --policy /trusted/policy.json \
  --request /exchange/request.json --plan /exchange/plan.json \
  --key /signer/private.pem --approval /exchange/approval.json --experimental-unvalidated

mirage task-publication publish --workspace /project --policy /trusted/policy.json \
  --request /exchange/request.json --plan /exchange/plan.json \
  --key /executor/public.pem --approval /exchange/approval.json \
  --ledger /executor/private-ledger --experimental-unvalidated
```

The ledger must already exist with mode 0700 and be owned by the executor.
Review shows the escaped exact file effects, policy, base, candidate tree,
commit and deterministic new ref. The signer reconstructs the plan; the
executor reconstructs it again, verifies expiry and the independently pinned
key, durably spends the nonce and records a create-only intent before Git
object writes. The ref update atomically verifies the base ref and creates
the new destination. No checkout, index update, force update, remote push,
or working-tree edit is requested. The object database and new branch
necessarily change. Unreachable objects may remain after failure; never
automatically delete them.

The Git ref and intent live on distinct durability domains. An interrupted
or failed ref command may have taken effect; even a matching ref observation
does not prove attribution or power-loss durability. Inspect before any
further action:

```sh
mirage task-publication inspect --workspace /project --plan /exchange/plan.json \
  --ledger /executor/private-ledger
```

This compares the retained intent and physical repository identity before
observing the exact ref; it never retries, repairs, deletes or force-updates.
A torn or absent intent needs manual investigation. Preserve all records.
Do not re-run a spent approval. The intent may contain private diffs.

The explicit experimental flag acknowledges that validation from the
separate batch-validation PR is not yet bound to the immutable Git
candidate. Production publication must require that integration and
independent deployment acceptance. Local Git ref transactions protect
against ordinary concurrent ref changes, not a hostile host writer,
symbolic-ref replacement races, modified Git storage, or concurrent
untrusted Git configuration changes.
