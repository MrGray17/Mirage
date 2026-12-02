# Community launch checklist

The repository is public, but a healthy community needs more than a public URL. Use this checklist before actively inviting outside contributors.

## Blocking decisions

- [x] Select Apache License 2.0 and add the complete standard LICENSE file.
- [ ] Audit existing contributions and bundled third-party material to confirm that the project has the rights to distribute them under the stated licensing arrangement; preserve all applicable third-party notices.
- [ ] Decide whether to adopt a separate CLA or DCO. No separate process is currently published; Apache-2.0 Section 5 governs intentionally submitted contributions unless a separate written agreement applies.
- [x] Publish a private conduct-reporting contact method and update CODE_OF_CONDUCT.md.
- [ ] Enable GitHub private vulnerability reporting and test that the reporting flow is available.

## Repository setup

- [ ] Set a concise repository description: "A transactional security runtime for AI coding agents."
- [ ] Add relevant topics such as ai-agents, coding-agents, security, sandbox, mcp, developer-tools, and go.
- [ ] Enable GitHub Discussions only when someone can moderate and answer them. Suggested categories: Announcements, Q&A, Ideas, and Show and tell.
- [ ] Add and maintain labels such as bug, enhancement, documentation, good first issue, help wanted, security, and needs reproduction.
- [ ] Require the relevant CI checks on the default branch. Keep the expensive live acceptance gate explicit and documented.
- [ ] Pin a concise project introduction and a contribution/status issue after the license and reporting paths are ready.

## Maintainer habits

- [ ] Review new issues regularly and label them with a clear next action.
- [ ] Ask for minimal, synthetic reproductions; never request credentials or private repositories.
- [ ] Explain why a proposal is deferred or rejected. Close stale issues with context, not silence.
- [ ] Keep the roadmap current and avoid promising dates that are not resourced.
- [ ] Publish release notes that distinguish shipped, experimental, and planned functionality.
- [ ] Thank contributors and credit substantive work in release notes.
- [ ] Do not label work good first issue until the scope, expected behavior, and test location are clear.

## First community milestone

Before a launch announcement, make sure a new developer can:

1. Understand the product and its limitations in under two minutes.
2. Install the current release using the documented path.
3. Run a safe, deterministic demo.
4. Diagnose a failed setup without asking the maintainer.
5. Find the right place to report a bug or security concern.
6. Understand the license and how a contribution will be accepted.
