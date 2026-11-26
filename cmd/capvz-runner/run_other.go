//go:build !darwin

/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package main

import (
	"context"
	"errors"
)

// runVM is a stub on non-macOS platforms. The real implementation
// (run_darwin.go) links Apple's Virtualization.framework through
// github.com/Code-Hex/vz/v3, which only compiles on macOS with cgo. This stub
// exists so the controller side (and `GOOS=linux go build ./...`) builds without
// the vz dependency; the darwin binaries are built by the macOS CI job and on
// the user's Mac.
func runVM(_ context.Context, _ runnerConfig) error {
	return errors.New("capvz-runner only runs on macOS (Apple Virtualization.framework); build and run it on an Apple-Silicon Mac")
}
