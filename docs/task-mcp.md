# Experimental task-only MCP mode

```sh
mirage mcp --workspace /home/me/project --preview-only --task-policy /trusted/policy.json
```

Configure this as a separate server in a compatible agent running on Linux
(or inside WSL). The operator selects the fixed workspace and external policy
at startup. The server loads the policy once, exposes only
`mirage_task_capabilities` and `mirage_preview_task`, and accepts only exact
bounded changes. It has no apply, validation execution, general proposal, or
arbitrary workspace/policy-selection tools. Restart to change the policy.

This is a cooperative preview API, not an enforced restriction on the host
agent. Other native agent tools remain outside Mirage. Do not make trusted
operator commands or approval credentials available to an untrusted agent.
The existing default MCP mode remains unchanged. A real Claude Code 2.1.334
session using its existing `deepseek-v4-pro` model passed task-only discovery,
an exact MODIFY preview with independently checked before/after hashes, and a
denied CREATE request. The source bytes and Git status stayed unchanged.
This is one tested client/model combination, not certification of every client.
See [review verification](v1.6-review-verification.md) for scope and limitations.
