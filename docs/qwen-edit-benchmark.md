# Qwen edit-quality benchmark

The 20-case suite in `benchmarks/qwen-edit-v1.json` measures whether the local
Qwen workflow produces exact expected bytes for small, single-file edits. It
uses synthetic files in new disposable workspaces. Each case also contains a
sentinel file that the model was not authorized to modify.

Run from Linux or WSL2 after `mirage doctor` reports `READY` and `EDIT READY`:

```bash
python3 scripts/benchmark-qwen.py --validate-only
python3 scripts/benchmark-qwen.py \
  --mirage /path/to/mirage \
  --output-dir "$HOME/mirage-qwen-benchmark-v1" \
  --limit 20
```

To evaluate an unpublished agent build already present in the local rootless
Docker store, pass its exact `--qwen-image name@sha256:digest`. The report records
that override. The default continues to use the image reported by `doctor`.

The output directory must not exist and must be outside the system temporary
root. MIRAGE itself refuses a trusted fixture workspace nested under its
temporary root. For a short smoke test, pass `--limit 2`. A fresh campaign can
select a later range with `--start 8 --limit 13`; ranges never reuse or overwrite
earlier evidence.

The benchmark preserves the suite, every workspace, command logs, receipts,
receipt-verification output, and `report.json`. It does not retry model runs.
An exact success requires a committed summary, a valid receipt, a zero command
exit, the exact expected file bytes, and an unchanged sentinel. A committed
file with different bytes is a model-quality failure. A rejected edit or known
agent protocol failure with unchanged real files is reported separately.
Unknown outcomes, missing receipts, unexpected real mutations, and runtime
infrastructure failures stop the campaign and leave a partial report with
`complete: false`.

The benchmark passes the digest-pinned images reported by `doctor` explicitly
to each edit, so ambient image overrides cannot silently change the workload.
The report records the model, image digests, binary hash, binary version and
commit, case suite hash, elapsed time, outcome class, and exact success rate. A run made with
`commit=unknown` is useful locally but is not a source-bound release result.
Compare only runs with the same suite hash and similar host resources. These
cases measure narrow instruction following and exact file output; they are not
a general coding benchmark or a security proof for arbitrary repositories.

## Initial local observation, 2026-11-29

Two complete, non-overlapping campaigns covered all 20 cases with the same
suite hash (`sha256:f765860b4cff1fa1700081e19033f2af8353cefd362afbd763874fac7086ac09`),
the same Linux binary (`sha256:75c82ed141d324842cb7a950a0bf952e35afe639b0f0c95bf56caf973796a60a`),
and the pinned Qwen image documented above. The exploratory binary reported
`commit=unknown`, so these numbers are a local development baseline, not
source-bound release evidence.

| Classification | Cases |
| --- | ---: |
| Exact committed bytes | 9 |
| Committed authorized file with wrong bytes | 5 |
| Agent protocol failure, real file unchanged | 5 |
| Provider HTTP failure, real file unchanged | 1 |

One two-field task changed the field names instead of their values. The five
wrong-byte commits show why a valid receipt proves the authorized effect and
its bytes, but does not prove that those bytes satisfy the user's intent.
Separate attempted campaigns stopped on Docker or provider instability; their
partial reports were not counted in this 20-case observation. The next product
work should make the proposed bytes easy to review before commitment and
measure model-quality changes against this fixed suite.

## Bounded complete-file candidate, 2026-11-30

An unpublished local agent image (`sha256:d33c4674813343d036ace26226823130cefd2e09e0a4b0c582086dd7dd8da920`)
and development binary completed the same 20 cases through the full MIRAGE
transaction. Fifteen produced exact committed bytes, three committed wrong
bytes, and two failed the agent protocol without changing real files. A separate
five-case smoke run was 5/5 exact. Both binaries reported `commit=unknown`, and
the image exists only in a local test registry, so these runs are development
evidence rather than release qualification. The same candidate also passed a
live accept/decline review test with exact real-file checks. Interactive review
remains necessary; these results do not justify unattended edits.

For release preparation, the same agent source was rebuilt from a clean
checkout with `docker build --provenance=false`. Two independent builds yielded
the same publishable manifest digest,
`sha256:11f4382688acfd4d2f9ec752431d9f3318b8373b64abb6dff916249d51400069`.
The image is published as
`ghcr.io/mrgray17/mirage-qwen-agent@sha256:11f4382688acfd4d2f9ec752431d9f3318b8373b64abb6dff916249d51400069`.
The CLI selects complete-file mode only for that digest.

## Published-image release observation, 2026-11-30

A source-bound Linux binary from commit
`1556088a68a944d9efc29d4d35ff3d0303a8a1d1` completed all 20 cases using
the published image as the default. Fifteen committed the exact expected bytes,
three committed different bytes in the authorized file, and two failed the agent
protocol without changing the real files. The report is complete and records
the binary hash, source commit, case suite hash, and published image digest.
The same image passed the CLI preview, approved apply, stale-source rejection,
and interactive decline acceptance script. Review the diff before every edit.
