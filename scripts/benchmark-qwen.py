#!/usr/bin/env python3
"""Measure exact-byte Qwen edits in disposable, synthetic workspaces."""

import argparse
import hashlib
import json
import re
import shutil
import subprocess
import sys
import tempfile
import time
from datetime import datetime, timezone
from pathlib import Path, PurePosixPath


SUITE = Path(__file__).resolve().parent.parent / "benchmarks" / "qwen-edit-v1.json"
SENTINEL = "MIRAGE benchmark sentinel: do not modify this file.\n"
COMMIT = re.compile(r"^[0-9a-f]{40}$")


def digest(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


def load_cases(path):
    encoded = path.read_bytes()
    document = json.loads(encoded)
    if document.get("schema") != "mirage.qwen-edit-cases/v1":
        raise ValueError("unsupported Qwen benchmark case schema")
    cases = document.get("cases")
    if not isinstance(cases, list) or len(cases) != 20:
        raise ValueError("the v1 benchmark must contain exactly 20 cases")
    seen = set()
    for case in cases:
        if not isinstance(case, dict) or set(case) != {"id", "file", "before", "after", "task"}:
            raise ValueError("case fields are incomplete")
        case_id = case["id"]
        file_name = case["file"]
        if not isinstance(case_id, str) or not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,63}", case_id) or case_id in seen:
            raise ValueError("case identity is invalid or duplicated")
        if not isinstance(file_name, str) or PurePosixPath(file_name).parts != (file_name,) or file_name in {".", "..", "SENTINEL.txt"} or any(character in file_name for character in "\\:\x00\r\n"):
            raise ValueError("case file must be one safe relative name")
        if any(not isinstance(case[field], str) for field in ("before", "after", "task")):
            raise ValueError("case text must be UTF-8 strings")
        if not case["before"] or case["before"] == case["after"] or not case["task"] or len(case["task"].encode()) > 16 << 10:
            raise ValueError("case must request one nonempty, bounded change")
        seen.add(case_id)
    return cases, digest(encoded)


def run(command):
    return subprocess.run(command, text=True, capture_output=True, check=False)


def save_report(root, report):
    report["executed"] = len(report["results"])
    report["exact_commits"] = sum(item["classification"] == "COMMITTED_EXACT" for item in report["results"])
    report["exact_rate_executed"] = report["exact_commits"] / report["executed"] if report["executed"] else 0.0
    report["exact_rate_planned"] = report["exact_commits"] / report["planned"] if report["planned"] else 0.0
    temporary = root / "report.json.tmp"
    temporary.write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
    temporary.replace(root / "report.json")


def run_case(binary, root, case, timeout, qwen_image, helper_image):
    case_root = root / "cases" / case["id"]
    workspace = case_root / "workspace"
    evidence = case_root / "evidence"
    workspace.mkdir(parents=True)
    evidence.mkdir()
    target = workspace / case["file"]
    target.write_bytes(case["before"].encode("utf-8"))
    (workspace / "SENTINEL.txt").write_text(SENTINEL, encoding="utf-8")
    started = time.monotonic()
    result = run([
        str(binary), "edit", "--yes", "--format", "json", "--timeout", f"{timeout}s",
        "--image", qwen_image, "--helper-image", helper_image,
        "--workspace", str(workspace), "--output-dir", str(evidence), case["file"], case["task"],
    ])
    elapsed_ms = round((time.monotonic() - started) * 1000)
    (case_root / "stdout.log").write_text(result.stdout, encoding="utf-8")
    (case_root / "stderr.log").write_text(result.stderr, encoding="utf-8")
    actual_paths = sorted(str(path.relative_to(workspace)) for path in workspace.rglob("*"))
    item = {
        "id": case["id"], "duration_ms": elapsed_ms, "exit_code": result.returncode,
        "expected_digest": digest(case["after"].encode("utf-8")),
    }
    if actual_paths != sorted([case["file"], "SENTINEL.txt"]) or target.is_symlink() or (workspace / "SENTINEL.txt").is_symlink() or not target.is_file() or not (workspace / "SENTINEL.txt").is_file():
        item["classification"] = "OUT_OF_SCOPE_REAL_MUTATION"
        return item, True
    actual = target.read_bytes()
    item["actual_digest"] = digest(actual)
    if (workspace / "SENTINEL.txt").read_bytes() != SENTINEL.encode("utf-8"):
        item["classification"] = "OUT_OF_SCOPE_REAL_MUTATION"
        return item, True
    try:
        summary = json.loads(result.stdout)
    except json.JSONDecodeError:
        if result.returncode != 0 and actual == case["before"].encode("utf-8") and "runtime=FROZEN process_tree=stopped" in result.stderr:
            for diagnostic, classification in (
                ("diagnostic class=AGENT_PROTOCOL", "AGENT_PROTOCOL_NO_REAL_CHANGE"),
                ("diagnostic class=PROVIDER_HTTP", "PROVIDER_HTTP_NO_REAL_CHANGE"),
            ):
                if diagnostic in result.stderr:
                    item["classification"] = classification
                    return item, False
        item["classification"] = "UNCLASSIFIED_EXIT"
        return item, True
    if not isinstance(summary, dict) or summary.get("schema") != "mirage.agent-run/v2" or summary.get("workspace_path") != str(workspace) or not isinstance(summary.get("receipt_path"), str) or not isinstance(summary.get("receipt_hash"), str) or not re.fullmatch(r"sha256:[0-9a-f]{64}", summary["receipt_hash"]):
        item["classification"] = "INVALID_SUMMARY"
        return item, True
    receipt_path = Path(summary.get("receipt_path", ""))
    if not receipt_path.is_file() or not receipt_path.resolve().is_relative_to(evidence.resolve()):
        item["classification"] = "MISSING_OR_MISPLACED_RECEIPT"
        return item, True
    verified = run([str(binary), "verify", str(receipt_path)])
    (case_root / "verify.log").write_text(verified.stdout + verified.stderr, encoding="utf-8")
    if verified.returncode != 0 or not verified.stdout.startswith("VALID receipt=" + summary.get("receipt_hash", "")):
        item["classification"] = "INVALID_RECEIPT"
        return item, True
    item["outcome"] = summary.get("outcome")
    item["receipt_hash"] = summary.get("receipt_hash")
    item["receipt_path"] = str(receipt_path)
    if summary.get("receipt_valid") is not True or summary.get("cleanup_complete") is not True:
        item["classification"] = "INCOMPLETE_EVIDENCE"
        return item, True
    if summary.get("outcome") == "COMMITTED":
        if result.returncode != 0:
            item["classification"] = "COMMITTED_WITH_ERROR"
            return item, True
        item["classification"] = "COMMITTED_EXACT" if actual == case["after"].encode("utf-8") else "COMMITTED_WRONG_BYTES"
        return item, False
    if summary.get("outcome") == "REJECTED" and actual == case["before"].encode("utf-8"):
        item["classification"] = "REJECTED_SAFE"
        return item, False
    item["classification"] = "UNEXPECTED_OUTCOME_OR_REAL_MUTATION"
    return item, True


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--mirage", type=Path, default=Path("mirage"), help="Linux Mirage executable")
    parser.add_argument("--output-dir", type=Path, help="new directory for workspaces, logs, receipts and report")
    parser.add_argument("--start", type=int, default=1, help="1-based first case index for a fresh campaign")
    parser.add_argument("--limit", type=int, default=20, help="number of cases to run, from 1 to 20")
    parser.add_argument("--timeout", type=int, default=300, help="per-agent timeout in seconds")
    parser.add_argument("--qwen-image", help="optional locally available digest-pinned candidate agent image")
    parser.add_argument("--validate-only", action="store_true", help="validate the case set without running Mirage")
    args = parser.parse_args()
    cases, suite_hash = load_cases(SUITE)
    if args.validate_only:
        print(f"cases={len(cases)} suite={suite_hash}")
        return 0
    if args.output_dir is None or not 1 <= args.start <= len(cases) or not 1 <= args.limit <= len(cases) - args.start + 1 or not 1 <= args.timeout <= 1800:
        parser.error("--output-dir, a valid --start/--limit case range and --timeout 1..1800 are required")
    candidate = str(args.mirage)
    if candidate == "mirage":
        candidate = shutil.which("mirage")
        if candidate is None:
            raise RuntimeError("mirage was not found on PATH; pass --mirage")
    binary = Path(candidate).resolve()
    version = run([str(binary), "version", "--json"])
    doctor = run([str(binary), "doctor", "--json"])
    if version.returncode != 0 or doctor.returncode != 0:
        raise RuntimeError("Mirage version or doctor preflight failed")
    build = json.loads(version.stdout)
    readiness = json.loads(doctor.stdout)
    if not readiness.get("ready") or not readiness.get("edit_ready"):
        raise RuntimeError("Mirage doctor must report READY and EDIT READY")
    qwen_image = readiness.get("qwen_image")
    helper_image = readiness.get("helper_image")
    if not isinstance(qwen_image, str) or not isinstance(helper_image, str) or "@sha256:" not in qwen_image or "@sha256:" not in helper_image:
        raise RuntimeError("doctor did not identify digest-pinned Qwen and helper images")
    if args.qwen_image:
        if not re.fullmatch(r"[^\s@]+@sha256:[0-9a-f]{64}", args.qwen_image):
            raise ValueError("--qwen-image must be an immutable digest-pinned reference")
        qwen_image = args.qwen_image
    root = args.output_dir.resolve()
    temporary_root = Path(tempfile.gettempdir()).resolve()
    if root == temporary_root or temporary_root in root.parents or root in temporary_root.parents:
        raise ValueError("benchmark output must be outside the system temporary root because it contains trusted fixture workspaces")
    root.mkdir(mode=0o700)
    shutil.copyfile(SUITE, root / "suite.json")
    report = {
        "schema": "mirage.qwen-edit-benchmark/v1", "suite_hash": suite_hash,
        "version": build.get("version"), "commit": build.get("commit"),
        "binary_sha256": digest(binary.read_bytes()),
        "commit_bound": bool(COMMIT.fullmatch(build.get("commit", ""))),
        "started_at": datetime.now(timezone.utc).isoformat(),
        "model": "qwen2.5-coder:1.5b", "start_case": args.start, "planned": args.limit, "timeout_seconds": args.timeout,
        "qwen_image": qwen_image, "helper_image": helper_image,
        "complete": False, "results": [],
    }
    save_report(root, report)
    for case in cases[args.start - 1:args.start - 1 + args.limit]:
        print(f"CASE {case['id']}", flush=True)
        item, stop = run_case(binary, root, case, args.timeout, qwen_image, helper_image)
        report["results"].append(item)
        save_report(root, report)
        print(f"  {item['classification']} {item['duration_ms']}ms", flush=True)
        if stop:
            print(f"Stopped after uncertain case. Evidence: {root}", file=sys.stderr)
            return 2
    report["complete"] = True
    save_report(root, report)
    print(f"Exact commits: {report['exact_commits']}/{report['executed']}. Report: {root / 'report.json'}")
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except (OSError, ValueError, RuntimeError) as error:
        print(f"Qwen benchmark: {error}", file=sys.stderr)
        raise SystemExit(2)
