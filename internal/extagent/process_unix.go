//go:build unix

package extagent

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// CLI launchers such as npm's codex spawn a child that owns the network
// connection. Stop the entire isolated group when the request is canceled.
func isolateAgent(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
