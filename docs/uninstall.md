# Remove Mirage conservatively

This is a manual removal guide for the current beta installers. It does not
claim that a clean-account removal test has passed. Before removal, stop
coding-agent sessions and all Mirage work. Inspect any pending transaction
journal and experimental batch recovery markers. Do not delete recovery
evidence or assume a missing marker proves success. Keep receipts and keys
you intend to retain.

## Remove the client integration first

Inspect the installed client inventory. Remove only the Mirage entry. For
Codex, the installer uses `codex plugin remove mirage@mirage-marketplace`
and `codex plugin marketplace remove mirage-marketplace`. Check the installed
client's help for supported commands. For Claude Code, use its plugin
management interface to uninstall the exact Mirage plugin and remove the
Mirage marketplace if no other entry uses it. For OpenCode, inspect
`opencode plugin list` and use `opencode plugin remove` with the exact
Mirage source shown by the inventory. Do not remove other plugins.
For manual MCP setups, remove only the Mirage server entry in the relevant
client configuration; preserve unrelated settings. Remove the portable
Mirage skill using the skill manager's documented procedure if installed.
Restart the client and verify the Mirage tool list is absent.

## Linux and WSL-native installations

The pinned Linux installer and source installer put the executable at
`$HOME/.local/bin/mirage`. Confirm that is the intended Mirage binary before
removing it; do not remove the whole bin directory or its shared PATH entry.
For an installation at a different path, follow its package manager or
installation procedure instead.

## Windows frontend with WSL backend

The pinned PowerShell installer uses these paths:

- `%LOCALAPPDATA%\Mirage\bin\mirage.exe`
- `%LOCALAPPDATA%\Mirage\config.json`
- In the selected WSL distribution: `$HOME/.local/share/mirage/bin/mirage`

Inspect the configuration before removal to confirm the selected distribution
and backend path. After stopping all clients, remove only the matching
frontend/backend binaries and configuration if you no longer need them.
Remove only the dedicated Mirage bin entry from your user PATH if desired.
Do not uninstall WSL, delete a distribution, remove other Linux binaries,
or recursively delete the Mirage directory. Keep rollback copies if an
upgrade failed and preserve recovery evidence until the transaction is resolved.

## Verify and retain state

Open a new terminal and check command discovery and the client plugin inventory.
An absent executable is not proof that all client registrations were removed.
Do not remove the Mirage transaction state directory, batch journals, private
keys, or evidence just to uninstall. Handle them separately under the recovery
and retention guidance.
