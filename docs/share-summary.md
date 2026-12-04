# Share a minimal transaction summary

Run `mirage share-summary receipt.json` to print an aggregate-only JSON
projection of a structurally verified execution receipt. The command reads
the original receipt and does not change it. Redirect output to a new
file if desired, then inspect it before sharing.

The output contains a fixed schema and disclaimer, the normalized committed
or rejected outcome, and separate counts for attempted, authorized and denied
effects, observed mutations and committed mutations. It deliberately omits
paths, identities, hashes, timestamps, task text, graph details and all
free-form strings. Counts and outcomes may themselves be sensitive; sharing
remains a deliberate operator action. No network request is made.

This is **not a proof**. A recipient cannot independently verify the original
execution from these aggregates. The original receipt self-hash proves
structural integrity, not signer authenticity or execution on a trusted host.
Use the existing signed receipt and portable proof workflows when appropriate,
and distribute the trusted public key independently. Do not distribute batch
recovery journals or raw diagnostics.

The command supports the existing v1 and v2 receipt schemas. A v1 committed
receipt may contain denied effects; those are counted separately, not treated
as committed mutations. Invalid and oversized receipts are rejected.
