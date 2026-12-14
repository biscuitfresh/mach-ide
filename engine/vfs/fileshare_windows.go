//go:build windows

package vfs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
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
// FILE_SHARE_DELETE is also required for platformRename's POSIX-semantics
// replace to succeed while a reader is open.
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

var (
	modKernel32                    = syscall.NewLazyDLL("kernel32.dll")
	procSetFileInformationByHandle = modKernel32.NewProc("SetFileInformationByHandle")
)

const (
	fileRenameInfoExClass         = 22 // FILE_INFO_BY_HANDLE_CLASS: FileRenameInfoEx
	fileRenameFlagReplaceIfExists = 0x1
	fileRenameFlagPosixSemantics  = 0x2
	accessDelete                  = 0x00010000
	accessSynchronize             = 0x00100000
)

// fileRenameInfoEx mirrors FILE_RENAME_INFO (flags variant).
type fileRenameInfoEx struct {
	Flags          uint32
	RootDirectory  syscall.Handle
	FileNameLength uint32 // bytes, excluding the terminating NUL
	FileName       [1]uint16
}

// platformRename renames oldPath over newPath.
//
// os.Rename uses MoveFileEx(MOVEFILE_REPLACE_EXISTING), which fails with
// ERROR_ACCESS_DENIED/ERROR_SHARING_VIOLATION whenever *any* handle is open on
// the target, even one opened with FILE_SHARE_DELETE. Instead it first tries a
// POSIX-semantics rename (FileRenameInfoEx with FILE_RENAME_FLAG_POSIX_SEMANTICS,
// Windows 10 1709+/NTFS), which unlinks the replaced file immediately and lets
// existing FILE_SHARE_DELETE readers keep their handle, like rename(2) on Unix.
// On systems or file systems that do not support it, it falls back to os.Rename.
func platformRename(oldPath, newPath string) error {
	err := posixRename(oldPath, newPath)
	if err == nil {
		return nil
	}
	if errors.Is(err, errUnsupportedPosixRename) {
		return os.Rename(oldPath, newPath)
	}
	return &os.LinkError{Op: "rename", Old: oldPath, New: newPath, Err: err}
}

var errUnsupportedPosixRename = errors.New("posix rename unsupported")

func toVerbatimPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	switch {
	case strings.HasPrefix(abs, `\\?\`):
		return abs, nil
	case strings.HasPrefix(abs, `\\`):
		return `\\?\UNC\` + abs[2:], nil
	default:
		return `\\?\` + abs, nil
	}
}

func posixRename(oldPath, newPath string) error {
	if err := procSetFileInformationByHandle.Find(); err != nil {
		return errUnsupportedPosixRename
	}
	oldVerb, err := toVerbatimPath(oldPath)
	if err != nil {
		return err
	}
	newVerb, err := toVerbatimPath(newPath)
	if err != nil {
		return err
	}
	oldPtr, err := syscall.UTF16PtrFromString(oldVerb)
	if err != nil {
		return err
	}
	name, err := syscall.UTF16FromString(newVerb) // includes trailing NUL
	if err != nil {
		return err
	}
	h, err := syscall.CreateFile(
		oldPtr,
		accessDelete|accessSynchronize,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)

	// Buffer large enough for the header plus the whole name, 8-byte aligned.
	hdr := int(unsafe.Offsetof(fileRenameInfoEx{}.FileName))
	size := hdr + len(name)*2
	buf := make([]uint64, (size+7)/8)
	info := (*fileRenameInfoEx)(unsafe.Pointer(&buf[0]))
	info.Flags = fileRenameFlagReplaceIfExists | fileRenameFlagPosixSemantics
	info.FileNameLength = uint32((len(name) - 1) * 2)
	dst := unsafe.Slice((*uint16)(unsafe.Add(unsafe.Pointer(info), hdr)), len(name))
	copy(dst, name)

	r1, _, e1 := procSetFileInformationByHandle.Call(
		uintptr(h),
		uintptr(fileRenameInfoExClass),
		uintptr(unsafe.Pointer(info)),
		uintptr(size),
	)
	if r1 != 0 {
		return nil
	}
	if en, ok := e1.(syscall.Errno); ok {
		switch en {
		case 1, 50, 87, 120: // INVALID_FUNCTION, NOT_SUPPORTED, INVALID_PARAMETER, CALL_NOT_IMPLEMENTED
			return errUnsupportedPosixRename
		}
		return en
	}
	return e1
}
