# README screenshot provenance

These PNGs are real xterm window captures taken on December 3, 2026, using
the published Mirage v1.5.1 Linux amd64 binary at commit
`d5f2f840514cd11cbf8bc2d87e0308cc69f48683`. The machine-readable version is
recorded in [capture-version.json](capture-version.json).

The commands ran in a disposable Ubuntu 24.04 container under rootless Docker.
Xvfb supplied the display; ImageMagick's `import -window` captured the actual
xterm pixels. The terminal uses DejaVu Sans Mono and a dark background.
The images have no composited output, annotations, or retouched text.

- [mcp-check.png](mcp-check.png): `mirage version; mirage check`. The actual MCP
  handshake, capabilities and scratch-project preview pass. Agent registration
  is not checked because this container has no coding-agent CLI installed.
- [proposal-review.png](proposal-review.png): `mirage review-proposal` against
  an existing README in a disposable example project, paused at the approval
  prompt. After capture, the script enters `cancel` and checks that the file's
  SHA-256 is unchanged. This is the separate operator CLI review, not an agent
  conversation or an applied change.

To reproduce, use a disposable Ubuntu 24.04 environment with the published
`mirage` binary on `PATH`, this repository mounted at `/repo`, and a writable
output directory at `/captures`:

```bash
apt-get update
apt-get install -y --no-install-recommends \
  xvfb xterm xdotool x11-utils imagemagick fonts-dejavu-core
bash /repo/scripts/capture-readme-screenshots.sh /captures
```

The capture script allocates a free X display and writes its sample workspace
under `/home`, separate from Mirage's `/tmp` staging root. It needs permission
to create that disposable workspace. Run it in the container.
