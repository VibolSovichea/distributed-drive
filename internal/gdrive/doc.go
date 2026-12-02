// Package gdrive implements the optional Google Drive storage provider.
//
// The implementation is gated behind the `gdrive` build tag (ADR-09). In the
// default build this package is intentionally empty so the tree still builds
// without any Google dependencies.
package gdrive
