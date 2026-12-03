# Production acceptance evidence

These observations narrow the remaining work. They do not certify all clients
or promote the beta to production.

## 2026-12-02: fixture and Codex CLI checks

- Fixed the manual acceptance harness to keep its project outside the system
  temporary root. The exact project is preflighted before operator steps.
- Regression tests pass against the published Linux beta binary under WSL2:
  reject overlapping roots; create a home fixture; preview without mutation.
- Published Linux binary lifecycle passed in an isolated home and config:
  install v1.4.4, upgrade to v1.5.0-beta.1, remove only the binary, reinstall,
  and verify MCP readiness. Unrelated shell settings and executables survived.
  This was not a clean OS account or a client plugin lifecycle test.
- Codex CLI 0.173.0-alpha.4.1 on Windows x64, using a temporary fixed-workspace
  MCP configuration and Mirage 1.5.0-beta.1, discovered capabilities and returned
  the expected preview, hashes and Windows/WSL workspace mapping.
- The synthetic apply attempt remained incomplete. The client refreshed the
  same preview, then stopped because execution policy blocked its required file
  reads. This is a failed acceptance attempt, not an apply pass.
- Native plugin installation, interactive human decline/approval, clean OS
  accounts and Claude/OpenCode client round trips were not established by this
  test. No client is promoted to Verified on this evidence.

Raw transcripts stay local because they contain environment paths. Use
`scripts/accept-client.py` on a clean client account with the required read
permissions to finish the witnessed acceptance procedure. Do not bypass an
execution-policy rejection or replace missing evidence with a simulated client.
