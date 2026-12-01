# Agent-independent integration roadmap

Git gives developers version control. Mirage aims to give AI agents controlled transactional execution.

## Two guarantees, not one

| Mode | Integration | Boundary |
| --- | --- | --- |
| Cooperative plugin | Local stdio MCP or structured CLI, caller's existing model | Only submitted effects; approval is a caller assertion |
| Enforced runtime | Supported isolated process adapters | Agent cannot directly write the real workspace within the configured isolation boundary |

Keep these descriptions separate in UI, documentation and tests. MCP annotations, skills and prompting are not security enforcement.

## Planned increments

1. Make agent-independent proposals discoverable, bind previews to the resolved workspace path, and provide project-scoped MCP configuration and generic client examples.
2. Separate the preview-only MCP interface from an operator-controlled review command. Stronger independent approval bound to workspace identity, expiry and one-time use requires a distinct trust boundary; do not claim a same-account terminal proves human consent.
3. Specify bounded multi-file transaction semantics, including partial failure and durable recovery, before extending the committer. Atomic per-file replacement is not atomic across files. Reject unsupported effects until the protocol and crash tests exist.
4. Add isolated process adapters for additional agents. Prevent bypass using filesystem/network/process boundaries rather than prompt instructions. Prove each adapter with hostile fixtures.
5. Publish a stable public protocol and SDK only after versioning, compatibility and acceptance testing. Add package/marketplace distribution without duplicating security logic.

## Acceptance criteria for each integration

- No second model or provider credentials required for cooperative proposals.
- Preview changes no project files; apply rejects changed source, bytes or workspace.
- Fail closed for unsupported effects; preserve the existing commit and recovery guarantees.
- State precisely what is enforced versus what relies on the harness.
- Run Linux and Windows/WSL compatibility checks and a real client round trip before labeling a client integration verified.
- Keep all changes reviewable; no release or merge without test evidence.

## Explicit non-goals for the first increment

No native tool interception, universal isolation, multi-file atomicity, independent human consent, native macOS backend, or marketplace publication is implied by the cooperative plugin.
