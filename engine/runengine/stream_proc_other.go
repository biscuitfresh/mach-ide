//go:build !unix

package runengine

import (
	"os/exec"
	"time"
)

func configureStreamCmd(cmd *exec.Cmd) {
	cmd.WaitDelay = 250 * time.Millisecond
}
