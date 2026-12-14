package vfs

import (
	"io"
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

// renameReplace atomically renames oldPath over newPath. On Windows it retries
// sharing/lock violations with bounded exponential backoff (the same approach as
// the Go toolchain's robustio package) because an external process, such as
// antivirus or a search indexer, can briefly hold either file. Everywhere else
// it is a plain os.Rename.
// On Windows the rename itself uses POSIX semantics where available (see platformRename).
func renameReplace(oldPath, newPath string) error {
	return renameWithRetry(platformRename, isTransientRenameErr, oldPath, newPath, renameRetryBudget, renameAccessDeniedLimit)
}

func renameWithRetry(
	rename func(oldPath, newPath string) error,
	classify func(error) (transient, accessDenied bool),
	oldPath, newPath string,
	budget, accessDeniedBudget time.Duration,
) error {
	start := time.Now()
	delay := time.Millisecond
	for {
		err := rename(oldPath, newPath)
		if err == nil {
			return nil
		}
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
