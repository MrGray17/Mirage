# MIRAGE release acceptance

In addition to pull-request CI, `.github/workflows/deep-security.yml` runs
weekly and on demand. It repeats journal interruption/recovery/retention tests
under the race detector and fuzzes the exact-authorization invariant for five
minutes. A stable release candidate should have a recent successful deep
security run at the candidate commit.

The normal CI workflow checks formatting, static analysis, race-enabled tests, and Windows/Linux builds. It does not run the opt-in rootless-Docker integration tests, because those require a prepared Linux environment and digest-pinned images.

Use this release gate on the Linux filesystem inside WSL2 or on a Linux host that has the supported **rootless Docker** configuration. The script runs the ordinary checks first, then explicitly enables the M4.2 hostile fixtures, M4.4 coding-agent/broker checks, and the real-runtime demo acceptance tests.

## Prepare the environment

1. Install Go 1.27.4 or newer.
2. Configure rootless Docker with cgroup v2, the systemd cgroup driver, delegated resource controllers, and built-in seccomp.
3. Pull the reviewed BusyBox fixture image used by the public demo, then use that exact immutable reference for the shell-based fixtures:

       export MIRAGE_HOSTILE_IMAGE='busybox@sha256:9db7b59979c38555a39def84a31fb98b5296952f9e3afd4f6f11f05b07adfab0'
       export MIRAGE_AGENT_IMAGE="$MIRAGE_HOSTILE_IMAGE"
       export MIRAGE_HELPER_IMAGE="$MIRAGE_HOSTILE_IMAGE"
       export MIRAGE_DEMO_IMAGE="$MIRAGE_HOSTILE_IMAGE"
       docker pull "$MIRAGE_HOSTILE_IMAGE"

4. The broker socket acceptance test also needs the real Codex agent image, whose entrypoint requires Node.js and the pinned Codex CLI. Build it from the checked-in Dockerfile and push it to a registry you control:

       docker build -t REGISTRY/OWNER/mirage-codex-agent:acceptance -f build/m44-codex-agent/Dockerfile build/m44-codex-agent
       docker push REGISTRY/OWNER/mirage-codex-agent:acceptance

   Copy the immutable manifest digest printed by the push or shown by your registry, then set MIRAGE_CODEX_IMAGE to the full REGISTRY/OWNER/mirage-codex-agent@sha256:DIGEST reference and pull that exact reference:

       export MIRAGE_CODEX_IMAGE='REGISTRY/OWNER/mirage-codex-agent@sha256:DIGEST'
       docker pull "$MIRAGE_CODEX_IMAGE"

   Replace REGISTRY/OWNER and DIGEST with values from your own registry. A local image ID is not a substitute for a repository manifest digest; do not use a mutable tag for the test.

5. From a clean checkout of the exact commit intended for release, run the gate. Each image reference must end in @sha256: followed by 64 lowercase hexadecimal characters. The script validates the references and uses docker image inspect to verify that each image is present. It does not pull images or change Docker configuration.

## Run the gate

    git status --short
    go version
    ./scripts/test-live.sh

Use a clean checkout; git status --short should be empty before running the gate. A pass requires the standard Go checks, mirage doctor, the hostile-process and single-file commit tests, the real coding-agent containment/quota/process-tree tests, the broker socket permission tests, and both real-runtime demo scenarios to finish successfully.

Any missing image, unsupported Docker setup, skipped precondition, failed cleanup, rejected authorized mutation, or unauthorized committed mutation should be treated as a release blocker. Retain the complete terminal output with the tested commit SHA.

For a release that includes interactive Qwen editing, also run
`scripts/test-qwen-review.sh /path/to/mirage name@sha256:digest` with the exact
candidate agent image. It performs a digest-mismatch rejection, a declined edit, and an approved edit in a
fresh workspace, checks exact real-file bytes, and retains logs under the
printed home-directory path. Run the fixed 20-case Qwen benchmark separately;
its exact edit rate is a product-quality measure, while the release gate above
tests containment and authorization.

The hosted rootless live-acceptance workflow then runs a fixture scorecard at
the same checked-out commit: five benign and five malicious Attack Lab trials.
It uploads `evaluation.json`, the offline HTML index, and every verified trial
receipt. The report embeds the binary version, exact source commit, platform,
image digest, trial durations, and outcomes. This demonstrates repeatability of
the deterministic fixture path; it does not measure model edit success or
replace a real Windows/WSL installation check.

## Deliberately separate external-effect checks

The M5.3 live GitHub publication test creates a branch in a **real remote repository**. It is not run by scripts/test-live.sh and must be exercised only against a dedicated disposable test repository using a narrowly scoped token. The test branch is a real external effect and is not automatically deleted by the test.

When explicitly authorized and properly configured, run only that test with:

    MIRAGE_M53_LIVE=1 go test -race -count=1 -v -run '^TestM53LiveGitHubCreateOnlyPublication$' ./internal/runtime

Set MIRAGE_M53_TEST_REPO, MIRAGE_M53_TEST_REPO_ROOT, and MIRAGE_GITHUB_TOKEN first. Do not point it at a production repository. Do not put credentials in source control or paste them into logs.

M5.4 has a separate dynamic disposable-repository acceptance. It creates one
new branch and one pull request, verifies the exact provider identity, and
proves a repeated lifecycle call cannot dispatch a second pull request:

    MIRAGE_M54_ACCEPTANCE=1 go test -race -count=1 -v -run '^TestM54DisposableGitHubAcceptance$' ./internal/runtime

Set `MIRAGE_M54_TEST_REPO`, `MIRAGE_M54_TEST_REPO_ROOT`, and the explicit
host-only `MIRAGE_GITHUB_TOKEN`. The repository must be dedicated to testing,
have `main` checked out at the exact remote base, and contain `README.md`.

A live provider-backed coding-agent run is a separate acceptance item because it uses an external service and may incur cost. Run only with a dedicated low-limit test credential and a throwaway workspace after the no-credential runtime gate passes. The gate itself requires no model-provider API key and makes no GitHub writes.


## First-run and real-client acceptance

Qualification is per environment. v1.5.0's production target is the Linux amd64
cooperative MCP workflow. Published binaries for Windows/WSL2 and Linux arm64
retain the explicit provisional/unverified qualification in the release notes
until the remaining clean-account/native-hardware gates have evidence. Their
availability does not mark the steps below as passed.

Before publishing a release that includes the enhanced first-run experience:

1. Update the pinned release version in both one-command installers, README
   commands, plugin marketplace examples, OpenCode source references, and portable-skill version pins. Do
   not publish a README that advertises development-only behavior while its
   installer still downloads an older binary.
2. Test the exact public installer command from a clean Linux account and a
   clean Windows + WSL2 account. Verify checksum validation, persistent PATH,
   plugin registration, restart instructions, and clean uninstall/reinstall.
3. Run `mirage check --json` on the installed release. Require a real MCP
   stdio handshake, tool discovery, capabilities, a no-write preview, and
   scratch cleanup. Record version, platform, and elapsed time.
4. For every client claimed as Verified, test the actual client application
   with a pinned version: install the native plugin, restart the app, confirm
   Mirage tools appear, request a preview, inspect the exact diff, approve it,
   apply the exact reviewed content, and verify the resulting bytes in a
   disposable repository. CLI plugin inventory alone is only a registration
   check, not end-to-end compatibility.
5. Repeat the negative path: decline the preview and verify that the project
   remains unchanged. Confirm that native agent write tools are not described
   as intercepted by the cooperative plugin.
6. Run the supported enforced-runtime acceptance separately. Confirm that
   bounded autonomous work is constrained by its contract and that unauthorized
   effects are rejected before they reach the real project. Do not use the
   cooperative plugin as evidence for this guarantee.
7. Publish the tested OS/client versions, first-preview timings, install
   failures, skipped tests, security-gate results, and known limitations. Do
   not add silent telemetry to improve these measurements.
