# Connect coding-agent harnesses to Mirage

Mirage exposes a local Model Context Protocol server over stdio. It uses the
same installed `mirage` executable and the same Windows-to-WSL backend as the
interactive CLI. The harness selects and runs its own model. Mirage never
needs that model's provider credentials for proposal tools.

## Prerequisites

Install Mirage. On Windows, the installer provides the WSL backend. The
model-neutral proposal tools require neither Ollama nor a Qwen image at run
time. For the optional local Qwen edit tools, prepare the runtime and model:

```text
mirage setup
ollama pull qwen2.5-coder:1.5b
mirage doctor
```

`EDIT READY` reports readiness for the local Qwen path. It is not required for
the proposal tools.

## First five minutes

The shortest path uses the model already selected in your coding agent. Mirage's
model-neutral proposal workflow does not need Docker, Ollama, a provider API key,
or a second model.

1. Install Mirage with the one-command installer linked from the README.
2. Run mirage check. On the enhanced build, this starts the real stdio MCP
   server, lists its tools, reads its capabilities, previews a harmless change
   in a private scratch project, and confirms that the scratch file stayed
   unchanged. It does not apply the preview.
3. If you use Codex, Claude Code, or OpenCode, the enhanced build can also
   verify the CLI's plugin registration:
   mirage check --agent codex, mirage check --agent claude,
   mirage check --agent opencode, or mirage check --agent auto.
   The check requires an enabled Mirage entry and a reported version; use `--plugin-version VERSION` to require an exact release. It cannot prove that an
   already-running GUI process has reloaded the plugin.
4. Restart the agent, open a Git repository, and ask:

   > Use Mirage for this edit. Pick one small existing text file in this repository, propose one useful improvement through mirage_preview_proposal, show me the exact diff, and wait for my approval. Do not use native write tools for this edit.

5. Review the exact diff. Approve only if it is correct. Then inspect the
   resulting project with git diff -- path/to/file (substitute the actual file path).

A successful local check proves the installed Mirage binary can speak MCP and
perform a no-write preview. It does not prove a particular agent client loaded
the plugin, nor does it make the agent itself sandboxed. The cooperative plugin
controls only writes routed through Mirage; independent native write tools and
shell commands remain outside that boundary.

## Compatibility status

| Harness | Integration available | Current evidence | Compatibility status |
|---|---|---|---|
| Codex | Native plugin and installer | Direct host MCP preview/approved apply and stale rejection; CLI 0.173.0-alpha.4.1 isolated plugin lifecycle; separate CLI apply attempt blocked by execution policy | Tested combinations only; a freshly restarted same-version native CLI apply remains unverified |
| Claude Code | Native plugin and installer | 2.1.145 in interactive Ubuntu/WSL2; pinned beta plugin with deepseek-v4-pro: preview, scripted decline, user-approved exact apply and native plugin lifecycle | Native round trip verified on the recorded setup; clean Windows account remains provisional |
| OpenCode | Native plugin and installer | 2.4.3 with pinned beta plugin and opencode/deepseek-v4.1-flash-free: preview, scripted decline, user-approved exact apply and native plugin lifecycle | Native round trip verified on the recorded setup; clean Windows account remains provisional |
| Cursor | Manual MCP configuration | Configuration example only; no real Cursor client round trip | Experimental |
| Other MCP clients | Manual stdio configuration | Protocol behavior is tested with the MCP SDK, not with every host client | Client compatibility unverified |

These application tests used v1.5.0-beta.1 artifacts. v1.5.1 adds the tested
OpenCode inventory/startup corrections and a dependency security update. The
tagged release runs its own source gate; published-asset smoke results are
recorded in its release notes. See [the audit](release-verification-audit.md).

The enhanced `mirage check --agent` command inspects the installed CLI's plugin
inventory. A successful result means **registered**, not **verified**. A client
becomes verified only after a pinned real-client acceptance test confirms that
the application loads the plugin, discovers Mirage tools, performs a preview,
waits for explicit approval, applies the exact approved content, and produces
the expected bytes in a disposable repository.

Do not describe all MCP-compatible clients as supported merely because they can
launch a stdio process. Configuration, plugin registration, and end-to-end
client compatibility are separate claims.

## Install a plugin

The shortest setup is the [one-command installer](../README.md#install-in-one-command),
which downloads Mirage and configures detected coding agents. To use native
plugin commands after installing the Mirage executable:

```text
Codex:      codex plugin marketplace add MrGray17/Mirage --ref v1.6.0
            codex plugin add mirage@mirage-marketplace
Claude Code: claude plugin marketplace add MrGray17/Mirage#v1.6.0
             claude plugin install mirage@mirage-marketplace
OpenCode 2: opencode plugin add 'github:MrGray17/Mirage#v1.6.0::path:integrations/opencode-plugin'
```

Restart the app and ask it to use Mirage to edit one existing file. In Claude
Code, `/mirage:edit` invokes the bundled skill. The plugin starts the local
Mirage MCP server. The
OpenCode plugin registers that server through its MCP transform. None of the
plugins bundles the Mirage executable or chooses a model for the user.

Other shell-capable coding agents can install the portable skill with
`npx skills add MrGray17/Mirage@v1.6.0 --skill mirage -g` after installing Mirage. It
uses the JSON CLI when the harness has no Mirage MCP connection.

## Connect another harness

Any MCP client can start Mirage with this stdio command:

```text
mirage mcp
```

Apps without MCP support can call the same path through
`mirage propose --workspace <project>`, passing one JSON object on stdin. For
preview, send `{"mode":"preview","file":"note.txt","content":"new text\n"}`.
For apply, repeat the file and content with `"mode":"apply"`,
`"approved":true`, and `"before_sha256"`, `"after_sha256"`, and `"plan_hash"`
from the preview result. The CLI writes one JSON `mirage.external-proposal/v1`
result on stdout; `outcome` is `PREVIEW` or `COMMITTED`.

Common CLI registrations are:

```text
claude mcp add --transport stdio --scope user mirage -- mirage mcp
codex mcp add mirage -- mirage mcp
opencode mcp add mirage --global -- mirage mcp
```

Checked-in configuration examples are available under `integrations/`. The
Codex, Claude Code, and OpenCode plugin packages are in
`integrations/agent-plugin/`, `integrations/claude-plugin/`, and
`integrations/opencode-plugin/`. OpenCode 1 users can use the native MCP
configuration example in `integrations/opencode.jsonc`.

## Cursor and other stdio clients

After installing the Mirage executable, merge the `mirage` entry from
[`integrations/cursor.mcp.json`](../integrations/cursor.mcp.json) into your
Cursor project `.cursor/mcp.json` or global `~/.cursor/mcp.json` configuration.
Preserve other server entries. See the [Cursor MCP documentation](https://cursor.com/docs/mcp).
Restart the client and use its tool discovery to confirm Mirage is connected.
This is an experimental manual MCP configuration, not a published Cursor
marketplace plugin. The configuration is checked against the documented stdio
fields, but a real Cursor client round trip has not yet been verified.

To restrict the editing tools to a particular project, an operator can configure
`mirage mcp --workspace /absolute/path/to/project` (use a native Windows path
for the Windows frontend). Omit the `workspace` tool argument when using this
mode, or repeat the exact `fixed_workspace` from capabilities. A different
explicit workspace argument is rejected. In scoped MCP previews, `workspace`
is the reusable frontend selector; if the resolved backend path differs,
`backend_workspace` preserves that path for review (for example, Windows
`C:\project` versus WSL `/mnt/c/project`). Never pass `backend_workspace`
as the workspace argument. The diff and hashes continue to describe the
actual backend change. This restricts workspace selection through Mirage's
edit API; it is not an OS sandbox, does
not constrain the agent's other tools, and does not pin a directory inode across
requests. Configure the server in a trusted client configuration, not one that
the agent can silently change.

## Generic configuration generator

For builds containing this command, run:

```text
mirage integration-config --workspace /absolute/path/to/project
mirage integration-config --client codex --workspace /absolute/path/to/project
mirage integration-config --client opencode --workspace /absolute/path/to/project
```

The default output is an `mcpServers` JSON configuration for clients using that
convention (including Cursor and Claude Code). Codex output is TOML and the
OpenCode output follows the checked-in `mcp.servers` configuration example.
All use the current executable's absolute path, avoiding GUI PATH lookup
problems. Inspect and merge the output into the client's configuration;
the generator does not install clients or overwrite configuration files.
Actual client compatibility must be validated in the target client.

## Operator review mode

For an agent that should only propose via MCP, generate a fixed-scope configuration:

```text
mirage integration-config --workspace /absolute/path/to/project --preview-only
```

The server advertises only capability discovery and preview tools (`mirage_capabilities`, `mirage_preview_proposal`, and `mirage_preview_batch` on builds with batch preview).
Its MCP endpoint cannot invoke an apply tool or the local Qwen tools.
The operator can save the agent's proposed complete file content as a JSON file
with exactly these fields (keep the request outside the workspace):

```json
{"file":"note.txt","content":"new text\n"}
```

Then, in a separate trusted terminal, the operator runs:

```text
mirage review-proposal --workspace /absolute/path/to/project --request proposal.json
```

Mirage recomputes the preview itself, presents its escaped diff and requires
the operator to type `apply` followed by Enter. It applies the identical in-memory
request and preview hashes; a changed visible workspace snapshot is rejected
by the existing commit path. There is no skip-confirmation flag.

This separates MCP invocation authority, not human identity.
An agent with shell access under the same OS account can still run other commands,
write files directly, or launch its own Mirage process. Use a trusted client with
restricted tools, or the isolated runtime for stronger enforcement. Do not
treat the terminal prompt as a cryptographic human approval mechanism.

## Experimental batch planning

New builds expose `mirage_preview_batch` (also available in preview-only mode)
and `mirage preview-batch --workspace DIR < request.json`. Example:

```json
{"changes":[{"operation":"MODIFY","file":"a.txt","content":"new text\n"},{"operation":"CREATE","file":"b.txt","content":"new file\n"},{"operation":"DELETE","file":"old.txt"}]}
```

The result is a deterministic, workspace-bound read-only plan. There is no MCP
batch apply. On experimental Linux builds, a trusted operator can run
`mirage review-batch --workspace DIR --request FILE` in a separate terminal,
review the exact effects and explicitly confirm. This is a recoverable sequence,
not atomic visibility. It also assumes no non-cooperating process is concurrently
writing the real workspace; the cooperative lock does not stop arbitrary editors,
build tools, or shell processes. Do not emulate a batch transaction with repeated
single-file applies. Use `mirage inspect-batch --workspace DIR` for interrupted transactions with a retained marker. If the endpoint was synced but marker cleanup durability is uncertain, the command reports a distinct error; the marker may be absent. Preserve the original plan and error, verify the workspace, and do not retry automatically.
For an independently controlled signer/executor deployment, the experimental
`authorize-batch` and `apply-authorized-batch` commands support expiring,
one-time Ed25519 approvals. Neither command is an MCP tool. The executor must
own the trusted public key, private replay ledger and invocation arguments;
same-account shell access is not an enforcement boundary. The signer private
key must be owner-only and the persistent replay ledger must be protected from
the agent. See
[production readiness](production-readiness.md) for the deployment constraints.

## Tools


### `mirage_capabilities`

Read-only, versioned `mirage.integration-capabilities/v1` response describing
cooperative or preview-only mode, MCP apply availability, edit scope, maximum file/content/review size,
approval model and the absence of native tool interception or external-agent
sandboxing. This does not check platform readiness; use `mirage_doctor` for
runtime diagnostics. This tool is available in v1.4.3 and later.

### `mirage_doctor`

Read-only readiness check. `edit_ready: true` is required only for the local
Qwen edit tools.

### `mirage_preview_proposal`

Pass `file`, complete UTF-8 `content` proposed by the harness's current model,
and optionally `workspace`. The file must exist and be a regular file. Mirage
returns a quoted diff, source and proposed SHA-256 digests, and a plan hash.
It does not modify the project. Show the resolved workspace and diff to the user.

### `mirage_apply_proposal`

After approval, pass the same `file` and `content`, and the same `workspace`
selector (omit it for fixed scope if omitted during preview), plus
`before_sha256`, `after_sha256`, and `plan_hash` from the preview and
`approved: true`. Mirage rejects changed content, a changed project snapshot,
or a missing approval assertion. A successful response says `COMMITTED`.
The plan hash binds the resolved workspace path, visible baseline, target and
exact bytes. Previews produced by older builds must be regenerated after an
upgrade; identical files in different projects cannot share approval hashes.
This path accepts up to 256 KiB of UTF-8 text without NUL bytes. It does not
produce the Qwen run receipt or claim to sandbox the harness's model.

### `mirage_preview_edit`

Pass `file`, `task`, and optionally `workspace` and `output_dir`. Mirage runs
Qwen in a disposable workspace and returns an escaped diff plus
`before_sha256` and `after_sha256`. It does not commit the proposed change.
Show the diff to the user before requesting approval.

### `mirage_edit_file`

Edits exactly one existing regular file. Inputs are `file`, `task`, optional
`workspace`, optional `output_dir`, `expected_before_sha256`,
`expected_after_sha256`, and `approved`. Supply both digests from the approved
preview, with the same file, task, and workspace selector (omit it for fixed
scope if omitted during preview). The caller must set
`approved: true` only after the user approved that preview. Qwen runs again;
Mirage rejects a changed source or different proposed file before commit.

The tool returns a structured `mirage.agent-run/v2` result. A successful result
contains `outcome: COMMITTED`, `receipt_valid: true`, the receipt identity, and
paths to the receipt and verified Observatory.

### `mirage_verify_receipt`

Read-only independent verification of one receipt path.

## Cooperative review versus bounded autonomy

The plugin path in this guide is the **cooperative MCP integration**. It is
designed to make reviewable edits easy with the model the developer already
uses. It controls only operations routed through Mirage; it does not intercept
native file writes, shell commands, or other independent agent capabilities.
A user approval in this mode is not an independent security boundary against an
unrestricted agent.

For low-prompt autonomous execution, use the **enforced runtime** on a supported
host and adapter. The agent works in a disposable workspace; a declared
contract bounds the effects that may reach the real project; Mirage independently
reconciles the final state and commits only authorized effects. The intended
experience is one review of the final effect set, not approval prompts for every
internal tool call. This guarantee applies only to the documented runtime,
adapter, and host assumptions.

## Security boundary

MCP is an invocation protocol, not the security boundary. Tool annotations help
clients present approvals, but Mirage does not trust them for enforcement.
For proposal tools, Mirage validates the exact target, snapshots the project,
reviews one file's content, and commits with a workspace lock and durable
transaction. The model executes in the harness, outside Mirage's sandbox.
For local Qwen edit tools, Mirage runs Qwen in a rootless network-disabled
sandbox and reconciles the frozen filesystem before commit.

The MCP server cannot transparently intercept a harness's separate built-in
write tools. To obtain Mirage guarantees, configure or instruct the harness to
use `mirage_apply_proposal` or `mirage_edit_file` for the edit. Running a complete third-party CLI inside
Mirage remains the advanced `mirage run agent` path and requires a separately
built, digest-pinned, acceptance-tested agent image.

A verified policy rejection returns a structured `REJECTED` result over MCP, even though the direct CLI uses a nonzero exit. `COMMITTED_INCOMPLETE` means a real file replacement succeeded but a subsequent operation failed; inspect reality and evidence before retrying. The MCP `approved` field is a caller assertion, not independent proof of human consent. Only connect trusted harnesses that enforce explicit user approval.

Native Linux MCP edits propagate request cancellation to the runtime, preserve independent cleanup deadlines, and check cancellation before the final file replacement. A cancellation after replacement cannot undo it. Windows/WSL still requires a cooperative backend cancellation protocol; the frontend does not kill a mutating backend merely because the MCP request was canceled. Read-only WSL probes have bounded deadlines.

## Troubleshooting

- `mirage` not found: open a new terminal after installation. If a GUI client
  still cannot find it, use the absolute executable path emitted by
  `mirage integration-config` on builds containing that command.
- On Windows, WSL2 and a matching installed Linux backend are required. If
  Ubuntu is missing, run `wsl --install -d Ubuntu` from an elevated terminal,
  complete Ubuntu's first-run setup and rerun the installer.
- On builds containing `mirage check`, run it to test the real model-neutral
  preview in a private scratch project. `PLUGIN PREVIEW READY` means the
  binary and its proposal backend can preview; it does not verify agent
  registration, apply, or the optional sandboxed Qwen path.
- If an agent reports no Mirage tools, restart it and inspect its MCP tool
  list. Expect `mirage_capabilities` on new builds. A preview-only configuration
  deliberately has no apply tool. Do not bypass that mode by using native writes.
- If local Qwen editing is intended, use `mirage doctor` instead; it checks
  the separate runtime and model prerequisites.

## Headless client approval limits

Mirage's exact-preview approval and the host client's permission to invoke a
write-capable MCP tool are separate decisions. In the tested native Codex CLI
0.173.0-alpha.4.1, `codex exec` with `approval_policy="never"` refused
`mirage_apply_proposal` before calling the server. The file remained unchanged.
A natural-language approval of the diff does not override that client policy.
Use an interactive client and approve its own tool prompt when requested; do
not treat a blocked headless apply as a successful integration test. Current
[Codex MCP configuration](https://learn.chatgpt.com/docs/extend/mcp?surface=cli)
documents separate tool-permission controls, whose behavior must be tested on
the installed client version. This release does not change user-wide approval
policies or preauthorize every tool.
