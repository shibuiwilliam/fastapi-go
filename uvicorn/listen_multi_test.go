package uvicorn

import (
	"context"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

func fakeLookup(addrs ...string) func(context.Context, string) ([]net.IPAddr, error) {
	return func(context.Context, string) ([]net.IPAddr, error) {
		var out []net.IPAddr
		for _, a := range addrs {
			out = append(out, net.IPAddr{IP: net.ParseIP(a)})
		}
		return out, nil
	}
}

func TestResolveHostDedupes(t *testing.T) {
	t.Parallel()
	got, err := resolveHost(fakeLookup("127.0.0.1", "::1", "127.0.0.1"), "x")
	if err != nil || len(got) != 2 {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := resolveHost(fakeLookup(), "x"); err == nil {
		t.Error("no address must be an error")
	}
}

func TestIsIPLiteral(t *testing.T) {
	t.Parallel()
	for host, want := range map[string]bool{
		"127.0.0.1": true, "::1": true, "[::1]": true, "fe80::1%lo0": true, "0.0.0.0": true,
		"localhost": false, "example.internal": false, "1.2.3": false,
	} {
		if got := isIPLiteral(host); got != want {
			t.Errorf("isIPLiteral(%q) = %v", host, got)
		}
	}
}

// A name that resolves to IPv4 and IPv6 loopback is served on both, with one
// port that the first address chose, and both close at shutdown.
func TestOpenListenerNameWithSeveralAddresses(t *testing.T) {
	if !hasIPv6(t) {
		t.Skip("no IPv6 loopback")
	}
	logs := &syncBuf{}
	lg := &logger{w: logs, min: levelInfo}
	env := osListenEnv()
	env.lookupIP = fakeLookup("127.0.0.1", "::1")
	c, _, _, err := Config{Host: "localhost", EphemeralPort: true}.prepare(noEnv())
	if err != nil {
		t.Fatal(err)
	}
	ln, what, err := c.openListener(env, lg)
	if err != nil {
		t.Fatal(err)
	}
	port := what[strings.LastIndex(what, ":")+1:]
	if !strings.HasPrefix(what, "http://localhost:") || port == "0" {
		t.Errorf("what = %q", what)
	}
	if _, ok := ln.(*multiListener); !ok {
		t.Fatalf("want a multiListener, got %T", ln)
	}
	accepted := make(chan string, 2)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				close(accepted)
				return
			}
			accepted <- conn.LocalAddr().String()
			conn.Close()
		}
	}()
	for _, host := range []string{"127.0.0.1", "::1"} {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 2*time.Second)
		if err != nil {
			t.Fatalf("%s: %v", host, err)
		}
		io.Copy(io.Discard, conn) // wait for the server to close it
		conn.Close()
		select {
		case got := <-accepted:
			if !strings.Contains(got, host) {
				t.Errorf("accepted on %s, dialled %s", got, host)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: not accepted", host)
		}
	}
	ln.Close()
	ln.Close() // idempotent
	for _, host := range []string{"127.0.0.1", "::1"} {
		if c, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), time.Second); err == nil {
			c.Close()
			t.Errorf("%s still listens after Close", host)
		}
	}
	if _, ok := <-accepted; ok {
		t.Error("Accept must fail after Close")
	}
}

func TestOpenListenerSkipsAnAddressThatCannotBeBound(t *testing.T) {
	t.Parallel()
	// 2001:db8::/32 is the documentation prefix: no host has it.
	logs := &syncBuf{}
	lg := &logger{w: logs, min: levelInfo}
	env := osListenEnv()
	env.lookupIP = fakeLookup("127.0.0.1", "2001:db8::1")
	c, _, _, _ := Config{Host: "somename", EphemeralPort: true}.prepare(noEnv())
	ln, _, err := c.openListener(env, lg)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if _, ok := ln.(*net.TCPListener); !ok {
		t.Errorf("one address is left, want a plain listener, got %T", ln)
	}
	if !strings.Contains(logs.String(), "WARNING:  Could not listen on [2001:db8::1]") {
		t.Errorf("log:\n%s", logs.String())
	}
}

func TestOpenListenerFailsWhenAnAddressIsInUse(t *testing.T) {
	if !hasIPv6(t) {
		t.Skip("no IPv6 loopback")
	}
	t.Parallel()
	// Hold the port on ::1 only: binding 127.0.0.1 works, ::1 does not, and
	// the 127.0.0.1 listener that was already open must be closed again.
	busy, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	env := osListenEnv()
	env.lookupIP = fakeLookup("127.0.0.1", "::1")
	c, _, _, _ := Config{Host: "somename", Port: port}.prepare(noEnv())
	if ln, _, err := c.openListener(env, &logger{w: io.Discard}); err == nil {
		ln.Close()
		t.Fatal("a port in use must be an error")
	}
	if conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Second); err == nil {
		conn.Close()
		t.Error("the listener that had been opened was not closed")
	}
}

// End to end with the real resolver: whatever "localhost" resolves to is
// reachable on the port that is logged, and everything is released after.
func TestRunLocalhostServesEveryResolvedAddress(t *testing.T) {
	addrs, err := net.DefaultResolver.LookupIPAddr(context.Background(), "localhost")
	if err != nil || len(addrs) == 0 {
		t.Skip("localhost does not resolve")
	}
	r, what := startServe(t, Config{Host: "localhost", EphemeralPort: true})
	_, port, err := net.SplitHostPort(strings.TrimPrefix(what, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, a := range addrs {
		if seen[a.String()] {
			continue
		}
		seen[a.String()] = true
		if code, body := get(t, "http://"+net.JoinHostPort(a.String(), port)+"/"); code != 200 || body != "hello" {
			t.Errorf("%s: %d %q", a, code, body)
		}
	}
	r.stop()
}

func TestMultiListenerKeepsAcceptingAfterATimeoutError(t *testing.T) {
	t.Parallel()
	a, b := mustListen(t), mustListen(t)
	m := newMultiListener([]net.Listener{a, b})
	defer m.Close()
	a.(*net.TCPListener).SetDeadline(time.Now().Add(-time.Second)) // Accept times out
	if _, err := m.Accept(); err == nil {
		t.Fatal("want the timeout error")
	} else if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
		t.Fatalf("err = %v", err)
	}
	a.(*net.TCPListener).SetDeadline(time.Time{})
	go func() {
		if c, err := net.Dial("tcp", a.Addr().String()); err == nil {
			c.Close()
		}
	}()
	for i := 0; ; i++ {
		c, err := m.Accept()
		if err == nil {
			c.Close()
			break
		}
		// More timeouts may have been queued before the deadline was lifted.
		if ne, ok := err.(net.Error); !ok || !ne.Timeout() || i > 100 {
			t.Fatalf("the listener must survive a timeout: %v", err)
		}
	}
}
