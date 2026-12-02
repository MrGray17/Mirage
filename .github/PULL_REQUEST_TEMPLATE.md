## Summary

What problem does this change solve?

## Design

- What changed?
- Why is this the right boundary?
- What alternatives did you consider?

## Security and correctness

- [ ] I identified the relevant trust boundary.
- [ ] I preserved CommittedEffects ⊆ AuthorizedEffects.
- [ ] I added regression coverage for the reported behavior.
- [ ] I added negative tests for forbidden or malformed behavior.
- [ ] I considered races, cancellation, crashes, and recovery where relevant.
- [ ] I updated the threat model and documented remaining limitations.

## Validation

- [ ] gofmt on changed Go files.
- [ ] go vet ./...
- [ ] go test -race -count=1 ./...
- [ ] Relevant Windows/WSL or Linux integration checks.
- [ ] I have not described an unrun or skipped test as passing.

Commands and results:

## Documentation and compatibility

- [ ] User-facing documentation and examples are updated.
- [ ] Compatibility claims are backed by a real client round trip.
- [ ] No credentials, private data, generated binaries, or unreviewed third-party code are included.

## Licensing

- [ ] I read LICENSE and understand Apache-2.0, including Section 5 for intentionally submitted contributions.
- [ ] I have the right to submit all included material and have identified third-party code, generated content, and applicable license notices.
