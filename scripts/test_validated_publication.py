#!/usr/bin/env python3
"""Synthetic local Git + real rootless Docker + real interactive signer acceptance."""
import errno
import json
import os
from pathlib import Path
import pty
import select
import signal
import subprocess
import sys
import tempfile
import time


def run(argv, *, env, ok=True):
    result = subprocess.run(
        [str(arg) for arg in argv], env=env, stdout=subprocess.PIPE,
        stderr=subprocess.PIPE, timeout=180, check=False,
    )
    if (result.returncode == 0) != ok:
        raise AssertionError(
            f"Unexpected exit {result.returncode} for {argv!r}: "
            f"{result.stderr[-8192:]!r} {result.stdout[-8192:]!r}"
        )
    return result.stdout


def interactive(argv, *, env, ok=True, confirm=True):
    master, slave = pty.openpty()
    try:
        child = subprocess.Popen(
            [str(arg) for arg in argv], env=env, stdin=slave, stdout=slave,
            stderr=slave, start_new_session=True,
        )
    finally:
        os.close(slave)
    data = bytearray()
    answered = False
    deadline = time.monotonic() + 180
    try:
        while time.monotonic() < deadline:
            if select.select([master], [], [], 0.2)[0]:
                try:
                    chunk = os.read(master, 4096)
                except OSError as exc:
                    if exc.errno == errno.EIO:
                        break
                    raise
                if not chunk:
                    break
                data.extend(chunk)
                if len(data) > 512 * 1024:
                    raise AssertionError("interactive transcript exceeded cap")
                if not answered and b"Type authorize and press Enter" in data:
                    os.write(master, b"authorize\n" if confirm else b"decline\n")
                    answered = True
            if child.poll() is not None:
                break
        else:
            raise TimeoutError("interactive validation/signing timed out")
        code = child.wait(timeout=5)
        if (code == 0) != ok or (ok and not answered):
            raise AssertionError(f"Unexpected signer result {code}: {bytes(data[-8192:])!r}")
    finally:
        if child.poll() is None:
            os.killpg(child.pid, signal.SIGTERM)
            try:
                child.wait(timeout=15)
            except subprocess.TimeoutExpired:
                os.killpg(child.pid, signal.SIGKILL)
                child.wait()
        os.close(master)


def main():
    if len(sys.argv) != 2:
        raise SystemExit("usage: test_validated_publication.py MIRAGE_BINARY")
    binary = Path(sys.argv[1]).resolve(strict=True)
    image = os.environ["MIRAGE_AGENT_IMAGE"]
    helper = os.environ["MIRAGE_HELPER_IMAGE"]
    with tempfile.TemporaryDirectory(prefix="mirage-validated-live-") as temporary:
        root = Path(temporary).resolve()
        project, trusted, scratch = (root / name for name in ("project", "trusted", "scratch"))
        for directory in (project, trusted, scratch):
            directory.mkdir(mode=0o700)
        ledger = trusted / "ledger"
        ledger.mkdir(mode=0o700)
        env = dict(os.environ, TMPDIR=str(scratch))
        def git(*args):
            return run(["git", "--no-optional-locks", "-C", project, *args], env=env).strip()
        def mirage(*args, ok=True):
            return run([binary, *args], env=env, ok=ok)
        git("init", "-b", "main")
        (project / "a.txt").write_bytes(b"before\n")
        (project / "b.txt").write_bytes(b"delete\n")
        git("add", "-A")
        git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "base")
        base = git("rev-parse", "HEAD")
        index = (project / ".git/index").read_bytes()
        request, policy, plan, private, public, approval, rejected = (
            trusted / name for name in ("request.json", "policy.json", "plan.json", "private.pem", "public.pem", "approval.json", "rejected.json")
        )
        request.write_text(json.dumps({"changes": [
            {"operation": "MODIFY", "file": "a.txt", "content": "after\n"},
            {"operation": "DELETE", "file": "b.txt"},
            {"operation": "CREATE", "file": "c.txt", "content": "created\n"},
        ]}), encoding="utf-8")
        policy.write_text(json.dumps({"version": "mirage.write-policy/v1",
            "write_allow": ["/workspace/a.txt", "/workspace/b.txt", "/workspace/c.txt"],
            "write_deny": [], "max_authority_seconds": 600}), encoding="utf-8")
        mirage("attest", "keygen", "--private", private, "--public", public)
        common = ["--workspace", project, "--policy", policy, "--request", request]
        capture = ["capture-task", "--workspace", project, "--policy", policy,
                   "--image", image, "--helper-image", helper,
                   "--allow-path", "a.txt", "--allow-path", "b.txt", "--allow-path", "c.txt"]
        mirage(*capture, "--", "/bin/sh", "-c", "echo denied > unexpected.txt", ok=False)
        captured = mirage(*capture, "--", "/bin/sh", "-c",
                          "printf 'after\\n' > a.txt; rm b.txt; printf 'created\\n' > c.txt")
        assert json.loads(captured) == json.loads(request.read_bytes())
        assert (project / "a.txt").read_bytes() == b"before\n"
        assert (project / "b.txt").read_bytes() == b"delete\n"
        assert not (project / "c.txt").exists()
        plan.write_bytes(mirage("task-publication", "prepare", *common))
        prepared = json.loads(plan.read_bytes())
        mirage("task-publication", "begin", *common, "--plan", plan, "--ledger", ledger)
        recipe = ["--validation-image", image, "--validation-helper", helper,
                  "--validation-timeout", "60s"]
        command = ["--validation-arg", "/bin/sh", "--validation-arg=-c",
                   "--validation-arg=test \"$(cat a.txt)\" = after && test ! -e b.txt && test \"$(cat c.txt)\" = created"]
        auth = [binary, "task-publication", "authorize", *common, "--plan", plan, "--key", private]
        publish = ["task-publication", "publish", *common, "--plan", plan,
                   "--key", public, "--approval", approval, "--ledger", ledger]
        interactive([*auth, "--approval", rejected, *recipe, "--validation-arg", "/bin/false"],
                    env=env, ok=False)
        assert not rejected.exists(), "failed validation emitted approval"
        interactive([*auth, "--approval", rejected, *recipe, *command], env=env, ok=False, confirm=False)
        assert not rejected.exists(), "decline emitted approval"
        interactive([*auth, "--approval", approval, *recipe, *command], env=env)
        signed = json.loads(approval.read_bytes())
        assert signed["validation"]["candidate_tree_oid"] == prepared["tree_oid"]
        mirage(*publish, *recipe, "--validation-arg", "/bin/true", ok=False)
        assert not list(ledger.glob("*.spent")) and not list(ledger.glob("*.intent.json")), "changed recipe spent approval"
        (project / "a.txt").write_bytes(b"developer work\n")
        mirage(*publish, *recipe, *command, ok=False)
        assert (project / "a.txt").read_bytes() == b"developer work\n"
        assert not list(ledger.glob("*.spent")) and not list(ledger.glob("*.intent.json")), "stale plan spent approval"
        mirage("task-publication", "abort", "--workspace", project, "--plan", plan, "--ledger", ledger)
        aborted = json.loads(mirage("task-publication", "status", "--workspace", project, "--plan", plan, "--ledger", ledger))
        assert aborted["recorded_state"] == "ABORTED"
        (project / "a.txt").write_bytes(b"before\n")
        # Restoring bytes does not restore Git's index stat metadata.
        # Refresh explicitly, then prepare and sign a fresh plan. Never
        # relax the original exact index binding to make this test pass.
        git("update-index", "--refresh")
        index = (project / ".git/index").read_bytes()
        stale_plan = prepared
        approval.unlink()
        plan.write_bytes(mirage("task-publication", "prepare", *common))
        prepared = json.loads(plan.read_bytes())
        assert prepared["publication_hash"] != stale_plan["publication_hash"]
        mirage("task-publication", "begin", *common, "--plan", plan, "--ledger", ledger)
        interactive([*auth, "--approval", approval, *recipe, *command], env=env)
        assert git("show-ref", "--heads") == base + b" refs/heads/main"
        published = json.loads(mirage(*publish, *recipe, *command))
        assert published["outcome"] == "PUBLISHED_OBSERVED"
        ref = prepared["target_ref"]
        assert git("rev-parse", ref).decode() == prepared["commit_oid"]
        assert git("rev-parse", ref + "^{tree}").decode() == prepared["tree_oid"]
        assert git("rev-parse", "HEAD") == base
        assert (project / ".git/index").read_bytes() == index
        assert (project / "a.txt").read_bytes() == b"before\n"
        assert (project / "b.txt").read_bytes() == b"delete\n"
        assert not (project / "c.txt").exists()
        assert git("show", ref + ":a.txt") == b"after"
        assert git("show", ref + ":c.txt") == b"created"
        assert git("diff-tree", "--no-commit-id", "--name-status", "-r", "HEAD", ref) == b"M\ta.txt\nD\tb.txt\nA\tc.txt"
        observation = json.loads(mirage("task-publication", "inspect", "--workspace", project,
                                         "--plan", plan, "--ledger", ledger))
        assert observation["observation"] == "EXPECTED_REF_OBSERVED"
        mirage(*publish, *recipe, *command, ok=False)
        assert len(list(ledger.glob("*.spent"))) == 1
        history = json.loads(mirage("task-publication", "history", "--ledger", ledger))
        assert {entry["recorded_state"] for entry in history} == {"ABORTED", "ACKNOWLEDGEMENT_RECORDED"}
        original_tree = git("rev-parse", "HEAD^{tree}").decode()
        git("checkout", ref.removeprefix("refs/heads/"))
        inverse = mirage("task-publication", "revert-request", "--workspace", project, "--policy", policy, "--plan", plan, "--ledger", ledger)
        inverse_path = trusted / "inverse.json"
        inverse_path.write_bytes(inverse)
        reverse_plan = json.loads(mirage("task-publication", "prepare", "--workspace", project, "--policy", policy, "--request", inverse_path))
        assert reverse_plan["tree_oid"] == original_tree
        assert git("rev-parse", "HEAD").decode() == prepared["commit_oid"]
        print("PASS: real validation, decline, signed branch, stale/recipe rejection and inspection")


if __name__ == "__main__":
    main()
