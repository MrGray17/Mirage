# Clean Windows and WSL2 installation gate

Use a new Windows account with WSL2 and Ubuntu first-run setup completed.
The account and its WSL user must not already have Mirage installed.

From a trusted Mirage checkout, run:

```powershell
.\scripts\verify-clean-windows-install.ps1
```

The test installs published v1.4.4, upgrades to v1.5.0-beta.1, verifies matching
frontend/backend identities and real MCP preview readiness, removes only the
two test binaries and bridge configuration, reinstalls, and checks MCP again.
Use `-Version VERSION` to test a subsequent published release. Native coding
client plugin lifecycle is a separate gate.

It refuses existing Mirage installations before making changes. On failure it
preserves diagnostics and stops; do not silently retry an uncertain mutation.
Successful completion leaves the target version installed and prints a result
with its exact source commit. Private local evidence is retained in a unique
temporary directory. Inspect it before sharing.

The script has been syntax-checked and its refusal to touch this host's existing
install has been tested. Its full clean-Windows lifecycle has **not** been run
on this host: the current account already has Mirage and lacks an administrator
token for provisioning a separate OS account. Do not count this gate as passed
until the script completes on the required environment.
