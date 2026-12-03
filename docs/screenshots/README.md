# README screenshot provenance

These PNGs are real xterm window captures taken on December 3, 2026, using
the published Mirage v1.5.1 Linux amd64 binary at commit
`d5f2f840514cd11cbf8bc2d87e0308cc69f48683`. The machine-readable version is
recorded in [capture-version.json](capture-version.json).

The commands ran in a disposable Ubuntu 24.04 container under rootless Docker.
Xvfb supplied the display; ImageMagick's `import -window` captured the actual
xterm pixels. The terminal uses DejaVu Sans Mono, a dark background and a cyan
shell prompt. The capture script prints the numbered walkthrough headings in
the terminal; those headings are demo labels, not Mirage's native UI. Mirage
and Git output is unedited. No output was composited or retouched into the PNGs.

- [mcp-check.png](mcp-check.png): `mirage version; mirage check`. The actual MCP
  handshake, capabilities and scratch-project preview pass. Agent registration
  is not checked because this container has no coding-agent CLI installed.
- [proposal-review.png](proposal-review.png): `mirage review-proposal` against
  an existing `shipping.py` in a disposable Git checkout. The sample fix makes
  shipping free at the threshold as well as above it (`> 50` becomes `>= 50`).
  The capture pauses at the approval prompt. This is the separate operator CLI
  review, not an agent conversation or a claim that a model generated the fix.
- [cancel-keeps-code.png](cancel-keeps-code.png): the operator enters `cancel`.
  Mirage refuses to apply; `git diff --exit-code` and an independent SHA-256
  comparison verify that the checkout and target file are unchanged.
- [stale-approval-blocked.png](stale-approval-blocked.png): a real preview is
  saved with simulated fixture approval. The demo changes a separate file,
  `settings.json`, before calling `mirage propose` with the saved hashes.
  Mirage rejects the stale plan. Git shows the newer settings; `cat` shows
  the original shipping rule. Independent assertions verify both file contents.
  The `approved: true` request is only a negative test in the disposable fixture;
  no actual user project or approved production change is involved.

To reproduce, use a disposable Ubuntu 24.04 environment with the published
`mirage` binary on `PATH`, this repository mounted at `/repo`, and a writable
output directory at `/captures`:

```bash
apt-get update
apt-get install -y --no-install-recommends \
  xvfb xterm xdotool x11-utils imagemagick fonts-dejavu-core git python3
bash /repo/scripts/capture-readme-screenshots.sh /captures
```

The capture script allocates a free X display and writes its sample workspace
under `/home`, separate from Mirage's `/tmp` staging root. It needs permission
to create that disposable workspace. Run it in the container.
