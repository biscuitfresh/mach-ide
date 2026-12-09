//go:build !unix && !windows

package terminal

import (
	"errors"
	"io"
	"os/exec"
)

type ptyHandle interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
	PID() int
	Wait() (int, error)
}

func startWithPTY(_ *exec.Cmd, _, _ int) (ptyHandle, error) {
	return nil, errors.New("terminal: PTY not supported on this platform")
}
