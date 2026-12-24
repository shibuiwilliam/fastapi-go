//go:build !unix

package main

import "os/exec"

func ownProcessGroup(*exec.Cmd) {}

func exitCode(cmd *exec.Cmd, err error) int {
	if err == nil {
		return 0
	}
	if cmd.ProcessState != nil {
		return cmd.ProcessState.ExitCode()
	}
	return 1
}
