//go:build windows

package runengine

import (
	"os/exec"
	"strconv"
	"time"
)

func configureStreamCmd(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		// Kill the entire process tree (/T /F) so child processes release stdout/stderr pipes immediately.
		killErr := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
		if killErr != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = 250 * time.Millisecond
}
