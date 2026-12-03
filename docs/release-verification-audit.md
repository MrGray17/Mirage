# Release verification audit

Scope: the cooperative MCP plugin, evaluated on Windows x64 and Ubuntu WSL2.
Experimental batch execution is outside the production claim.

## Verified evidence

- All six v1.5.0-beta.1 binary/SBOM assets match SHA256SUMS. GitHub attestations
  verify all three binaries against source commit
  5ee0faa66422793734f34f86ea68e410e3fa9fff and the release workflow.
- Windows and Linux published binaries pass their real MCP readiness checks.
- Current main at f26802a5534ccf2fa3194b513d33aebf7037ed58 passed a fresh
  rootless acceptance run: GitHub Actions run 46991834463.
- Direct host preview, user-approved exact apply, unchanged unrelated bytes,
  and stale-preview rejection are recorded in production-readiness-2026-12-02.md.
- Codex CLI isolated native plugin install, upgrade, removal and reinstall
  passed without replacing active credentials or unrelated configuration.
- OpenCode CLI 2.4.3 installed the published plugin in isolated XDG directories.
  After asynchronous startup, its inventory listed Mirage at source revision
  5ee0faa and its MCP status was connected. Native removal and reinstall passed.
- OpenCode 2.4.3 with its listed opencode/deepseek-v4.1-flash-free model called
  the actual Mirage capabilities and preview tools. The returned workspace,
  outcome and before/after digests matched the synthetic fixture. Its files
  remained unchanged. A scripted decline caused no apply call or file changes.
  After the user approved the exact diff, workspace and plan, the native client
  invoked Mirage apply and returned COMMITTED for that plan. Independent checks
  confirmed exact bytes and an unchanged unrelated file and complete file set.
- Claude Code 2.1.145 authenticated in the interactive WSL shell, installed
  the pinned plugin in an isolated config, connected to Mirage and called its
  capabilities and preview tools. Its reported model was deepseek-v4-pro.
  Outcome, workspace, exact hashes and unchanged file set were independently
  verified. Native plugin removal/reinstall passed. The scripted-decline test
  made no apply call or file changes. After exact user approval, the native
  client applied through Mirage; its COMMITTED plan and exact resulting bytes,
  unrelated file and complete file set were independently verified.

## Findings fixed in this change

- Govulncheck identified GO-2026-5024 in the required x/sys v0.41.0 module.
  Neither platform scan found reachable affected code. Updated to fixed
  v0.44.0; Linux and Windows scans then reported no vulnerabilities.
- Real OpenCode inventory is ID VERSION SOURCE, not the synthetic
  ID enabled SOURCE used by earlier tests. Registration now accepts bounded
  hexadecimal Git revisions and derives the requested release from its pinned
  source tag. This is registration evidence, not package authenticity.
- OpenCode may return an empty inventory before startup finishes. Read-only
  checks now poll with a fixed retry bound and respect the existing deadline.
  Regression tests cover delayed inventory, cancellation and actual Windows
  client invocation. Unknown revisions and disabled entries are not accepted.

## Incomplete gates

- The earlier Claude authentication failure was specific to a non-interactive
  shell: the user's interactive startup environment authenticated successfully.
  Retain that failed attempt as an environment diagnostic, not a client failure.
- Clean OS-account lifecycle and a freshly restarted host loading the current
  release plugin version remain unverified. Isolated configurations are not
  clean OS accounts.
- Linux arm64 checksums and provenance are verified; native arm64 execution
  was not performed on this x64 machine.
- A future stable tag needs its own release workflow and public artifact checks.

The native-client tests above passed on this host with isolated application
configurations. Clean OS-account and native arm64 execution remain open. Do not
reinterpret these unrun environments as passing or claim universal compatibility.
