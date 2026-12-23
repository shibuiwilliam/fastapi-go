package uvicorn

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// A host name can resolve to several addresses ("localhost" is 127.0.0.1 and
// ::1). asyncio's create_server(host=name) listens on every one of them, so
// uvicorn does, and so does openListener: one listener per address, served as
// one net.Listener.

// lookupTimeout bounds the resolution of Config.Host.
const lookupTimeout = 10 * time.Second

// resolveHost resolves a host name to its distinct addresses, in the order the
// resolver returns them.
func resolveHost(lookup func(ctx context.Context, host string) ([]net.IPAddr, error), host string) ([]net.IPAddr, error) {
	if lookup == nil {
		lookup = net.DefaultResolver.LookupIPAddr
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
	defer cancel()
	addrs, err := lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(addrs))
	out := addrs[:0:0]
	for _, a := range addrs {
		if k := ipAddrString(a); !seen[k] {
			seen[k] = true
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	return out, nil
}

// ipAddrString is a.String() (a method of *net.IPAddr) for a value.
func ipAddrString(a net.IPAddr) string { return a.String() }

// listenHost listens on every address of host (a name, not an IP literal). The
// port is the same for all of them; with port 0 the first address picks it and
// the others use it. An address of a family that this machine does not have
// (IPv6 where it is disabled) is skipped with a warning as long as another one
// works; any other failure, such as a port in use, fails the whole call and
// closes what was opened (asyncio raises as well). The backlog is applied to
// each listener. The returned port is the one that is bound.
func listenHost(c Config, env *listenEnv, lg *logger) (net.Listener, int, error) {
	lns, port, err := listenHostAll(c, env, lg)
	if err != nil {
		return nil, 0, err
	}
	if len(lns) == 1 {
		return lns[0], port, nil
	}
	return newMultiListener(lns), port, nil
}

// listenHostAll is listenHost that returns the listeners separately, none of them
// accepting.
func listenHostAll(c Config, env *listenEnv, lg *logger) ([]net.Listener, int, error) {
	addrs, err := resolveHost(env.lookupIP, c.Host)
	if err != nil {
		return nil, 0, err
	}
	var (
		lns  []net.Listener
		port = c.Port
	)
	closeAll := func() {
		for _, l := range lns {
			l.Close()
		}
	}
	for _, a := range addrs {
		network := "tcp6"
		if a.IP.To4() != nil {
			network = "tcp4"
		}
		ln, err := net.Listen(network, net.JoinHostPort(ipAddrString(a), strconv.Itoa(port)))
		if err != nil {
			if network == "tcp6" && len(addrs) > 1 && (errors.Is(err, syscall.EAFNOSUPPORT) || errors.Is(err, syscall.EADDRNOTAVAIL)) {
				lg.warnf("Could not listen on [%s]:%d: %v", ipAddrString(a), port, err)
				continue
			}
			closeAll()
			return nil, 0, err
		}
		if err := setBacklog(ln, c.Backlog); err != nil {
			lg.warnf("Could not set the listen backlog to %d: %v", c.Backlog, err)
		}
		lns = append(lns, ln)
		port = ln.Addr().(*net.TCPAddr).Port
	}
	if len(lns) == 0 {
		return nil, 0, fmt.Errorf("uvicorn: cannot listen on any address of %q", c.Host)
	}
	return lns, port, nil
}

// multiListener serves the connections of several listeners as one. Every
// listener has an accept goroutine that ends when Close is called or its
// listener fails for good.
type multiListener struct {
	lns   []net.Listener
	conns chan acceptResult
	done  chan struct{}
	once  sync.Once
	wg    sync.WaitGroup
}

type acceptResult struct {
	conn net.Conn
	err  error
}

func newMultiListener(lns []net.Listener) *multiListener {
	m := &multiListener{lns: lns, conns: make(chan acceptResult), done: make(chan struct{})}
	for _, ln := range lns {
		m.wg.Go(func() { m.acceptLoop(ln) })
	}
	return m
}

func (m *multiListener) acceptLoop(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-m.done:
				return
			default:
			}
			select {
			case m.conns <- acceptResult{err: err}:
			case <-m.done:
				return
			}
			// http.Server.Serve retries a timeout error and gives up on any other.
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			return
		}
		select {
		case m.conns <- acceptResult{conn: conn}:
		case <-m.done:
			conn.Close()
			return
		}
	}
}

// Accept implements net.Listener.
func (m *multiListener) Accept() (net.Conn, error) {
	select {
	case r := <-m.conns:
		return r.conn, r.err
	case <-m.done:
		return nil, net.ErrClosed
	}
}

// Close implements net.Listener. It closes every listener and waits for the
// accept goroutines.
func (m *multiListener) Close() error {
	var err error
	m.once.Do(func() {
		close(m.done)
		for _, ln := range m.lns {
			err = errors.Join(err, ln.Close())
		}
		m.wg.Wait()
	})
	return err
}

// Addr implements net.Listener with the address of the first listener.
func (m *multiListener) Addr() net.Addr { return m.lns[0].Addr() }

// isIPLiteral reports whether host (brackets and zone allowed) is an address
// rather than a name.
func isIPLiteral(host string) bool {
	host = strings.Trim(host, "[]")
	if i := strings.IndexByte(host, '%'); i >= 0 {
		host = host[:i]
	}
	return net.ParseIP(host) != nil
}
