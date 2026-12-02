# Adoption and quality metrics

This document defines how MIRAGE should measure product quality. These are
**proposed targets**, not measured results or service-level guarantees. We do
not yet have a representative user baseline.

The objective is dependable adoption: a developer can install MIRAGE, connect
an agent, see a useful preview, understand the boundary, and recover cleanly
when something goes wrong. Download counts and GitHub stars are not substitutes.

## Measurement principles

- No telemetry is sent by default. The first-run check is local and makes no
  network request.
- CI measurements describe CI, not real-world user success.
- User-experience measurements should come from explicit opt-in usability
  sessions and voluntary issue feedback.
- Never collect prompts, source code, diffs, file contents, repository names,
  file paths, credentials, secrets, or stable user/device identifiers.
- Any future telemetry requires a separate explicit opt-in, a published event
  schema, a visible disable control, a retention policy, and a privacy review.
- Report sample sizes and confidence limits. Do not present a handful of
  successful installs as a general compatibility claim.

## Scorecard

| Metric | Definition | Proposed target | Evidence |
|---|---|---:|---|
| Time to first preview | Time from starting the installer to the first preview returned by the actual agent plugin in a clean test repository | p50 ≤ 3 min; p90 ≤ 5 min | Opt-in usability sessions; record setup friction and failed steps |
| Installation success | Successful installation and plugin registration divided by installation attempts, segmented by OS and agent | ≥ 95% per documented path after at least 30 attempts | Opt-in sessions and reproducible installer CI; downloads are not the denominator |
| Agent compatibility | Supported client/version/OS combinations that pass real client acceptance | 100% of the pinned supported matrix | Install, restart, client tool discovery, capabilities call, preview, explicit approval, apply, and resulting-byte verification |
| Security reproducibility | Required security and authorization regression tests passing on supported CI platforms | 100% of required release gates | Race suite, invariant fuzzing, rootless live acceptance, Windows frontend tests, and documented regression cases |
| Issue resolution quality | Time to first maintainer response, time to reproducible diagnosis, completeness of reports, and reopen rate | Median first response ≤ 2 business days; median reproducible diagnosis ≤ 5 business days; ≥ 80% actionable reports; < 10% reopen rate | Public GitHub issue history and maintainer triage notes |

The response and diagnosis targets are maintainer goals, not a promise of
round-the-clock support. Security reports must not include exploit details in
public issues.

## What the current checks prove

### Local first-run check

The enhanced `mirage check` runs the installed executable as a separate MCP
stdio server. It verifies initialization, tool discovery, capabilities, a
model-neutral proposal preview, the returned content digests, and that the
scratch file remains unchanged.

The Linux installer CI smoke test measures this local MCP round trip and fails
if it exceeds 15 seconds. This is a regression guard for process startup and
the local proposal path. It is **not** the end-to-end user time-to-first-preview
metric: it does not launch a GUI coding agent or prove that the agent loaded the
plugin.

### Agent registration

`mirage check --agent codex|claude|opencode|auto` inspects the CLI's plugin
inventory. It confirms that the plugin is registered according to that CLI.
It does not confirm that an already-running application loaded the plugin or
that a real model invoked it.

A client is not "verified compatible" until a repeatable acceptance test
covers the real client process, plugin discovery, a preview, an explicit
approval, apply, and byte-for-byte result verification in a disposable project.
Configuration examples and inventory checks alone are not sufficient.

## Compatibility reporting

Maintain a matrix with these states:

- **Verified:** a real client acceptance test passes for a pinned client version
  and supported OS/backend combination.
- **Registered:** the client's plugin inventory contains MIRAGE, but no live
  tool invocation has been tested.
- **Configured:** a configuration example exists, but no client acceptance
  test has been run.
- **Experimental:** the integration may work but has known gaps or no reliable
  acceptance test.
- **Unsupported:** the required backend or security properties are unavailable.

Do not promote a client from Configured or Registered to Verified based only on
a successful install command or MCP handshake test.

## Security evidence

Every published security guarantee should point to:

1. A named invariant or explicit trust assumption.
2. A deterministic regression test or a documented manual reproduction.
3. The supported platform and runtime conditions.
4. The expected result for both allowed and rejected behavior.

A passing CI suite increases confidence in the tested cases. It does not prove
universal security, cover every agent, or make a compromised host trustworthy.
A release must not proceed with a failing required security gate.

## Support quality

A useful issue report should include the MIRAGE version, OS/architecture,
coding-agent name/version, install path, exact steps, expected behavior,
observed behavior, and sanitized `mirage check --json` output where available.
Review diagnostic output before posting and remove local paths or other
identifying details if present.

Triage should classify issues as installation, client compatibility, proposal
semantics, authorization/security, runtime/backend, or documentation. A
reproducible minimal case is more valuable than a vague priority label.

## Baseline and review cadence

There is no measured user baseline yet. Establish one through opt-in tests
before comparing release-to-release changes. Review this scorecard at each
release and publish:

- Sample size and tested client/OS versions.
- CI gate results and any skipped tests.
- Median and p90 first-preview times from usability sessions.
- Installation failures grouped by documented path.
- Open high-severity issues and age of oldest unresolved reproducible bug.
- Known compatibility gaps and security assumptions.

Do not publish a metric without its definition, denominator, time window, and
sample size.
