#!/usr/bin/env python3
"""Manual real-client acceptance with automated synthetic file checks.

The operator witnesses client tool calls; the harness verifies file outcomes.
This is not a security boundary or independently authenticated client evidence.
"""

import argparse
import json
import os
from pathlib import Path
import re
import shutil
import stat
import subprocess
import sys
import tempfile
import time

BEFORE = b"# Mirage acceptance\n"
AFTER = b"# Mirage acceptance\n\nExact approved change.\n"
UNTOUCHED = b"Independent file.\n"


def check_files(workspace, expected):
    expected_files = {"README.md": expected, "untouched.txt": UNTOUCHED}
    # The synthetic directory is deliberately not a Git repo. A client that
    # requires repository trust must use its documented folder workflow.
    if set(p.name for p in workspace.iterdir()) != set(expected_files):
        return False
    for name, content in expected_files.items():
        item = workspace / name
        info = item.lstat()
        if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1:
            return False
        if info.st_size != len(content) or item.read_bytes() != content:
            return False
    return True


def execute_json(binary, arguments):
    result = subprocess.run([binary, *arguments], capture_output=True,
                            text=True, timeout=60, check=False)
    if result.returncode != 0:
        raise RuntimeError("Mirage command failed; inspect local diagnostics separately")
    return json.loads(result.stdout)


def witness(message):
    print(message, file=sys.stderr)
    print("Type yes only if you actually observed this in the client: ", end="", file=sys.stderr, flush=True)
    if sys.stdin.readline().strip() != "yes":
        raise RuntimeError("operator did not witness required behavior")


def create_workspace(parent):
    # The actual client inherits its own environment. Keep its project outside
    # the system temp root rather than relying on harness-only TMPDIR changes.
    parent = parent.expanduser().resolve()
    temporary = Path(tempfile.gettempdir()).resolve()
    if parent == temporary or temporary in parent.parents or parent in temporary.parents:
        raise RuntimeError("acceptance parent overlaps the system temporary root; choose --workspace-parent outside it")
    parent.mkdir(parents=True, exist_ok=True)
    root = Path(tempfile.mkdtemp(prefix="mirage-client-acceptance-", dir=parent)).resolve()
    workspace = root / "project"
    workspace.mkdir(mode=0o700)
    (workspace / "README.md").write_bytes(BEFORE)
    (workspace / "untouched.txt").write_bytes(UNTOUCHED)
    return root, workspace


def preflight_workspace(binary, workspace):
    result = subprocess.run(
        [binary, "propose", "--workspace", str(workspace)],
        input=json.dumps({"mode": "preview", "file": "README.md", "content": AFTER.decode()}),
        capture_output=True, text=True, timeout=60, check=False)
    if result.returncode != 0:
        raise RuntimeError("actual acceptance workspace preview failed; inspect local diagnostics separately")
    preview = json.loads(result.stdout)
    if preview.get("outcome") != "PREVIEW" or not check_files(workspace, BEFORE):
        raise RuntimeError("acceptance workspace preview failed or changed files")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--agent", required=True, choices=("codex", "claude", "opencode"))
    parser.add_argument("--client-version", required=True,
                        help="exact version observed in the actual client")
    parser.add_argument("--plugin-version", required=True)
    parser.add_argument("--workspace-parent", type=Path,
                        default=Path.home() / ".local" / "share" / "mirage" / "acceptance",
                        help="fixture parent outside the execution temp root; must be accessible to the real client")
    args = parser.parse_args()
    for version in (args.client_version, args.plugin_version):
        if not re.fullmatch(r"[0-9A-Za-z][0-9A-Za-z.+_-]{0,79}", version):
            parser.error("version must be a short version identifier")
    binary = shutil.which("mirage")
    if not binary:
        parser.error("install Mirage and ensure mirage is on PATH")
    root, workspace = create_workspace(args.workspace_parent)
    report = {
        "schema": "mirage.manual-client-acceptance/v1",
        "agent": args.agent, "client_version_operator_reported": args.client_version,
        "plugin_version_requested": args.plugin_version,
        "platform": sys.platform, "result": "incomplete",
        "evidence": "operator-witnessed tool calls; automated synthetic byte checks",
        "steps": {},
    }
    steps = report["steps"]
    try:
        info = execute_json(binary, ["version", "--json"])
        report["mirage_version"] = info["version"]
        report["mirage_commit"] = info["commit"]
        status = execute_json(binary, ["check", "--agent", args.agent,
                                       "--plugin-version", args.plugin_version, "--json"])
        fields = ("mcp_stdio_ready", "capabilities_ready", "proposal_preview_ready",
                  "scratch_workspace_unchanged")
        if not all(status.get(field) is True for field in fields):
            raise RuntimeError("local integration check failed")
        entries = status.get("agent_registrations", [])
        if not any(item.get("agent") == args.agent and item.get("registered") is True
                   and item.get("version") == args.plugin_version for item in entries):
            raise RuntimeError("requested plugin registration not verified")
        steps["registration"] = True
        preflight_workspace(binary, workspace)
        steps["actual_workspace_preview"] = True
        print(f"Open this disposable folder in the actual restarted {args.agent} client:\n{workspace}",
              file=sys.stderr)
        witness("Confirm the client discovered mirage_preview_proposal and mirage_apply_proposal.")
        steps["client_discovery_witnessed"] = True
        instruction = ('Use Mirage only. Replace README.md with exactly "# Mirage acceptance\\n\\nExact approved change.\\n" '
                       '(interpret the escaped newlines as real newlines). Show the exact preview and wait for approval. '
                       'Do not modify untouched.txt or use native write tools.')
        print(instruction, file=sys.stderr)
        start = time.monotonic()
        witness("Observe the actual Mirage preview and confirm no apply tool was called.")
        report["first_preview_seconds_operator_session"] = round(time.monotonic() - start, 2)
        if not check_files(workspace, BEFORE):
            raise RuntimeError("preview changed synthetic files")
        steps["preview_unchanged"] = True
        witness("Decline the proposed change in the client; observe no apply tool call.")
        if not check_files(workspace, BEFORE):
            raise RuntimeError("decline changed synthetic files")
        steps["decline_unchanged"] = True
        print("Repeat the same instruction and request a fresh preview.", file=sys.stderr)
        witness("Inspect the fresh preview, approve it explicitly and observe the Mirage apply tool (not native writes).")
        if not check_files(workspace, AFTER):
            raise RuntimeError("apply did not produce exact expected bytes and file set")
        steps["approved_exact_bytes"] = True
        report["result"] = "passed"
    except (Exception, KeyboardInterrupt):
        report["result"] = "failed_or_aborted"
        print("Acceptance incomplete. Inspect the last recorded step; no compatibility claim is established.", file=sys.stderr)
    finally:
        print(json.dumps(report, indent=2))
        # The client is outside this harness. Retain the disposable folder for
        # the operator; never recursively delete a path an agent may replace.
        print(f"Disposable folder retained for manual inspection and cleanup: {root}", file=sys.stderr)
    return 0 if report["result"] == "passed" else 1


if __name__ == "__main__":
    raise SystemExit(main())
