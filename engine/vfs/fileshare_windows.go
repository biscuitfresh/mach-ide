//go:build windows

package vfs

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// Win32 error codes that Windows reports for transient sharing conflicts.
const (
	errorAccessDenied   = syscall.Errno(5)  // ERROR_ACCESS_DENIED
	errorSharingViolatn = syscall.Errno(32) // ERROR_SHARING_VIOLATION
	errorLockViolation  = syscall.Errno(33) // ERROR_LOCK_VIOLATION
)

// openShared opens path read-only with FILE_SHARE_READ|WRITE|DELETE.
//
// Go's os.Open on Windows omits FILE_SHARE_DELETE, so while any engine reader
// (watcher reconcile, workspace indexer, history snapshot...) has a file open,
// an atomic save that renames over it fails with ERROR_SHARING_VIOLATION.
// FILE_SHARE_DELETE is also what lets renameReplace's POSIX-semantics replace
// succeed while such a reader is open.
func openShared(path string) (*os.File, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	h, err := syscall.CreateFile(
		p,
		syscall.GENERIC_READ,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// isTransientRenameErr reports whether err is a Windows sharing/lock conflict
// that commonly clears within milliseconds (an external reader such as an
// antivirus scanner, search indexer or another process closing its handle).
// The second result is true when the error is an access-denied error, which
// is also what a genuinely read-only target produces, so it gets a shorter
// retry budget.
func isTransientRenameErr(err error) (transient, accessDenied bool) {
	switch {
	case errors.Is(err, errorSharingViolatn), errors.Is(err, errorLockViolation):
		return true, false
	case errors.Is(err, errorAccessDenied):
		return true, true
	}
	return false, false
}
