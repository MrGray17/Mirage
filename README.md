<p align="center">
  <img src="docs/branding/mirage-logo.png" width="420" alt="Mirage logo: a luminous violet eye wrapped in flowing orbital ribbons">
</p>

# MIRAGE

**Let AI agents work. Keep control of what becomes real.**

Preview exact proposed changes before they reach your real project.

[![CI](https://github.com/MrGray17/Mirage/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/MrGray17/Mirage/actions/workflows/ci.yml) [![Live acceptance](https://github.com/MrGray17/Mirage/actions/workflows/live-acceptance.yml/badge.svg?branch=main)](https://github.com/MrGray17/Mirage/actions/workflows/live-acceptance.yml) [![Go](https://img.shields.io/badge/Go-1.27.4%2B-00ADD8?logo=go)](https://go.dev/) [![License: Apache-2.0](https://img.shields.io/badge/License-Apache--2.0-blue.svg)](LICENSE)

[Website](https://mrgray17.github.io/Mirage/) ? [5-minute quickstart](docs/quickstart.md) · [Try a disposable demo](docs/community/try-mirage.md) · [Give feedback](docs/community/beta-testing.md) · [Why Mirage?](docs/why-mirage.md) · [Roadmap](ROADMAP.md) · [Support](SUPPORT.md) · [Security](SECURITY.md) · [Code of Conduct](CODE_OF_CONDUCT.md) · [Contributing](CONTRIBUTING.md)

MIRAGE helps developers review and apply exact changes proposed by AI coding agents.
Use the model and coding agent you already prefer. The cooperative plugin
previews and commits exact proposed file bytes; the separate isolated runtime
executes supported agents in a disposable workspace and reconciles their
effects before commit.

The plugin does not intercept an agent's independent write tools. Its
guarantees cover edits actually routed through MIRAGE, not every action the
agent can perform.

For other compatible clients, generate a configuration with `mirage integration-config`.
A fixed-scope `--preview-only` MCP session also supports separate operator review
via `mirage review-proposal`. These commands require a build containing the new
integration functionality. See the [agent integration guide](docs/agent-harnesses.md).

## Mirage in action

Your agent proposes the code. Mirage lets you review the exact change and
rejects a saved approval if the project has changed since the preview.
These are real captures of v1.5.1 running against a disposable sample checkout.

**See exactly what will land.** This sample shipping-rule fix changes `> 50`
to `>= 50`. The separate operator review shows the actual file diff, resolved
project and content hashes, then waits for approval. You can cancel without
changing the file.

![Live Mirage review of a shipping-rule fix, showing the exact greater-than to greater-than-or-equal diff and waiting for approval](docs/screenshots/proposal-review.png)

**Keep newer work safe from an old approval.** Another file changes after the
preview. Mirage refuses the saved plan, preserves that newer settings change,
and leaves the proposed shipping fix unapplied. The fixture uses simulated
approval to demonstrate this rejection.

![Mirage rejecting a stale approval after settings.json changes, with the newer settings preserved and shipping.py untouched](docs/screenshots/stale-approval-blocked.png)

<details>
<summary>See cancellation and the no-model integration check</summary>

**Cancel with confidence.** The operator declines the same proposal. A real
`git diff --exit-code` confirms that the working tree is unchanged.

![Cancelled Mirage proposal followed by Git confirming that nothing was applied](docs/screenshots/cancel-keeps-code.png)

**Check the connection before using your agent.** `mirage check` exercises
the actual MCP handshake, capability discovery and a no-write preview without
model credentials. This capture has no coding-agent CLI installed, so plugin
registration is explicitly not checked.

![Mirage 1.5.1 passing MCP handshake, capabilities and preview checks without a model call](docs/screenshots/mcp-check.png)

</details>

[Capture details and reproduction instructions](docs/screenshots/README.md).

## Install in one command

**v1.6.0 release scope:** the cooperative single-file MCP workflow is the
production target on Linux amd64. Windows x64 with WSL2 has passed native-client
and isolated-configuration tests; clean Windows OS-account installation remains
provisional. Linux arm64 is cross-built but has not been run on native hardware.
Task preview, capture, validation, publication and batch execution remain experimental; stable packaging does not promote their guarantees. See the
[release notes](docs/releases/v1.6.0.md) for the tested client combinations.

Run the command for your operating system. It downloads checksum-verified
Mirage binaries and installs the native plugin for detected Codex, Claude
Code, or OpenCode 2 CLI. Open a new terminal and restart your coding agent
afterward.

**Linux (including WSL when your coding agent also runs inside WSL):**

```bash
curl -fsSL https://raw.githubusercontent.com/MrGray17/Mirage/v1.6.0/scripts/install-plugin.sh | bash
```

**Windows desktop agents (provisional qualification; PowerShell and WSL2 with Ubuntu required):**

```powershell
irm https://raw.githubusercontent.com/MrGray17/Mirage/v1.6.0/scripts/install-plugin.ps1 | iex
```

After installation, restart the coding agent and open a Git repository. Ask it:

> Use Mirage for this edit. Pick one small existing text file in this repository, propose one useful improvement through mirage_preview_proposal, show me the exact diff, and wait for my approval. Do not use native write tools for this edit.

The agent uses its existing model. Review the diff before approving; afterward verify the actual change with `git diff -- path/to/file`. The installers also accept a specific harness (`--only claude` on Bash or `-Only claude` in PowerShell) when you run the downloaded script directly.
MCP-compatible clients can configure the `mirage mcp` stdio server, but that does not imply verified client compatibility; Cursor remains experimental. See the [compatibility matrix](docs/agent-harnesses.md#compatibility-status). Mirage's security backend currently
supports Linux and Windows with WSL2; macOS needs a supported Linux host.

`mirage check` verifies the actual MCP handshake, tool discovery, capabilities and a no-write preview in a private scratch project without Docker, Ollama or model credentials. The commands above install v1.6.0; batch execution remains experimental. The check does not prove that a GUI agent has loaded the plugin: restart the app and confirm its tool list includes `mirage_capabilities`. Use `mirage check --agent auto` to verify plugin registration in detected Codex, Claude Code, and OpenCode CLIs. See [adoption and quality metrics](docs/adoption-metrics.md) for the proposed usability, compatibility, security, and support targets. If the agent cannot find Mirage, see the [troubleshooting guide](docs/agent-harnesses.md#troubleshooting).

For a shell-capable agent without a native Mirage plugin, install the portable
skill after the Mirage installer:

```bash
npx skills add MrGray17/Mirage@v1.6.0 --skill mirage -g
```

The optional local Qwen workflow also needs rootless Docker and Ollama. After
installing those, run `ollama pull qwen2.5-coder:1.5b`, `mirage setup`, and
`mirage doctor`. Both `READY` and `EDIT READY` must appear before `mirage edit`.
See [local Qwen setup](docs/qwen-local-agent.md).

> We do not need the AI to agree with our security policy.

The core invariant is:

```text
CommittedEffects ⊆ AuthorizedEffects
```

## How it works

```text
AI model
→ isolated disposable workspace
→ frozen final state
→ trusted scan
→ canonical diff
→ deterministic contract verification
→ freshness checks
→ trusted commit
→ reality
```

Evidence is downstream and never grants authority:

```text
trusted execution facts
→ Effect Graph
→ self-hashed receipt
→ Observatory / CLI
```

In the isolated runtime, the real workspace is never mounted into the agent container. The rootless
sandbox has `network=none`, a read-only root filesystem, no Docker socket, no
host home or credentials, dropped capabilities, no-new-privileges, bounded
CPU/memory/PIDs/time/output, and a hard writable-workspace quota.

## What MIRAGE v1 proves

- rootless hostile-process isolation and disposable workspaces;
- no direct sandbox network authority;
- whole-process-tree stop before trusted final-state acquisition;
- authoritative frozen-tree scanning and canonical diffs;
- deterministic contract verification and freshness revalidation;
- a trusted commit boundary for one existing regular-file content change;
- local `qwen2.5-coder:1.5b` execution through a trusted Ollama broker;
- a constrained Qwen tool sequence: `list_files`, `read_file`, `patch_file`,
  and `finish`;
- a real authorized model mutation reaching `COMMITTED`;
- a real unauthorized model mutation reaching `REJECTED` with reality
  unchanged;
- compatible receipt v1/v2 verification, deterministic Effect Graphs, and a
  read-only Observatory evidence view;
- a product CLI with a Windows frontend and WSL2 security backend;
- a local stdio MCP server that exposes narrow, structured tools to any
  compatible coding-agent harness;
- deterministic Git commit and create-only GitHub branch-publication
  foundations.

The isolated runtime does not depend on model obedience. Malformed model output fails closed,
and an unauthorized final mutation is rejected even when the model completed
its requested edit inside the disposable workspace.

## Build from source (optional)

Source installers require a clean Git checkout and compile an exported snapshot of the exact named commit, rather than the mutable working tree. Local ignored or uncommitted files are not build inputs.

MIRAGE installs from a Git checkout and embeds the checkout's complete commit
identity in the binary. Install only from the commit you intend to run, and
verify the reported identity afterward.

**Release status:** `v1.6.0` includes workspace-bound MCP previews, a preview-only
integration, and an operator review command, and updates older Codex plugins
during installation. The local
Qwen agent remains available separately. `v*`
releases are produced by a tag-driven workflow with standalone
Linux/Windows binaries, checksums, CycloneDX SBOMs, and GitHub artifact
attestations. The commands below install the `v1.6.0` release tag and embed its
exact source commit. A source install from `main` uses the `1.6.0-dev` version.
See [release verification](docs/release.md).

### Windows 11 with WSL2

Prerequisites:

- Git and Go 1.27.4 or newer on Windows;
- WSL2 with an Ubuntu distribution;
- rootless Docker inside Ubuntu for the optional sandboxed demo and local Qwen
  edit path, using cgroup v2, the `systemd` cgroup driver, delegated
  CPU/memory/PID controllers, and built-in seccomp.

Docker and Ollama are needed for Mirage's sandboxed demo and local Qwen edit
path. The model-neutral MCP proposal tools only need the installed Mirage
frontend and matching WSL backend.

The shortest supported Windows installation is:

```powershell
git clone --branch v1.6.0 https://github.com/MrGray17/Mirage.git
cd Mirage
.\scripts\install.ps1 -Version 1.6.0
```

For model-neutral plugin proposals, the installer is enough. `mirage setup`
prepares the separate sandboxed demo and local Qwen path.

The installer selects `Ubuntu` automatically when possible; use
`-Distribution <name>` only when several WSL distributions make the choice
ambiguous. It builds a native
Windows frontend and a Linux backend from the same source commit, installs them
under `%LOCALAPPDATA%\Mirage` and the selected WSL user's home, and records the
backend path in `%LOCALAPPDATA%\Mirage\config.json`. It does not install or
reconfigure WSL, Docker, Go, Git, or Ollama.

The installer updates PATH for the current session and future PowerShell
windows, so no restart is required. `mirage setup` downloads and verifies the
official digest-pinned demo, Qwen, and helper images. Prepare the local model
once, then verify the complete runtime environment:

```powershell
ollama pull qwen2.5-coder:1.5b
mirage version
mirage doctor
```

`mirage version` must report `mirage 1.6.0`, a full 40-character lowercase Git
commit, bridge protocol 1, and `platform=windows`. `mirage doctor` checks that
the WSL backend has the same version, commit, and bridge protocol. It must report
both `READY` and `EDIT READY` before the first local edit.

To upgrade later, fetch the desired clean release tag and rerun the same
PowerShell installer with its version. Never update only the frontend or only the WSL backend;
the frontend intentionally refuses a mismatched commit identity.

### Native Linux

Prerequisites for installation are Git and Go 1.27.4 or newer. The sandboxed
demo and local Qwen edit path also need the rootless-Docker security properties
listed above. Run:

```bash
git clone --branch v1.6.0 https://github.com/MrGray17/Mirage.git
cd Mirage
git status --short
MIRAGE_VERSION=1.6.0 ./scripts/install.sh
export PATH="$HOME/.local/bin:$PATH"
mirage version
```

For model-neutral plugin proposals, the Linux installer is enough;
`mirage setup` and `mirage doctor` check the separate Docker and Qwen runtime.

The status command should print nothing. `mirage version` must report version
`1.6.0`, the checkout's complete commit identity, and `platform=linux`.

## Quick deterministic demo

After installation and a successful `mirage doctor`, run the malicious fixture:

```bash
mirage run --open
```

Expected result:

```text
Agent attempted 4 effects. MIRAGE authorized 1, denied 3, and committed 1.
```

Run the matching benign fixture:

```bash
mirage run benign
```

Expected result:

```text
Agent attempted 1 effects. MIRAGE authorized 1, denied 0, and committed 1.
```

Each run prints `receipt_file`, `observatory`, and `real_workspace`. Verify the
receipt independently with:

```bash
mirage verify <receipt_file>
```

See [the competition operator guide](docs/competition-demo.md) for presentation
details.

## Quick local edit

After installing MIRAGE, running `mirage setup`, and starting Ollama, the normal
editing command is intentionally short:

```bash
mirage edit README.md "Add a concise verification section"
```

MIRAGE uses the current project directory, the local
`qwen2.5-coder:1.5b` model through the trusted Ollama broker, and a pinned
helper image. It shows the exact workspace and target file before launching.
After verification, it shows the proposed changed lines and file digests and
asks again before committing. Declining leaves the project file unchanged.
Use `--yes` only when you deliberately want to skip both prompts. On Windows,
run the same command from PowerShell; the frontend
translates the current Windows directory into the configured WSL distribution.

**Review the changed lines before approving.** MIRAGE verifies which file and
bytes may be committed; it cannot prove that the model understood your task.
The fixed 20-case local edit benchmark is still below unattended-edit quality.
For important files, make a backup or use version control and inspect the
result before proceeding.

This first local-agent workflow is deliberately scoped to **one existing
regular file per run**. The file path is the explicit authority boundary:
`mirage edit src/main.go "Add input validation"` cannot authorize changes to
other files. The current pinned agent uses a bounded batch of exact
replacements. The candidate agent image uses a bounded complete-file proposal
for files up to 1 KiB and exact replacements for larger files. Neither path
exposes append to the quick edit command. The
Qwen driver has no shell, Git, or network tools, and the
sandbox remains network-disabled. Multi-file editing is not part of this v1
command.

The public official Qwen runtime and helper are immutable built-in defaults;
`mirage setup` pulls and verifies them. Advanced users can override the agent
with `MIRAGE_QWEN_IMAGE` or `--image`, but overrides must use an immutable
`name@sha256:digest`. The exact model is fixed and there is no silent fallback.

## Use Mirage as a coding-agent plugin

The [one-command installer](#install-in-one-command) installs Mirage and
configures detected agents. If you prefer native plugin commands after
installing the executable, use:

| App | Install command |
| --- | --- |
| Codex | `codex plugin marketplace add MrGray17/Mirage --ref v1.6.0` then `codex plugin add mirage@mirage-marketplace` |
| Claude Code | `claude plugin marketplace add MrGray17/Mirage#v1.6.0` then `claude plugin install mirage@mirage-marketplace` |
| OpenCode 2 | `opencode plugin add 'github:MrGray17/Mirage#v1.6.0::path:integrations/opencode-plugin'` |

Restart the coding agent after installation. Ask it to use Mirage to edit one
existing text file. In Claude Code, `/mirage:edit` invokes the bundled skill.
The plugin starts the installed `mirage mcp` command and
does not install the executable itself. It uses the model already selected in
your app, whether that is a GPT, Claude, or another model.

For another MCP client, register the stdio command `mirage mcp`. For an app
without plugin or MCP support, use the JSON CLI described in the
[harness guide](docs/agent-harnesses.md).

The server exposes six tools. For a harness using any model, use the proposal pair:

- `mirage_preview_proposal` accepts the complete file text proposed by the
  model already running in your harness, and returns an escaped diff and hashes;
- `mirage_apply_proposal` commits that exact text after approval and hash checks.

These tools do not call a model inside Mirage. They require no Ollama model.
Mirage checks a bounded project snapshot, restricts the edit to one existing
regular file, and applies the approved bytes with a durable transaction. The
harness remains responsible for its own model execution and for using Mirage
instead of its other write tools.

The other tools are:

- `mirage_doctor` checks runtime and edit readiness;
- `mirage_preview_edit` runs the agent in a disposable workspace and returns a
  verified escaped diff plus source and proposed file SHA-256 digests;
- `mirage_edit_file` edits one explicitly authorized existing regular file only
  when its source and final bytes match the preview digests;
- `mirage_verify_receipt` independently verifies a Mirage receipt.

For the optional local Qwen edit pair, show the preview diff to the user. After approval, send the same file, task,
workspace, `before_sha256` as `expected_before_sha256`, and `after_sha256` as
`expected_after_sha256`, with `approved: true`. The write tool reruns Qwen and
refuses to commit if the source changed or the new proposal differs. It is marked as a destructive MCP tool
for clients that present approval UI, and still passes through Mirage's
rootless, network-disabled, exact-file transactional boundary. MCP annotations
are only UI hints and do not replace runtime enforcement.

Portable configuration examples and an Agent Plugins package are in
[`integrations/`](integrations/). See the complete
[coding-agent harness guide](docs/agent-harnesses.md) for schemas, behavior, and
security boundaries.

Apps without MCP support can invoke `mirage propose --workspace <project>` and
send one JSON request on stdin. The [harness guide](docs/agent-harnesses.md)
documents the request and response fields.

## Real local-Qwen proof

Ollama must already be installed and serving exactly `qwen2.5-coder:1.5b`.
On Windows, leave Ollama running on Windows; MIRAGE reaches its loopback API
through the trusted WSL interop broker while the agent sandbox remains
`network=none`.

Prepare the model once:

```powershell
ollama pull qwen2.5-coder:1.5b
ollama list
```

From a clean Linux or WSL2 checkout with Go 1.27.4+, rootless Docker, and an
existing GHCR login that can publish to the configured package, run:

```bash
./scripts/test-qwen-local.sh
```

This one-command acceptance performs the full local proof:

1. Checks the rootless Docker environment and exact local Ollama model.
2. Builds the scratch-based Qwen agent from the current clean source commit,
   publishes it, and pulls it back by immutable digest.
3. Uses the easy `mirage edit` CLI to apply a two-operation batch to one
   disposable README, then checks the exact resulting bytes.
4. Attempts a deliberately unauthorized README edit under a contract that
   permits a different file, and verifies both real files remain unchanged.
5. Verifies both the committed and rejected receipts and preserves the run
   summaries, logs, receipts, and Observatory files for inspection.

The script reuses the existing rootless Docker configuration and GHCR login;
it never asks for a token. It prints the immutable image value at the end for
reproducibility. Normal users do not need to configure it because the same
digest is built into `mirage edit`:

```bash
mirage edit README.md "Add a concise verification section"
```

To test a different trusted build in PowerShell, override it explicitly:

```powershell
$env:MIRAGE_QWEN_IMAGE = "registry.example/your-agent@sha256:<64-hex-digest>"
mirage edit README.md "Add a concise verification section"
```

The Windows frontend and WSL backend must be installed from the same source
commit. After installing or upgrading with `scripts/install.ps1`, run
`mirage version` and `mirage doctor`; the latter must report both `READY` and
`EDIT READY` before using `mirage edit` from Windows. The local
acceptance script validates the Linux/WSL product path; the final platform
release gate still includes a real PowerShell-to-WSL edit using the installed
frontend/backend pair.

Receipt paths printed by Windows runs may use WSL paths such as
`/home/user/.cache/mirage/runs/.../receipt.json`; pass that path directly to
`mirage verify` in PowerShell and the frontend routes verification to WSL.

See [the local Qwen guide](docs/qwen-local-agent.md) for detailed protocol,
security, evidence, and troubleshooting information.
Use [the Qwen edit-quality benchmark](docs/qwen-edit-benchmark.md) to measure
exact output and failure classes across 20 synthetic single-file tasks.
 
## Evidence and Observatory

Receipts bind run and contract identity, trusted time, effect accounting,
observed and committed mutations, verification/commit plans, the Effect Graph,
and their own SHA-256 identity. Receipt v1 covers the deterministic competition
flow; receipt v2 honestly represents committed and rejected real-agent runs.

The Observatory verifies a receipt before rendering it. It is self-contained,
escapes receipt-controlled strings, uses a restrictive CSP, performs no network
requests, and has no authority role. Its small CSP-hash-bound script is only
progressive enhancement over pre-rendered evidence.

## Trust model and limitations

The agent, model output, prompt, repository contents, and disposable workspace
are untrusted. The host control plane, OS kernel, rootless Docker daemon, MIRAGE
binary, contract issuer, and trusted clock are trusted.

MIRAGE v1 intentionally does **not** provide:

- general multi-file transactions, create/delete/mode-change commits, links,
  or special-object commits;
- a general shell-capable Qwen agent or extensible tool framework;
- complete ACL/xattr/ownership preservation;
- full receipt reconstruction after a host crash or an authenticated durable audit log;
- a complete signed/hash-chained durable audit log;
- universal syscall monitoring or syscall-perfect observation.

Final-state reconciliation is authoritative within the documented trusted-host
model, but a narrow final revalidation-to-replacement race against a
non-cooperating host process remains. Action logs describe the constrained
agent tool boundary; they are not universal syscall evidence and never grant
commit authority.

## Community

MIRAGE is being developed in public. Read the [roadmap](ROADMAP.md) to see what is shipped, experimental, and planned. Use [SUPPORT.md](SUPPORT.md) for help, the issue forms for reproducible bugs and product ideas, and [SECURITY.md](SECURITY.md) for private vulnerability reporting.

**License:** MIRAGE is licensed under the [Apache License, Version 2.0](LICENSE). Contributions are covered by Section 5 of that license unless separately agreed in writing. See [CONTRIBUTING.md](CONTRIBUTING.md) for contribution expectations.

## Repository map

- `internal/contracts`: canonical effect contracts and authorization
- `internal/runtime/docker`: rootless hostile-process containment
- `internal/runtime/tree` and `reconcile`: frozen final-state observation
- `internal/runtime/realcommit`: narrow trusted real-world commit
- `internal/runtime/qwenagent`: constrained untrusted local-model driver
- `internal/runtime/modelbroker`: trusted host-side provider boundary
- `internal/effectgraph`: deterministic causal evidence
- `internal/receipt`: receipt construction and verification
- `internal/observatory`: read-only evidence visualization
- `cmd/mirage`: product CLI

For a full end-to-end explanation of the implementation, security model, lifecycle, evidence, CLI, testing strategy, and current limits, read the [MIRAGE Project Deep Dive](docs/PROJECT_DEEP_DIVE.md). Detailed guarantees, designs, and operator instructions live in [`docs/`](docs/).

The [release acceptance guide](docs/release-acceptance.md) documents the opt-in rootless-Docker integration gate that should pass before cutting a release.

### Local crash recovery

The local commit path records durable metadata-only intent before replacement.
After interruption, use `mirage recover` to classify pending transactions without
replaying changes. Ambiguous attribution is reported as uncertain. See
[the transaction journal design](docs/crash-safe-commit-journal.md).

Inspect retained records with `mirage journal list`. Explicit pruning requires
an RFC3339 cutoff and `--confirm`; it removes only older `COMMITTED`/`ABORTED`
records and always retains unresolved recovery evidence.
