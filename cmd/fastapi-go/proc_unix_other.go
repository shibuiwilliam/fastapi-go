//go:build unix && !linux

package main

import "syscall"

// parentDeathSignal: only Linux has PR_SET_PDEATHSIG. On other systems a CLI that is killed
// with SIGKILL leaves the program running (docs/design/cli.md section 8).
func parentDeathSignal(*syscall.SysProcAttr) {}
