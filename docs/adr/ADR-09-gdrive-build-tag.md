# ADR-09: Google Drive is frozen behind a build tag

- **Status:** Accepted
- **Date:** 2026-12-02
- **Affects:** Phase 0, Phase 12

## Context

The pivot replaces Google Drive and Google sign-in as the default path with
localfs and SigV4. Deleting the code in the same change makes the diff large and
removes the option to keep Drive as an optional hybrid provider.

## Decision

The `internal/gdrive` package and its integration points are compiled only under
the `gdrive` build tag. Google Drive and Google sign-in are out of the default
build. The packages stay in the tree; they are not deleted in V1.

- `go build ./...` builds the default (localfs + admin) binary.
- `go build -tags gdrive ./...` also builds the Google Drive provider.

## Consequences

- The default binary has no Google dependencies at runtime or in the build.
- The optional provider remains available and testable.
- CI must build and test both tag sets.
