---
name: edit
description: Use Mirage to preview and apply one file change proposed by the model already running in this coding agent.
---

# Edit with Mirage

If `mirage_capabilities` is available, use it to discover the configured
workspace and proposal limits. For a fixed workspace, omit `workspace` in
both MCP calls and confirm that the returned workspace is the intended project.

Read the one existing regular text file the user wants changed. Prepare the
complete updated UTF-8 content, preserving the parts that should stay.

Call `mirage_preview_proposal` with the relative `file`, complete `content`,
and project `workspace`. Show its resolved workspace and escaped diff to the user and wait for explicit
approval of that exact change. A preview does not modify the project.

Only after approval, call `mirage_apply_proposal` with the same file, content,
and workspace; the preview's `before_sha256`, `after_sha256`, and `plan_hash`;
and `approved: true`. If the apply tool reports a conflict, read the file again
and prepare a new preview. Never reuse an old approval for changed content.

Do not use another write tool for the Mirage-controlled edit. The model runs in
this coding agent; Mirage does not call Qwen for these proposal tools. The
proposal path handles one existing UTF-8 file of at most 256 KiB per call. It
does not produce a Qwen execution receipt or sandbox this coding agent.
