# MCP production gate assessment: 2026-12-02

Target: cooperative single-file MCP plugin. Experimental batch execution is
excluded from the production claim. Source: f26802a5534ccf2fa3194b513d33aebf7037ed58.
Published binaries tested: v1.5.0-beta.1, source 5ee0faa66422793734f34f86ea68e410e3fa9fff.

## Passed

- Full Linux race suite and vet on current merged source, plus Windows CLI/WSL
  bridge race tests and vet. Main-branch CI passed on the source above.
- Published Windows binary: real MCP handshake, capability discovery and
  unchanged-scratch preview.
- Current Codex host's native Mirage connection: capabilities, exact preview,
  user approval, successful apply, independent SHA-256 and exact-byte checks,
  unchanged unrelated file and file set. Reusing the consumed preview failed.
  This session loaded plugin skill v1.4.0 with the v1.5.0-beta.1 server; the host
  application version was not independently pinned. This is not acceptance of
  a freshly restarted v1.5.0-beta.1 native plugin application.
- Codex CLI 0.173.0-alpha.4.1: isolated native plugin install of v1.5.0-beta.1,
  reported version and enabled state, removal, and reinstall. An unrelated
  approval-policy configuration remained intact.
- Actual published PowerShell installer: native plugin upgrade from v1.4.4 to
  v1.5.0-beta.1 in that isolated Codex configuration, with its MCP readiness check
  passing and the unrelated configuration preserved. The active host's
  configuration and credentials were not replaced. These operations required
  no model-provider credentials in the isolated configuration.
- Published Linux installer: isolated-home binary install, upgrade from
  v1.4.4, removal, reinstall, and MCP checks, preserving unrelated shell/bin data.

## Remaining production release gates

- Repeat the full native plugin workflow in a freshly restarted application
  loading the release's plugin version, and record the application version.
- Observe an explicit decline in that client and verify no mutation, then a
  fresh preview and exact approved apply. Automated unapproved/stale-request
  rejection and waiting-before-approval evidence do not replace this step.
- Complete clean OS-account lifecycle acceptance on each advertised production
  platform. Isolated configuration/home tests are useful but not clean OS tests.
- Run Claude Code and OpenCode application acceptance before claiming them
  Verified. Generic MCP protocol tests do not certify every client or model.
- Rerun tagged-source verification and public artifact smoke checks for the
  final stable tag before announcing that release.

## Decision

No newly reproduced code failure in the tested MCP scope. Retain beta status
until the remaining application and clean-account gates have evidence. Do not
describe this assessment as verification of every harness, model, platform,
power-loss behavior, or experimental batch authorization deployment.

The separate Codex CLI apply attempt recorded in production-acceptance-results.md
remains incomplete because execution policy denied its reads. The successful
direct host test above is separate evidence and does not rewrite that failure.
Raw local transcripts and isolated test configurations are retained privately;
they contain environment paths and are not intended as public telemetry.
