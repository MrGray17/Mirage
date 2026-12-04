# MIRAGE in five minutes

This guide uses your existing coding agent and its existing model. It covers the cooperative MCP integration; it does not require Docker, Ollama, a second model, or a provider API key from Mirage.

## 1. Check the supported environment

- Linux is supported.
- Windows requires WSL2 with an Ubuntu distribution and the matching Mirage backend.
- macOS currently needs a supported Linux host; there is no native macOS security backend.

The v1.6.0 production target is Linux amd64's cooperative MCP workflow.
Windows/WSL2 has real-client test evidence but provisional clean-account
qualification. See the [release scope and evidence](releases/v1.6.0.md).

## 2. Install Mirage

On Linux or WSL Bash:

    curl -fsSL https://raw.githubusercontent.com/MrGray17/Mirage/v1.6.0/scripts/install-plugin.sh | bash

On Windows PowerShell (WSL2 with Ubuntu required):

    irm https://raw.githubusercontent.com/MrGray17/Mirage/v1.6.0/scripts/install-plugin.ps1 | iex

The installer downloads checksum-verified binaries and configures detected supported agents. Open a new terminal if needed, restart your coding agent, and check the installed version:

    mirage version
    mirage check

This checks the local MCP preview path without applying changes. Run
`mirage check --agent auto` for plugin inventory checks, then restart the
actual client and confirm tool discovery.

For a particular supported harness, or for a manual MCP client configuration, see the agent integration guide.

## 3. Try a safe, review-first edit

Open a repository you are comfortable testing in. Check its current state first:

    git status --short

Ask your coding agent:

> Use Mirage to make a small change to README.md. Show me the exact preview first, explain what will change, and wait for my approval before applying it. Use Mirage's proposal tools for this edit.

Your agent should use its existing model to prepare the proposed file content. Mirage returns a bounded preview and exact change information. Review the diff; approve only if it is what you intended.

## 4. Verify the result yourself

After approval:

    git diff -- README.md

Read the changed lines. Mirage can enforce the bytes and target that were submitted through its proposal tools; it cannot determine whether the model's change is good or correct.

## What this quickstart does and does not guarantee

This is the **cooperative integration**. It controls edits routed through Mirage's proposal/apply tools. It does not intercept the agent's independent native write tools, shell commands, or other capabilities. If the agent can write directly to your project through another tool, those writes are outside this integration's guarantee.

For stronger process isolation, the separate local Qwen or supported isolated-agent workflows use the enforced runtime and have additional prerequisites. Read the trust model before relying on either mode for sensitive work.

## If Mirage tools do not appear

1. Restart the coding agent.
2. Confirm that Mirage is installed and that the agent's MCP tool list includes Mirage.
3. For a manual setup or a fixed project scope, follow the agent integration guide.
4. Do not work around a preview-only configuration by switching to native write tools; that would bypass the intended review path.

Try the [model-free demo](community/try-mirage.md) first if you prefer synthetic files.
Share sanitized experiences through the [feedback program](community/beta-testing.md).

Useful references:

- [Agent integration guide](agent-harnesses.md)
- [Security review](security-review.md)
- [Support guide](../SUPPORT.md)
- [Project roadmap](../ROADMAP.md)
