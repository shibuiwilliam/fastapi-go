//go:build unix

package main

import (
	"os/exec"
	"syscall"
)

// ownProcessGroup puts the program in a process group of its own, and where the system can,
// has it killed when this process dies (see parentDeathSignal).
func ownProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	parentDeathSignal(cmd.SysProcAttr)
}

// exitCode is the exit code of a finished command: 128+n after the signal n.
func exitCode(cmd *exec.Cmd, err error) int {
	if err == nil {
		return 0
	}
	if cmd.ProcessState == nil {
		return 1
	}
	if st, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && st.Signaled() {
		return 128 + int(st.Signal())
	}
	return cmd.ProcessState.ExitCode()
}
