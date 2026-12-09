//go:build unix

package terminal

import (
	"io"
	"os"
	"os/exec"

	"github.com/creack/pty"
)

type ptyHandle interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
	PID() int
	Wait() (int, error)
}

type unixPTY struct {
	f   *os.File
	cmd *exec.Cmd
}

func (u *unixPTY) Read(p []byte) (int, error)  { return u.f.Read(p) }
func (u *unixPTY) Write(p []byte) (int, error) { return u.f.Write(p) }
func (u *unixPTY) Close() error                { return u.f.Close() }

func (u *unixPTY) PID() int {
	if u.cmd != nil && u.cmd.Process != nil {
		return u.cmd.Process.Pid
	}
	return 0
}

func (u *unixPTY) Wait() (int, error) {
	if u.cmd == nil {
		return 0, nil
	}
	err := u.cmd.Wait()
	if err == nil {
		return 0, nil
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode(), nil
	}
	return -1, err
}

func (u *unixPTY) Resize(cols, rows int) error {
	return pty.Setsize(u.f, &pty.Winsize{
		Cols: uint16(cols),
		Rows: uint16(rows),
	})
}

func startWithPTY(cmd *exec.Cmd, cols, rows int) (ptyHandle, error) {
	f, err := pty.StartWithSize(cmd, &pty.Winsize{
		Cols: uint16(cols),
		Rows: uint16(rows),
	})
	if err != nil {
		return nil, err
	}
	return &unixPTY{f: f, cmd: cmd}, nil
}
