//go:build linux

package main

import "syscall"

// parentDeathSignal asks the kernel to send SIGKILL to the program when the thread that
// started it ends, so that a CLI that is killed (SIGKILL, the OOM killer) does not leave the
// server running. runProgram keeps the starting goroutine on its thread for as long as the
// program runs, which is what makes "the thread ends" mean "the CLI ends".
func parentDeathSignal(a *syscall.SysProcAttr) { a.Pdeathsig = syscall.SIGKILL }
