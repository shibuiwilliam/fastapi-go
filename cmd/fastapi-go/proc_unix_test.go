//go:build unix

package main

import (
	"bytes"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The signal tests start /bin/sh as the program and signal this test process: runProgram
// has registered for the signals, passes each on to the program once, and returns the exit
// code that a shell would report: 128+n after a signal n.

// runShell runs the script as the program in a goroutine and returns when it has printed
// "ready" (it is started and waiting) with a function that waits for the exit code.
func runShell(t *testing.T, script string) (wait func() (code int, out string)) {
	t.Helper()
	var out, errOut = newSyncBuffer(), newSyncBuffer()
	done := make(chan int, 1)
	go func() {
		done <- runProgram("/bin/sh", []string{"-c", script}, []string{"PATH=/usr/bin:/bin"}, streams{out, errOut})
	}()
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(out.String(), "ready") {
		if time.Now().After(deadline) {
			t.Fatalf("the program did not start: %q %q", out.String(), errOut.String())
		}
		select {
		case code := <-done:
			t.Fatalf("the program ended with %d before it was ready: %q %q", code, out.String(), errOut.String())
		case <-time.After(10 * time.Millisecond):
		}
	}
	return func() (int, string) {
		select {
		case code := <-done:
			return code, out.String()
		case <-time.After(20 * time.Second):
			t.Fatal("runProgram did not return")
			return 0, ""
		}
	}
}

func TestRunProgramExitCodes(t *testing.T) {
	tests := []struct {
		name, script string
		want         int
	}{
		{"success", "exit 0", 0},
		{"an exit code", "exit 7", 7},
		{"killed by a signal", "kill -9 $$", 128 + 9},
		{"terminated by a signal", "kill -TERM $$", 128 + 15},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if got := runProgram("/bin/sh", []string{"-c", tc.script}, []string{"PATH=/usr/bin:/bin"}, streams{&out, &errOut}); got != tc.want {
				t.Errorf("code = %d, want %d (%s)", got, tc.want, errOut.String())
			}
		})
	}
	t.Run("a program that does not exist", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if got := runProgram("/no/such/program", nil, nil, streams{&out, &errOut}); got != 1 || !strings.Contains(errOut.String(), "Error:") {
			t.Errorf("code = %d, stderr = %q", got, errOut.String())
		}
	})
}

// SIGTERM that reaches the CLI is passed to the program, which the signal ends: 143.
func TestRunProgramForwardsSIGTERM(t *testing.T) {
	wait := runShell(t, "echo ready; exec sleep 30")
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if code, _ := wait(); code != 128+int(syscall.SIGTERM) {
		t.Errorf("code = %d, want %d", code, 128+int(syscall.SIGTERM))
	}
}

// SIGINT and SIGHUP are passed on too; a program that handles the signal decides the code,
// and sees it once.
func TestRunProgramForwardsOnceAndKeepsTheProgramsCode(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			name := map[syscall.Signal]string{syscall.SIGINT: "INT", syscall.SIGHUP: "HUP"}[sig]
			// The program counts the signals it gets and exits with 40+count after a pause.
			script := `n=0; trap 'n=$((n+1))' ` + name + `; trap 'exit $((40+n))' TERM; echo ready; i=0; while [ $i -lt 400 ]; do sleep 0.05; i=$((i+1)); done; exit 99`
			wait := runShell(t, script)
			if err := syscall.Kill(syscall.Getpid(), sig); err != nil {
				t.Fatal(err)
			}
			time.Sleep(300 * time.Millisecond) // the program has handled it
			if err := syscall.Kill(syscall.Getpid(), syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			if code, out := wait(); code != 41 {
				t.Errorf("code = %d, want 41 (one %s, then TERM)\n%s", code, name, out)
			}
		})
	}
}
