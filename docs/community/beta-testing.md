# Help shape Mirage

We are looking for developers who use coding agents in ordinary software work.
Start with a disposable project. The current stable release has a narrow cooperative MCP production scope; experimental batch execution is not production-qualified.

## One session (10–15 minutes)

1. Note your OS, architecture, agent version and whether you have installed Mirage before.
2. Start a timer; follow the [quickstart](../quickstart.md).
3. Run `mirage version`, `mirage check`, and the relevant `mirage check --agent` option.
   Record success or the failing step. Registration is not real-client acceptance.
4. Restart the actual client. In a synthetic repository, request a small
   existing-file edit through Mirage. Inspect its preview, decline once, and
   independently confirm the file remains unchanged.
5. Request a fresh preview, approve it explicitly, and check the exact resulting
   bytes and unchanged unrelated file. Do not allow a fallback to native writes.
6. Record time to the first preview, number of approvals and friction points.
7. After two weeks, voluntarily tell us whether you chose to use Mirage again
   and what would make it worth keeping.

Use the [beta feedback form](https://github.com/MrGray17/Mirage/issues/new?template=beta_feedback.yml).
Only report synthetic examples and sanitized version/diagnostic information.
Do not share private source, actual prompts, diffs, repository names, local
paths, credentials or personal identifiers. Security findings belong in
[private reporting](../../SECURITY.md), not the public feedback form.

## Maintainer review

Recruit an initial cohort of 10 independent volunteers, not just existing
contributors. Report failures and dropouts as well as successes. Use
[adoption metrics](../adoption-metrics.md) for definitions and denominators;
the 10-person cohort is exploratory, not sufficient to establish the 30-attempt
per-path installation target. Keep separate records for registration and real
client acceptance. No default telemetry is introduced.

A returning user is one who voluntarily reports using Mirage on another task
during the two weeks after the initial session; the denominator is participants
who respond to that follow-up, with non-response reported separately.

Do not promote a client to Verified based on a volunteer report alone:
repeat the pinned acceptance procedure and retain sanitized evidence.

## Initial product targets

These are proposed targets, not observed adoption statistics: 10 independent
developers try Mirage, 5 choose to keep using it after two weeks, the first
successful preview takes at most 5 minutes, and testers complete 100 successful
real development transactions. Count previews separately from applied edits;
report failures, dropouts, and the number answering the two-week follow-up.
Watch installation with the volunteer's consent and ask whether Mirage's value
justifies changing their existing workflow. Stars do not establish repeat use.
