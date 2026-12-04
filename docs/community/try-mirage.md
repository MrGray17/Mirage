# Try Mirage without an AI model

This is a reproducible cooperative CLI demo for Linux or WSL. It uses synthetic
files, not your own project. Install Mirage using the [quickstart](../quickstart.md).
Python 3 is required for the demo harness only, not for Mirage itself.

From a checkout of this repository:

```sh
python3 scripts/demo-proposal.py
```

The script creates a private temporary workspace, requests an exact preview,
prints the real returned diff, and checks the original file and an unrelated
file byte for byte. No model, Docker, or provider credential is used.

To also exercise the exact approval-and-commit flow on the synthetic workspace:

```sh
python3 scripts/demo-proposal.py --apply
```

The flag explicitly authorizes the synthetic edit only. The script also
checks that the same approval cannot be reused after the baseline changes.
It uses a separate temporary configuration directory for the commit journal.
Successful runs remove the synthetic workspace; failures retain it and print
its location for investigation. No existing project is modified.

The demo checks outcomes and file bytes rather than printing a canned success.
It is not a sandbox demonstration, a human-consent proof, a benchmark, or
real-client compatibility evidence. The approval assertion is supplied by the
demo caller. For a real coding-agent round trip, follow the
[beta testing guide](beta-testing.md).

For the separate isolated runtime, see the [release acceptance guide](../release-acceptance.md).
