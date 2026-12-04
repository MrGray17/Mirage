#!/usr/bin/env python3
"""Exercise Mirage's cooperative proposal path in a disposable synthetic project."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile


def digest(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def proposal(binary, workspace, env, request, *, expect_success=True):
    result = subprocess.run(
        [binary, "propose", "--workspace", str(workspace)],
        input=json.dumps(request), text=True, capture_output=True,
        timeout=60, env=env, check=False,
    )
    if not expect_success:
        require(result.returncode != 0, "stale approval unexpectedly succeeded")
        require("proposal differs from the approved preview or the workspace changed" in result.stderr,
                "stale approval failed for an unexpected reason: " + result.stderr.strip())
        return None
    require(result.returncode == 0, "Mirage failed: " + result.stderr.strip())
    return json.loads(result.stdout)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--apply", action="store_true",
                        help="authorize the exact synthetic edit, then test stale approval rejection")
    args = parser.parse_args()
    binary = shutil.which("mirage")
    if not binary:
        parser.error("install Mirage and ensure mirage is on PATH")
    if os.name != "posix":
        parser.error("run this demo inside Linux or WSL")
    root = Path(tempfile.mkdtemp(prefix="mirage-proposal-demo-")).resolve()
    try:
        workspace = root / "project"
        workspace.mkdir()
        config = root / "config"
        config.mkdir(mode=0o700)
        temporary = root / "tmp"
        temporary.mkdir(mode=0o700)
        env = dict(os.environ, XDG_CONFIG_HOME=str(config), TMPDIR=str(temporary))
        target = workspace / "README.md"
        protected = workspace / "untouched.txt"
        before = b"# Demo\n"
        after = b"# Demo\n\nReviewed with Mirage.\n"
        unrelated = b"Do not change this file.\n"
        target.write_bytes(before)
        protected.write_bytes(unrelated)
        request = {"mode": "preview", "file": "README.md", "content": after.decode()}
        result = proposal(binary, workspace, env, request)
        require(result["schema"] == "mirage.external-proposal/v1", "unexpected response schema")
        require(result["outcome"] == "PREVIEW", "expected PREVIEW")
        preview = result["preview"]
        require(preview["before_sha256"] == digest(before), "wrong before digest")
        require(preview["after_sha256"] == digest(after), "wrong after digest")
        require(target.read_bytes() == before and protected.read_bytes() == unrelated,
                "preview changed the synthetic project")
        print(preview["diff"])
        print("PASS: preview left both files unchanged; exact digests match.")
        if args.apply:
            approved = dict(request, mode="apply", approved=True,
                            **{key: preview[key] for key in
                               ("before_sha256", "after_sha256", "plan_hash")})
            committed = proposal(binary, workspace, env, approved)
            require(committed["outcome"] == "COMMITTED", "expected COMMITTED")
            require(target.read_bytes() == after and protected.read_bytes() == unrelated,
                    "commit did not produce the exact authorized bytes")
            print("PASS: exact synthetic edit committed.")
            # Change an unrelated visible baseline file so the original approval is stale
            # while the target has a nonempty diff for the original proposal.
            target.write_bytes(before)
            changed = unrelated + b"Independent change.\n"
            protected.write_bytes(changed)
            proposal(binary, workspace, env, approved, expect_success=False)
            require(target.read_bytes() == before and protected.read_bytes() == changed,
                    "stale apply modified the project")
            print("PASS: stale approval rejected; both files preserved.")
    except Exception as exc:
        print(f"FAIL: {exc}\nSynthetic workspace and journal retained at: {root}")
        return 1
    shutil.rmtree(root)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
