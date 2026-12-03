# Experimental validation of a proposed batch

Use a trusted, digest-pinned image already available to the existing rootless
Docker backend. The image must include the required dependencies; no external
network is granted. Use the existing trusted helper image. Select the command
yourself, never from the agent or from an untrusted configuration.

```sh
mirage validate-batch --workspace /home/me/project --policy /trusted/policy.json \
  --image IMAGE_AT_SHA256 --helper-image HELPER_AT_SHA256 --timeout 2m \
  -- /absolute/test-command < request.json
```

The operator policy must allow every proposed path using the existing exact
write-policy format. Its duration limits the validation execution budget.
The runtime stages the bounded batch in a private disposable copy, then reuses
the existing rootless Docker launcher (read-only container root, no network,
hard workspace quota, bounded resources, no broker or host credentials).
The real workspace is not mounted or edited by this command.

The command fails if execution fails, the timeout expires, freeze or cleanup
cannot be proven, the proposed snapshot changes, or the real baseline becomes
stale. Tools that write build products inside the project will be rejected;
configure output in sandbox-local temporary storage. A test process can still
lie by returning zero; this is an exit and snapshot check, not proof of code
correctness. The snapshot includes visible untracked files and is not the
same as an immutable Git tree. The private copy uses the existing sandbox's
writable mode normalization (0666/0777), retaining the executable bit; the
original plan and real file modes are unchanged. Passing evidence is local and not an approval,
signature, or authority to publish. No apply tool is exposed.

Live rootless acceptance of this new workflow and independent review are
required before relying on it. Do not pass credentials in argv, and do not
share private recipe or diagnostic information.
