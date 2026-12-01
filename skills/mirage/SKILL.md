---
name: mirage
description: Preview and apply one approved existing-file edit through Mirage, using the model already running in this agent.
---

# Edit with Mirage

If `mirage_capabilities` is available, use it to discover the configured
workspace and proposal limits. For a fixed workspace, omit `workspace` in
both MCP calls. Confirm that the returned workspace is the intended project.
If `backend_workspace` is present, show it for review; it is not a tool argument.

Use this skill when the user asks to make a Mirage-controlled file edit. The
`mirage` executable must be installed on this machine.

If capabilities report `mode: preview-only`, never invoke an apply tool or
fall back to the CLI or another write tool. Show the preview and provide the
operator with the complete `{"file":"...","content":"..."}` JSON request.
Ask the operator to run `mirage review-proposal --workspace DIR --request FILE`
in a separate trusted terminal. Stop after providing the request.

Read the one existing regular UTF-8 file to change. Prepare the complete new
content with this agent's current model. Preserve unrelated text.

If `mirage_preview_proposal` and `mirage_apply_proposal` are available, use
those tools. For an unscoped MCP server, pass the same explicit project
workspace selector in both calls. Otherwise, when MCP is unavailable, invoke `mirage propose --workspace <project>` with one
JSON request on stdin. Serialize JSON with a real JSON library; do not
interpolate complete file content into a shell command. The preview request is
`{"mode":"preview","file":"relative/path","content":"complete new text"}`.

Show the workspace, any backend workspace and returned `preview.diff` to the
user and wait for explicit approval of that exact change. Preview never modifies the project. Only after approval,
submit the same file and content with `mode: "apply"`, `approved: true`, and
`before_sha256`, `after_sha256`, and `plan_hash` from the nested `preview`
object. Apply rejects a changed source snapshot or changed content. If it
rejects, make a new preview and obtain approval again.

Use Mirage for the write rather than this agent's other file-write tools. The
proposal path handles one existing UTF-8 file up to 256 KiB per call. It does
not run Qwen, sandbox this agent's model, or produce a Qwen execution receipt.
