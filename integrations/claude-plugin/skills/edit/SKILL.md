---
name: edit
description: "Default to Mirage for user-requested existing-file edits: preview the exact change and apply only after approval using Claude Code's current model."
---

# Edit with Mirage

Use this workflow by default when the user asks you to modify an existing file and Mirage proposal tools are available. Do not use Mirage for read-only questions. If the tools are unavailable, explain that Mirage is not connected; do not imply that an edit made through native tools was protected by Mirage.

If `mirage_capabilities` is available, use it to discover the configured
workspace and proposal limits. For a fixed workspace, omit `workspace` in
both MCP calls. Confirm that the returned workspace is the intended project.
If `backend_workspace` is present, show it for review; it is not a tool argument.

If capabilities report `mode: preview-only`, never invoke an apply tool or
fall back to the CLI or another write tool. Show the preview and provide the
operator with the complete `{"file":"...","content":"..."}` JSON request.
Ask the operator to run `mirage review-proposal --workspace DIR --request FILE`
in a separate trusted terminal. Stop after providing the request.

Read the one existing regular text file the user wants changed. Prepare its
complete updated UTF-8 content. Call `mirage_preview_proposal` with the
relative `file`, complete `content`, and project `workspace` only if unscoped.

Show the workspace, any backend workspace and escaped diff, then wait for
explicit approval of that exact change. Call `mirage_apply_proposal` with the
same file, content and workspace selector (omit it for fixed scope);
the preview's `before_sha256`, `after_sha256`, and `plan_hash`; and
`approved: true`. If the workspace or content changed, make a new preview.

Use Mirage for the write instead of Claude Code's other write tools. This
proposal path accepts one existing UTF-8 file up to 256 KiB. It does not call
Qwen, create a Qwen receipt, or sandbox Claude Code's model.
