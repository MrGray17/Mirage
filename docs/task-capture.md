# Experimental isolated task capture

Run an operator-selected offline agent command from a preloaded digest-pinned
image in the existing rootless Docker sandbox. Only the disposable project
copy is writable; no model broker, host credentials, Git metadata, or network
are supplied. The exact allowed file paths must be a subset of the external
trusted write policy.

```sh
mirage capture-task --workspace /project --policy /trusted/policy.json \
  --image IMAGE_AT_SHA256 --helper-image HELPER_AT_SHA256 \
  --allow-path src/a.go --allow-path src/b.go -- /absolute/agent-command \
  > /exchange/request.json
```

On successful command exit, proven freeze/export, exact complete mutation
reconciliation and proven cleanup, this emits a normal untrusted batch
request. All final effects must be representable as bounded text CREATE,
MODIFY or DELETE operations on existing parent directories. Any mutation
outside the selected task paths, new directory, special object, mode change,
marker mutation, stale source or nonmatching Git candidate rejects the entire
capture. The complete initial tree must match HEAD, so extra source files or
excluded tracked files are unsupported. Intermediate sandbox writes are not
individually prevented; the restriction is on exported final effects.

The resulting request grants no authority and does not reserve the source
baseline after capture. Prepare, register, validate, sign and publish through
the normal independent task-publication workflow; review its newly captured
baseline and changes. A command must not rely on secrets or host networking.
This is an offline command runner, not integration with every coding agent,
a provider-brokered LLM session, or a persistent agent manager.
