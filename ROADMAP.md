# MIRAGE roadmap

This roadmap describes direction, not delivery promises. Priorities can change as security reviews, real client tests, and developer feedback reveal what matters most.

## Product direction

Make it easy for developers to use their preferred AI coding agent while keeping file changes explicit, reviewable, bounded, and independently verifiable.

The key distinction is between two integration modes:

- **Cooperative integration:** an agent proposes changes through MCP or the structured CLI. Mirage can enforce the effects routed through it, but cannot intercept the agent's other tools.
- **Enforced runtime:** a supported agent runs inside a controlled environment that prevents direct access to the real workspace within the stated threat model.

These modes must never be presented as equivalent.

## Now: earn trust

- Keep the existing single-file commit and isolated-runtime guarantees correct, testable, and clearly documented.
- Close gaps found by security review; keep crash, race, cancellation, and hostile-filesystem regression tests in CI.
- Validate the actual Windows frontend-to-WSL backend path, not just compilation.
- Make first-run installation, diagnostics, and the deterministic demo reliable for a new developer.
- Reduce approval fatigue by reviewing bounded final effects instead of adding prompts to every low-level operation, but only where the runtime can enforce the boundary.
- Publish precise client compatibility claims backed by real round-trip tests.
- Establish a maintainable contribution, support, and vulnerability-reporting process.

## Next: expand safely

- Complete an independent approval boundary that is protected from the agent process and its credentials.
- Finish multi-file transaction semantics only when crash recovery, filesystem races, and partial visibility are explicitly specified and tested.
- Add supported agent adapters only when their filesystem, process, network, and credential boundaries can be enforced and adversarially tested.
- Stabilize and version the public integration protocol before promising SDK compatibility.

## Later: make it useful across teams

- Broaden client and platform coverage based on demonstrated demand.
- Explore policy distribution, team-level administration, and auditable approval workflows.
- Improve evidence export and operator workflows without turning evidence into authority.
- Consider a public SDK and additional distribution channels after protocol stability and compatibility tests exist.

## Explicit non-goals unless the threat model changes

- Claiming universal interception of every coding agent's native tools.
- Treating prompts, MCP annotations, or same-account terminal confirmation as a security boundary.
- Claiming atomic visibility for an in-place multi-file filesystem update.
- Claiming a client or platform is supported based only on configuration examples or successful compilation.
- Adding integrations faster than the project can maintain their security and compatibility tests.

## How to influence the roadmap

Open a feature request that explains the developer problem, the workflow affected, and what a successful outcome would look like. Evidence from real usage is more useful than a list of fashionable technologies.
