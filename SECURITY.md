# Security policy

MIRAGE is a security-sensitive project. Reports about authorization bypass, workspace escape, sandbox escape, secret exposure, incorrect commit/recovery behavior, or evidence integrity should be handled privately.

## Report a vulnerability

**Do not publish exploit details, proof-of-concept code, credentials, or affected private repository data in a public issue or pull request.**

1. Open the repository's Security tab and use Report a vulnerability to create a private GitHub Security Advisory, if private vulnerability reporting is enabled.
2. If that option is unavailable, contact the maintainer privately using the contact method published on the repository owner's GitHub profile. Do not post technical details publicly while requesting a private reporting route.
3. Include the affected Mirage version and full commit SHA, operating system and backend, a concise impact description, minimal reproduction steps, and relevant sanitized logs.

Do not test against systems or repositories you do not own or have explicit permission to assess. Do not include API keys, access tokens, private keys, or real customer data in a report.

## What to expect

There is currently no published vulnerability-response SLA or formal backport window. The maintainer will acknowledge reports as soon as practical, work to reproduce and assess the issue, and coordinate disclosure after a fix or mitigation is available. Please allow reasonable time for investigation before public disclosure.

The project does not currently publish a supported-version matrix. When possible, reproduce against the latest published release and the default branch, and identify both exact versions.

## Scope and trust model

The security review and README trust model describe the current assumptions and known limits. In particular:

- A cooperative MCP plugin controls only effects routed through Mirage; it does not intercept a harness's independent write tools.
- Prompts, MCP annotations, model claims, and caller-supplied approval booleans are not independent authorization.
- The isolated runtime's guarantees depend on the documented host, kernel, rootless Docker, and trusted control-plane assumptions.
- A verified receipt is evidence about a run; it does not grant authority or prove a compromised host trustworthy.

Please report a mismatch between documented guarantees and actual behavior as a security issue, even if it does not immediately yield a known exploit.
