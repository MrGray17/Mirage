# Real coding-agent acceptance

The existing `mirage check` and plugin inventory checks are necessary but
not sufficient to establish real-client compatibility. This protocol adds
operator-witnessed tool calls and machine-checked synthetic file outcomes.

## Test on clean accounts

For each supported client, record exact client version, Mirage release/commit,
plugin version, OS/architecture and WSL distribution (if relevant). Start from
a clean disposable account or VM. Install the pinned Mirage release following
the quickstart, restart the client, and run:

```sh
python3 scripts/accept-client.py --agent codex --client-version CLIENT_VERSION --plugin-version PLUGIN_VERSION
```

On Windows use the native Python interpreter with the native Mirage frontend
on PATH (or use the Linux interpreter for a Linux agent inside WSL).
Substitute claude or opencode when testing those clients. Versions must be
actual observed versions. Python is needed only for this test harness.
Fixtures are created under `~/.local/share/mirage/acceptance`, outside the system
temporary root. Use `--workspace-parent DIR` to choose another client-accessible
location. The harness rejects temporary-root overlap and runs a real no-write
proposal against the actual fixture before asking you to open the client.
The harness creates synthetic files, checks registration, asks you to witness
real tool discovery and the preview/decline/fresh-preview/apply sequence, and
checks the complete expected file set and bytes after each step. A real agent
must be installed, authenticated and interactive; the harness does not launch
or impersonate one. The synthetic folder is not a Git repository; if a client
cannot use it, report that setup limitation rather than altering the checks.

Save the JSON report if desired (stdout is the report; instructions are stderr).
The timing starts after client discovery, so it does not replace the
installer-to-first-preview adoption metric. The result is operator-witnessed
and locally checked, not cryptographically authenticated. Do not mark a
client Verified until a maintainer repeats the pinned workflow, records the
environment, and reviews the result. Retain failures and skips as well as
passes. Close the client before manually removing the disposable folder.

## Upgrade and removal acceptance

1. Record unrelated client settings and plugin inventory in a disposable account.
2. Install the earlier supported version and run the local check. Upgrade using
   the pinned target installer, restart, and repeat the actual client round trip.
3. Verify version and frontend/backend agreement; confirm unrelated settings
   and plugin entries are unchanged.
4. Follow the [removal guide](uninstall.md). Confirm Mirage tools are absent
   after restart and unrelated plugins still work.
5. Reinstall and repeat the local check. Record each failure, not only the
   final successful state.

No clean-account client run or uninstall run is claimed by adding this guide.
See the [compatibility matrix](agent-harnesses.md#compatibility-status).
