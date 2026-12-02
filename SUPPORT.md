# Getting help with MIRAGE

Before asking for help:

1. Check the README and the agent integration guide.
2. Confirm the exact build with mirage version.
3. Run mirage doctor when the question concerns the local runtime, Docker, Ollama, or the Qwen workflow.
4. Search existing issues for the same symptom.

## Where to ask

- Reproducible bugs: open an issue using the Bug report form.
- Product ideas: use the Feature request form and describe the problem before prescribing an implementation.
- Architecture and security guarantees: include the relevant threat model and exact workflow. For a potential vulnerability, follow SECURITY.md instead of opening a public issue.
- Installation and integration questions: include the operating system, shell, agent/client name and version, Mirage version and commit, and whether the workflow is cooperative MCP, isolated runtime, or local Qwen.

## What to include

A useful support request contains:

- Exact Mirage version and full commit SHA.
- Operating system, architecture, and (on Windows) WSL distribution/backend.
- Agent client and version, if applicable.
- The command or workflow being used.
- Minimal reproduction steps.
- Expected and actual behavior.
- Sanitized logs and relevant diagnostic output.

Remove access tokens, API keys, private keys, personal data, and private source code before posting. Do not upload a complete private repository when a small synthetic reproduction will do.

There is no guaranteed response time. Clear, minimal reproductions are the fastest way to get useful help.
