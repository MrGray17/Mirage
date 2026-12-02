# Contributing to MIRAGE

Thank you for taking an interest in MIRAGE. The project is security-sensitive: a small mistake in path handling, process control, authorization, or recovery can become a data-loss or security problem. We value careful engineering over large or fast pull requests.

## Current contribution status

**The repository does not currently contain a LICENSE file.** Until the maintainer chooses and publishes a license, please do not submit code contributions or assume the source is licensed for reuse. Bug reports, questions, threat-model feedback, and feature proposals are welcome through the issue tracker. The maintainer should resolve licensing before inviting code contributions.

No contributor licence agreement or Developer Certificate of Origin policy has been published. Do not assume one applies; the maintainer must document any such requirement before accepting contributions.

## Start here

1. Read the README for installation, product scope, and current limitations.
2. Read the MIRAGE Project Deep Dive for the architecture and lifecycle.
3. Read the security review, release acceptance guide, and agent integration guide before changing security-sensitive paths.
4. Check the roadmap to understand current priorities.
5. Search existing issues before opening a duplicate.

## Development environment

MIRAGE uses Go 1.27.4 or newer. A clean checkout is important because source-build and release workflows bind artifacts to the exact Git commit.

    git clone https://github.com/MrGray17/Mirage.git
    cd Mirage
    git status --short
    go version

The standard local checks are:

    gofmt -w path/to/changed.go
    go vet ./...
    go test -race -count=1 ./...
    go build ./cmd/mirage

The Windows frontend also has platform-specific checks. On Windows, run:

    go test -count=1 ./cmd/mirage ./internal/platform/wsl
    go build -o mirage.exe ./cmd/mirage

The rootless-Docker live acceptance suite is a separate integration gate. It needs a prepared Linux or WSL2 environment and immutable, digest-pinned fixture images. Follow the release acceptance guide; do not report a skipped or unconfigured live gate as a pass.

The deeper CI workflow repeats crash/recovery tests and performs extended authorization fuzzing. See .github/workflows/deep-security.yml.

## Engineering expectations

- Preserve the central invariant: CommittedEffects ⊆ AuthorizedEffects.
- Keep attempted actions, observed mutations, authorized effects, and committed effects distinct.
- Treat model output, prompts, repository content, tool arguments, and agent logs as untrusted.
- Do not treat a prompt, MCP annotation, caller-supplied boolean, or same-account terminal as an independent security boundary.
- Fail closed for unsupported paths, filesystem objects, metadata, and ambiguous outcomes.
- Do not silently retry a mutation whose outcome is uncertain.
- Keep the real workspace out of an untrusted agent's writable mounts when claiming enforced isolation.
- State exactly which guarantee is tested and which is only planned. Do not broaden compatibility claims without real client acceptance tests.

## Changes to security-sensitive code

A security-sensitive change should include:

1. A short description of the threat and the trust boundary being changed.
2. The invariant that must remain true.
3. A regression test for the reported failure or attack.
4. A negative test proving the forbidden behavior is rejected.
5. Crash, cancellation, race, or hostile-filesystem coverage where relevant.
6. Updated documentation describing the guarantee and its limits.

For transaction or recovery changes, test interruption at each meaningful state transition. A successful unit test is not a substitute for a real filesystem acceptance test.

## Pull request quality

Keep pull requests focused and reviewable. Explain the user problem, the design, alternatives considered, tests run, and limitations. Avoid mixing unrelated refactors with security-boundary changes. Do not include credentials, private keys, real user data, generated binaries, or unreviewed third-party code.

Use the pull-request template. If a test requires Docker, Ollama, a provider credential, or a remote repository, state that clearly and provide reproducible instructions without exposing secrets.

## Reporting bugs and proposing work

Use the bug-report or feature-request issue forms. A good report includes the exact Mirage version and commit, operating system/backend, the relevant workflow, minimal reproduction steps, expected behavior, actual behavior, and sanitized logs.

For vulnerabilities, do not open a public issue. Follow SECURITY.md.

## Communication

Be precise, respectful, and willing to revise your assumptions. Disagreement about implementation is welcome; personal attacks and harassment are not. See CODE_OF_CONDUCT.md.

We would rather close or defer a proposal with a clear technical explanation than merge a change whose guarantees we cannot defend.
