# Production readiness program

Baseline: v1.4.4. Existing single-file proposal and isolated runtime guarantees remain in place.

| Milestone | Deliverable | Required gate |
| --- | --- | --- |
| P1 | Bounded batch preview for create, modify, delete | Deterministic workspace-bound effect list; no mutation |
| P2 | Durable multi-file commit and recovery | Crash injection at every state transition; no silent partial success |
| P3 | Independent approval service | Separate OS identity or trusted service; exact plan, expiry, replay prevention |
| P4 | Enforced agent adapters | Real project never writable by agent; hostile filesystem/process/network tests |
| P5 | Client acceptance and distribution | Per-version client matrix, installer/upgrade/uninstall, real end-to-end tests |

## P1 scope

The new `mirage preview-batch` CLI and `mirage_preview_batch` MCP tool are read-only.
They accept at most 16 distinct regular text file operations, 256 KiB aggregate new content,
and 128 KiB of quoted review text. New files are planned with mode 0644; modify
preserves the existing mode. Delete requires no content. Parent directories must
already exist in the visible baseline. Paths excluded from source snapshots,
reserved staging names, overlapping and duplicate paths, and unsafe baseline
objects are rejected. An empty file can be created using an explicit empty string.
A plan hash binds the resolved backend path, baseline identity and exact effects.
Input order is normalized. The hash is a preview identity, not an approval or
apply credential. The response explicitly says `apply_available: false`.

## P2 experimental internal commit core

Batch execution accepts ext4, XFS, Btrfs and Linux overlay filesystems only. It checks the workspace and each affected parent before journal creation. Windows-mounted DrvFS/9p, network, FUSE, volatile tmpfs and unknown filesystems are rejected; read-only previews remain available there. Filesystem type checks do not establish power-loss guarantees or protect against privileged mount changes.

The experimental Linux batch committer is available through the interactive
operator-only CLI `mirage review-batch --workspace DIR --request FILE`.
The exact execution digest binds the reviewed workspace inode, baseline and
all bytes; the command displays the full escaped review and requires an
interactive terminal. There is no batch MCP apply tool.
It uses an exclusive reserved `.mirage-commit-batch.json` intent inside the
workspace, holding bounded before/after text, exact execution hash, inode
identity and checksum. This is a sensitive recovery artifact (mode 0600),
not an independently authenticated journal; never distribute it. The existing
snapshotter refuses reserved staging artifacts, so an interrupted batch with a
retained marker or stage blocks subsequent Mirage writes. Each affected directory is synced; create uses a
no-clobber link, modify replaces the staged file, and delete removes the target
after a fresh check. These final pathname operations are not atomic with the
preceding revalidation against non-cooperating host writers. The committer uses
a cooperative workspace lock; this is not a hostile concurrent-writer boundary.
Do not run it against a workspace being concurrently modified by other processes. Recovery inspection (`mirage inspect-batch --workspace DIR`) is read-only and
reports before, after or other state; it does not replay or undo changes.
`mirage resolve-batch --workspace DIR --state before|after` acknowledges only
an entirely matching endpoint with no known staging artifact, after explicit
terminal confirmation; it does not repair files. Mixed or unknown outcomes
require manual reconciliation. Preserve the sensitive intent until resolution.
On normal completion or resolution, all selected endpoint files and affected
directories have been synced before marker removal. Mirage syncs the marker
directory before unlinking, unlinks the marker, then syncs the directory again.
A failure before unlink leaves the marker available for inspection (assuming
the filesystem and named workspace remain accessible). If unlink succeeds but
the final directory sync fails, the endpoint was verified and synced but marker
cleanup durability is uncertain. The command returns a distinct non-success
error with the plan hash and endpoint, not an interrupted-effects recovery
error. The marker may be absent or reappear after a crash. Do not retry:
retain the error and original reviewed plan, inspect the marker if present, or
manually verify the workspace against that plan if absent. An absent marker
does not fence later snapshots, and absence alone is not evidence of success.
No persistent terminal history or automatic repair is provided; a durable
terminal audit journal remains a production-readiness requirement. Actual power-loss and WSL filesystem
acceptance, per-syscall fault injection, independent service deployment and
hostile concurrent-writer protection remain required.

### Target production design (remaining work)

Do not call the existing single-file committer in a loop. A sequence of renames
is not atomic across files, and other processes can see intermediate state.

First define a versioned journal recording the exact authorized batch, workspace
identity, all before/after digests and modes, operation order and durable staged
content. Serialize cooperative writers for the workspace. Validate the complete
baseline before staging and every rooted target immediately before mutation.
Persist PREPARED then APPLYING before the first effect; sync staging and affected
directories. After each effect durably record progress. Never report COMMITTED
until every expected effect is observed and durable. Any uncertain failure must
block further mutations until explicitly recovered. Recovery must classify actual
before/after/other state and never overwrite unrelated changes or blindly replay.
Create must use no-clobber publication; delete must preserve recoverable before
content and reject a changed object. No directory, symlink, hardlink or security
mode operations without a separately reviewed design.

This is a recoverable batch transaction, not atomic visibility to arbitrary
external readers. For atomic publication, investigate an immutable Git tree and
single compare-and-swap ref update (a different publication target, not an
in-place working tree edit). Document both guarantees separately.

## P3 signed authorization (experimental)

`mirage authorize-batch` recomputes the exact plan, presents it in a trusted
terminal, and issues a domain-separated Ed25519 authorization valid for five
minutes. `mirage apply-authorized-batch` independently recomputes the plan,
verifies the pinned public key and expiry, and durably consumes the nonce
before invoking the committer. Replays fail even if the workspace returns to
its earlier baseline. A spent authorization is never automatically retried.
The signature binds the workspace inode, baseline and exact execution bytes.

This is an authorization primitive, not a privileged service or mandatory
system-wide policy. The signer must keep its private key in an owner-only, singly-linked file and
run under a separate protected OS identity. The executor must control the
trusted public key, replay ledger and command arguments, and
keep the agent away from its environment and all direct write paths. The
ledger must be a persistent, pre-provisioned 0700 directory outside the
workspace, with protected ancestors. Do not let an agent select the key or
ledger. Do not expose the signer or unrestricted CLI to the agent. Existing
interactive/cooperative commands remain available for trusted users; they
must not be accessible to an untrusted agent in an enforced deployment.
Actual separate-identity deployment and adapter acceptance remain P3/P4 work.

## P3-P5 boundaries

A prompt, skill, MCP annotation, same-account terminal or caller-supplied
approval boolean is not an independent trust boundary. Use a separate trusted
approval authority with authenticated requests and one-time expiring approval.
Agents with arbitrary shell access must run inside an enforced boundary with
no writable real-workspace mount and no access to approval secrets or privileged
sockets. Hostile tests are mandatory for each supported adapter. Compatibility
claims must name actual client versions and observed tests; "every coding agent"
is not a finite or verifiable acceptance criterion. Retain generic MCP/CLI support
without claiming every third-party client is verified.

No merge or release until independent review and required gates pass.
