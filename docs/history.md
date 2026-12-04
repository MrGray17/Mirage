# Local commit history

```sh
mirage history
mirage history --json
mirage history show TRANSACTION_ID
```

History reuses the existing local single-file commit journal, including
unresolved states. It does not create a second source of truth. Show selects
one exact retained transaction ID and returns its journal metadata as JSON.
Use the Linux/WSL backend; the Windows frontend delegates to it.

These records do not include all agent activity, abandoned previews, batch
intents or remote Git publications. The journal may have been pruned, and its
recorded outcome is not a fresh observation of the current workspace. For an
uncertain commit, use the existing recovery procedure instead of retrying.
Keep raw history private because it includes local paths. Reverting changes
requires a new independently reviewed plan; no automatic revert is provided.
