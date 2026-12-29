package vfs

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	renameRetryBudget       = 2 * time.Second
	renameAccessDeniedLimit = 500 * time.Millisecond
	renameRetryMaxDelay     = 50 * time.Millisecond
)

// readFileShared reads the whole file like os.ReadFile, but through openShared so
// that on Windows the read never blocks a concurrent rename/replace of the file.
func readFileShared(path string) ([]byte, error) {
	f, err := openShared(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	size := 512
	if info, err := f.Stat(); err == nil && info.Size() > 0 && info.Size() < 1<<31 {
		size = int(info.Size()) + 1
	}
	buf := make([]byte, 0, size)
	for {
		if len(buf) == cap(buf) {
			buf = append(buf, 0)[:len(buf)]
		}
		n, err := f.Read(buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]
		if err != nil {
			if err == io.EOF {
				err = nil
			}
			return buf, err
		}
	}
}

// renameReplace atomically renames oldPath over newPath. Both must be in the
// same directory (WriteFileAtomic's temp file is a sibling of its target).
//
// The rename goes through os.Root, whose Windows implementation replaces the
// target with POSIX semantics (FILE_RENAME_POSIX_SEMANTICS, falling back to a
// classic rename on file systems without it). Unlike os.Rename's MoveFileEx,
// that succeeds while other handles opened with FILE_SHARE_DELETE (openShared)
// are reading the target, matching rename(2) on Unix.
//
// Handles opened without FILE_SHARE_DELETE, such as antivirus, search indexers
// or language servers, still block the rename, so on Windows sharing/lock
// violations are retried with bounded exponential backoff, the same approach as
// the Go toolchain's robustio package. Elsewhere nothing is retried.
func renameReplace(oldPath, newPath string) error {
	dir := filepath.Dir(newPath)
	if filepath.Dir(oldPath) != dir {
		return &os.LinkError{Op: "rename", Old: oldPath, New: newPath, Err: errors.New("source and target must share a directory")}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	rename := func(oldPath, newPath string) error {
		return root.Rename(filepath.Base(oldPath), filepath.Base(newPath))
	}
	return renameWithRetry(rename, isTransientRenameErr, oldPath, newPath, renameRetryBudget, renameAccessDeniedLimit)
}

func renameWithRetry(
	rename func(oldPath, newPath string) error,
	classify func(error) (transient, accessDenied bool),
	oldPath, newPath string,
	budget, accessDeniedBudget time.Duration,
) error {
	start := time.Now()
	delay := time.Millisecond
	attempt := 0
	for {
		attempt++
		err := rename(oldPath, newPath)
		if err == nil {
			if attempt > 1 {
				Diagf("DIAG rename ok after attempt=%d elapsed=%v\n", attempt, time.Since(start))
			}
			return nil
		}
		Diagf("DIAG rename fail attempt=%d elapsed=%v err=%#v\n", attempt, time.Since(start), err)
		transient, accessDenied := classify(err)
		if !transient {
			return err
		}
		limit := budget
		if accessDenied {
			limit = accessDeniedBudget
		}
		if time.Since(start)+delay > limit {
			return err
		}
		time.Sleep(delay)
		if delay < renameRetryMaxDelay {
			delay *= 2
		}
	}
}

// Temporary CI diagnostics (to be reverted).
var (
	diagMu    sync.Mutex
	diagLines []string
)

func Diagf(format string, args ...any) {
	diagMu.Lock()
	diagLines = append(diagLines, time.Now().Format("15:04:05.000")+" "+fmt.Sprintf(strings.TrimSuffix(format, "\n"), args...))
	diagMu.Unlock()
}

func DiagDrain() []string {
	diagMu.Lock()
	defer diagMu.Unlock()
	out := diagLines
	diagLines = nil
	return out
}
