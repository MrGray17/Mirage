# Why MIRAGE?

AI coding agents can be useful because they inspect projects and make changes. That also means they may encounter untrusted instructions in repository files, issue descriptions, dependencies, or tool output while holding access to valuable project data and write capabilities.

A prompt that says "be careful" is not an enforcement mechanism. An agent's own action log is not independent proof of what changed. A sandbox limits what a process can reach, but isolation alone does not decide which resulting changes should become part of the real project.

MIRAGE focuses on the boundary between an agent's attempted work and the effects that are allowed to become real.

## The central question

Not only:

> What can the agent execute?

Also:

> Which exact effects are authorized to cross into the developer's real workspace?

MIRAGE is built around:

    CommittedEffects ⊆ AuthorizedEffects

For supported isolated workflows, the agent works in a disposable workspace. MIRAGE freezes and independently scans the final state, derives the actual changes, checks them against an explicit contract, revalidates the real target, and only then commits permitted effects.

The evidence path is separate:

    trusted execution facts
        → effect graph
        → verifiable receipt
        → read-only Observatory

A receipt explains a run. It does not authorize a change.

## Autonomy without permission fatigue

A useful security design should not turn every low-level tool call into another dialog. Repeated prompts are easy to dismiss, and a user can approve an action without understanding its consequences. For supported enforced workflows, MIRAGE's design goal is to let an agent do bounded work inside a disposable environment, automatically reject effects outside its contract, and ask the developer to review the actual resulting change before it reaches the real project.

This is not a claim that every current integration works this way. Cooperative MCP proposals remain limited to the changes the harness routes through MIRAGE, and each adapter needs its own acceptance tests before stronger claims are made.

## Where MIRAGE fits

| Layer | Responsibility |
| --- | --- |
| Agent or model | Understands the task and proposes work |
| Execution sandbox | Restricts the process, filesystem, network, and credentials it can access |
| MIRAGE policy and reconciliation | Determines which observed effects are allowed |
| MIRAGE commit boundary | Applies only the verified, authorized effects |
| Receipt and Observatory | Explain what happened without granting authority |

MIRAGE is not a replacement for every sandbox, coding agent, or model provider. Its enforced runtime currently relies on the documented Linux/rootless-Docker environment. Other execution backends should be added only when their security properties can be tested to the same standard.

## Two integration modes

### Cooperative integration

Use your existing coding agent and model through MCP or the structured CLI.

- No second model or provider credential is required by MIRAGE for proposal tools.
- MIRAGE can preview and commit exact changes submitted through its tools.
- The agent remains outside MIRAGE's process sandbox.
- Native file tools, shell commands, and other independent write paths are not intercepted.

This mode is convenient and model-agnostic, but its guarantee is limited to effects routed through MIRAGE.

### Enforced runtime

Run a supported agent through MIRAGE's isolated runtime.

- The agent works in a disposable workspace.
- The real project is not mounted as a writable agent workspace.
- Final-state changes are scanned independently of the agent's narration.
- Explicit contracts, freshness checks, and a narrow trusted commit path decide what becomes real.

This mode has stronger enforcement, but only for supported adapters and within the documented host, kernel, and runtime assumptions.

Do not confuse a cooperative plugin with an enforced runtime. They provide different guarantees.

## What MIRAGE is trying to make easy

- Keep using the coding agent and model you already prefer.
- Review a precise, bounded change rather than trusting a broad promise from a model.
- Reject unauthorized changes even if the agent claims the task succeeded.
- Preserve evidence that can be independently checked.
- Make security guarantees understandable and testable instead of relying on marketing language.

## What MIRAGE does not claim

- It does not intercept every native tool of every coding agent.
- It does not prove that a model understood the task or produced good code.
- A prompt, MCP annotation, or caller-supplied approval boolean is not an independent trust boundary.
- A cooperative workspace lock does not stop arbitrary external processes from writing concurrently.
- A recoverable multi-file sequence is not atomic visibility to arbitrary filesystem readers.
- A verified receipt does not make a compromised host trustworthy.
- A configuration example or successful build does not prove a client integration works; real round-trip acceptance is required.

Read the [security review](security-review.md) and [release acceptance guide](release-acceptance.md) before relying on MIRAGE for sensitive work.

## How to evaluate it

1. Follow the [five-minute quickstart](quickstart.md).
2. Run the deterministic demo from the README.
3. Read the trust model and current limitations.
4. Inspect the source and run the tests.
5. Try it on a disposable project before trusting it with important work.

MIRAGE should earn trust through repeatable behavior, honest boundaries, and useful developer experience—not through claims that cannot be reproduced.
