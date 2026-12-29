//go:build !windows

package vfs

import "os"

// openShared is a plain os.Open off Windows, where unlink/rename never conflict
// with open readers.
func openShared(path string) (*os.File, error) { return os.Open(path) }

// isTransientRenameErr is always false off Windows: rename-over is not retried.
func isTransientRenameErr(error) (transient, accessDenied bool) { return false, false }
