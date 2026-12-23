package fastapitest_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// fakeTB records failures instead of failing the real test, so that the error
// paths of the client (which call t.Fatalf) can be tested. Fatalf ends the
// goroutine with runtime.Goexit through the embedded T, so the code under test
// must run inside expectFatal.
type fakeTB struct {
	testing.TB
	mu       sync.Mutex
	msgs     []string
	cleanups []func()
	failed   bool
}

func (f *fakeTB) Helper() {}

func (f *fakeTB) record(msg string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = append(f.msgs, msg)
	f.failed = true
}

func (f *fakeTB) Errorf(format string, args ...any) { f.record(fmt.Sprintf(format, args...)) }
func (f *fakeTB) Error(args ...any)                 { f.record(fmt.Sprint(args...)) }
func (f *fakeTB) Fatalf(format string, args ...any) {
	f.record(fmt.Sprintf(format, args...))
	panic(fatalSignal{})
}
func (f *fakeTB) Fatal(args ...any) {
	f.record(fmt.Sprint(args...))
	panic(fatalSignal{})
}
func (f *fakeTB) FailNow() { panic(fatalSignal{}) }
func (f *fakeTB) Fail()    { f.failed = true }
func (f *fakeTB) Failed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.failed
}
func (f *fakeTB) Cleanup(fn func()) { f.cleanups = append(f.cleanups, fn) }

// runCleanups runs the registered cleanups last-in first-out.
func (f *fakeTB) runCleanups() {
	for i := len(f.cleanups) - 1; i >= 0; i-- {
		f.cleanups[i]()
	}
	f.cleanups = nil
}

func (f *fakeTB) messages() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.msgs, "\n")
}

type fatalSignal struct{}

// expect runs fn with a fake TB and returns what the fake recorded. A Fatalf
// inside fn stops fn (it is a panic here, recovered). Cleanups run afterwards.
func expect(t *testing.T, fn func(ft *fakeTB)) *fakeTB {
	t.Helper()
	ft := &fakeTB{TB: t}
	func() {
		defer func() {
			if v := recover(); v != nil {
				if _, ok := v.(fatalSignal); !ok {
					panic(v)
				}
			}
		}()
		fn(ft)
	}()
	ft.runCleanups()
	return ft
}

// mustFail asserts that fn failed the fake test with a message containing want.
func mustFail(t *testing.T, want string, fn func(ft *fakeTB)) {
	t.Helper()
	ft := expect(t, fn)
	if !ft.Failed() {
		t.Fatalf("the test did not fail, want a failure containing %q", want)
	}
	if !strings.Contains(ft.messages(), want) {
		t.Fatalf("failure message = %q, want it to contain %q", ft.messages(), want)
	}
}
