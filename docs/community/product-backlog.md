# Community adoption: delivery and acceptance

Baseline: main at 5ee0faa, latest published prerelease v1.5.0-beta.1.
This is an execution backlog, not a promise of release dates. Keep the
[roadmap](../../ROADMAP.md), [production-readiness gates](../production-readiness.md),
and [adoption metrics](../adoption-metrics.md) authoritative.

| Priority | Deliverable | Baseline / acceptance |
| --- | --- | --- |
| P0 | First real client workflow | Existing plugins and inventory checks; pin one client version, run the actual preview, decline, approve and exact-byte checks on clean Linux and Windows/WSL accounts. Publish evidence and failures. |
| P0 | Install, upgrade and uninstall | Existing pinned installers and smoke checks; document version-specific removal, preserve unrelated config, test clean accounts and interrupted upgrades. |
| P0 | Beta feedback loop | Recruit 20 independent volunteers; record denominator, failures, first-preview latency and seven-day return. No default telemetry. |
| P1 | Recoverable batch execution | Experimental implementation exists; durable terminal history, progress records, syscall fault injection, power-loss and filesystem acceptance, and protected deployment remain. No atomic visibility claim. |
| P1 | Independent approval deployment | Signed primitive exists; separate OS identity, protected signer/executor and replay ledger, hostile tests before enforced claims. |
| P2 | Interactive review | Build a read-only TUI over a versioned preview schema; escape hostile text, support keyboard review and decline, bind final confirmation to exact plan, test cancellation and stale data. Never weaken existing review semantics. |
| P2 | Sandboxed validation | Run explicitly configured commands only in disposable state, cap runtime/output, bind results to exact plan; define test mutation policy and prove no unauthorized network or host writes. A passing test is not authorization. |
| P2 | Project policies | Existing narrow declarative policy; define trusted policy loading outside agent authority and canonical matching for any future scope patterns. Deny overrides allow. |
| P2 | Shareable evidence | Observatory and signed proofs exist; design explicit redacted export, avoid source, paths, secrets and private recovery journal content. Distinguish redacted view from signed original. |
| P3 | Platform expansion | Assess native macOS only after a supported isolation and filesystem recovery design; never advertise compatibility based on compilation. |
| P3 | Community distribution | Review landing page, obtain real demo recording, complete license and security reporting checklist, enable Discussions only with moderation capacity, then publish a reproducible Show HN and technical write-ups. |

Do not merge a security-sensitive implementation just to meet an adoption
date. Start with the flagship workflow and advance according to observed user
friction. Keep source changes in focused reviewed PRs.
