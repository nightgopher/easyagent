//go:build !unix

package extagent

import "os/exec"

func isolateAgent(cmd *exec.Cmd) {}
