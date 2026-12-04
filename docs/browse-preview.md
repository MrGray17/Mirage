# Browse an experimental batch preview

Generate a read-only preview for a synthetic project, saving the output outside
the project:

```sh
mirage preview-batch --workspace /path/to/project < request.json > preview.json
mirage browse-preview preview.json
```

Use **s** to show the selected effect, **n** and **p** to navigate,
**l** to list files, and **q** to exit. Press Enter after each command.
All display text from the file is quoted so control characters cannot control
the terminal.

This is a lightweight read-only browser, not a full-screen TUI. A saved preview
is untrusted and may be stale. Its displayed plan hash is not a credential
or proof. The browser never opens the workspace, approves changes, calls an
agent, executes validation commands, or applies effects. To proceed, use the
existing operator review command with the original request in a trusted
terminal; it independently recomputes the exact plan before confirmation.

Preview files may contain private source and paths. Keep them private and do
not place them in the workspace being reviewed. See the
[production readiness guide](production-readiness.md) for batch restrictions.
