# Full-screen saved-task review

```sh
mirage task-publication review --plan /exchange/plan.json
mirage task-publication review --plan /exchange/plan.json --approval /exchange/approval.json
```

Linux/WSL interactive terminal. Tab switches Files, Diff, Validation and
Security views. j/k select or scroll, n/p switch file, Enter opens the diff,
space scrolls, q exits. Long diff lines wrap and are navigable. The viewer
escapes untrusted artifact text and restores terminal settings on ordinary
exit and handled interrupt/termination. No approval, execution or mutation
is available here. The saved envelope is shown as unverified display data;
the independent signer/executor perform authoritative checks. This interface
uses the already pinned x/sys dependency, no additional TUI library.
