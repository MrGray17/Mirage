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
The existing default MCP mode remains unchanged. Client-specific live
acceptance of this new mode remains outstanding.
