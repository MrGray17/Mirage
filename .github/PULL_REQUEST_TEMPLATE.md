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

- [ ] I checked the repository's LICENSE file and understand the contribution terms.

If no LICENSE file is present, stop and open an issue instead of submitting a code contribution.
