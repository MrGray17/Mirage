# Experimental task preview

The task preview is the first read-only stage of Git-based task transactions.
It reuses the existing bounded batch preview, operator policy and trusted Git
binding rather than widening the isolated single-file commit model.

Use a clean ordinary attached Git repository and an exact-path JSON policy
stored outside it. For example:

```json
{"version":"mirage.write-policy/v1","write_allow":["/workspace/src/a.go","/workspace/src/b.go"],"write_deny":[],"max_authority_seconds":300}
```

Submit a normal batch request, with CREATE, MODIFY or DELETE effects:

```sh
mirage preview-task --workspace /path/to/project --policy /trusted/policy.json < request.json
```

The result binds the exact policy, Git binding, base ref and commit, batch
plan and candidate Git tree OID. Any denied requested path rejects the entire
preview. The authority limit is a policy duration ceiling, not an active
authorization. The task hash identifies this specific capture (including its
Git binding time); it is not an approval or an apply credential.

No Git objects, refs, index or source files are written. The candidate tree is
computed in memory. Existing Git parent trees are required; Git does not store
empty directories. Modes are limited to 0644 and 0755 and the existing batch
file/count/review limits apply. Use Linux/WSL; native Windows routing is not
qualified. The existing Git binding rejects unsupported repository layouts and
dirty tracked/index state. No glob policy syntax, agent execution, validation
commands, independent approval or publication is implemented by this command.
Those require a separately reviewed enforcement and final-authority path.
