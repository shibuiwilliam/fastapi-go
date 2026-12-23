package uvicorn

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
)

// Listener creation (uvicorn: Config.bind_socket and the listener cases of
// Server._serve). The order is the one uvicorn uses: an inherited file
// descriptor wins over a Unix domain socket, which wins over host and port.
// Config.SystemdActivation (a Go addition, exclusive with FD and UDS) comes
// before host and port, and Config.Listener, when set, before everything.

// maxListenFDs bounds LISTEN_FDS. systemd itself has no practical limit; the
// bound keeps arithmetic on a hostile environment safe.
const maxListenFDs = 4096

// systemdFirstFD is SD_LISTEN_FDS_START: the first descriptor that systemd
// passes.
const systemdFirstFD = 3

// listenEnv is what socket activation reads from the process: the environment,
// the process id, and the number of the first inherited descriptor. Tests
// replace it.
type listenEnv struct {
	lookup  func(string) (string, bool)
	unset   func(string)
	pid     int
	firstFD int
	// lookupIP resolves a host name; nil is net.DefaultResolver. Tests replace it.
	lookupIP func(ctx context.Context, host string) ([]net.IPAddr, error)
}

func osListenEnv() *listenEnv {
	return &listenEnv{
		lookup:  os.LookupEnv,
		unset:   func(k string) { _ = os.Unsetenv(k) },
		pid:     os.Getpid(),
		firstFD: systemdFirstFD,
	}
}

// parseListenFDs reads the systemd socket activation protocol
// (sd_listen_fds(3)): LISTEN_PID must be the id of this process, LISTEN_FDS is
// the number of descriptors that start at 3 and LISTEN_FDNAMES, when present
// and not empty, names them, separated by ":". It returns the count and the
// names (nil when there are none). It never touches the process.
func parseListenFDs(lookup func(string) (string, bool), pid int) (n int, names []string, err error) {
	pidStr, ok := lookup("LISTEN_PID")
	if !ok || strings.TrimSpace(pidStr) == "" {
		return 0, nil, errors.New("uvicorn: LISTEN_PID is not set: not started by systemd socket activation")
	}
	want, perr := strconv.Atoi(strings.TrimSpace(pidStr))
	if perr != nil {
		return 0, nil, fmt.Errorf("uvicorn: invalid LISTEN_PID %q", pidStr)
	}
	if want != pid {
		return 0, nil, fmt.Errorf("uvicorn: LISTEN_PID %d is not for this process (%d)", want, pid)
	}
	fdsStr, ok := lookup("LISTEN_FDS")
	if !ok {
		return 0, nil, errors.New("uvicorn: LISTEN_FDS is not set: not started by systemd socket activation")
	}
	n, perr = strconv.Atoi(strings.TrimSpace(fdsStr))
	if perr != nil || n < 0 || n > maxListenFDs {
		return 0, nil, fmt.Errorf("uvicorn: invalid LISTEN_FDS %q", fdsStr)
	}
	if n == 0 {
		return 0, nil, errors.New("uvicorn: systemd passed no sockets (LISTEN_FDS=0)")
	}
	if v, ok := lookup("LISTEN_FDNAMES"); ok && v != "" {
		names = strings.Split(v, ":")
		if len(names) != n {
			return 0, nil, fmt.Errorf("uvicorn: LISTEN_FDNAMES has %d names for the %d sockets of LISTEN_FDS", len(names), n)
		}
	}
	return n, names, nil
}

// openListener creates the listener that c asks for and describes it for the
// "Uvicorn running on ..." line. c is resolved (see Config.prepare). Problems
// that do not stop the server are logged on lg. A host name that resolves to
// several addresses gives one listener that serves all of them.
func (c Config) openListener(env *listenEnv, lg *logger) (net.Listener, string, error) {
	lns, what, err := c.openListeners(env, lg)
	if err != nil {
		return nil, "", err
	}
	if len(lns) == 1 {
		return lns[0], what, nil
	}
	return newMultiListener(lns), what, nil
}

// openListeners is openListener that returns the listeners one by one (more than
// one only for a host name with several addresses), none of them accepting yet:
// the supervisor hands them to its workers and never accepts itself.
func (c Config) openListeners(env *listenEnv, lg *logger) ([]net.Listener, string, error) {
	var (
		ln    net.Listener
		what  string
		err   error
		fixed bool // the backlog of ln is set already, or must be left alone
	)
	switch {
	case c.FD != nil:
		// Like asyncio's create_server(sock=), listen(backlog) is called on the
		// socket, so a socket that is only bound works too.
		ln, err = adoptFD(*c.FD, c.Backlog, *c.FD > 2)
		if err != nil {
			return nil, "", err
		}
		what, fixed = "socket "+pySockName(ln.Addr()), true
	case c.UDS != "":
		ln, err = listenUnixSocket(c.UDS)
		if err != nil {
			return nil, "", err
		}
		what = "unix socket " + c.UDS
	case c.SystemdActivation:
		ln, err = adoptSystemd(env)
		if err != nil {
			return nil, "", err
		}
		what, fixed = describeAddr(ln.Addr()), true // the .socket unit sets Backlog=
	case !isIPLiteral(c.Host):
		// A name: every address it resolves to (asyncio's create_server).
		lns, port, err := listenHostAll(c, env, lg)
		if err != nil {
			return nil, "", err
		}
		return lns, "http://" + net.JoinHostPort(c.Host, strconv.Itoa(port)), nil // backlogs are set
	default:
		network, addr := listenNetwork(c.Host, c.Port)
		ln, err = net.Listen(network, addr)
		if err != nil {
			return nil, "", err
		}
		what = "http://" + net.JoinHostPort(strings.Trim(c.Host, "[]"), strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))
	}
	if !fixed {
		if err := setBacklog(ln, c.Backlog); err != nil {
			// Go has already called listen() with the system's limit.
			lg.warnf("Could not set the listen backlog to %d: %v", c.Backlog, err)
		}
	}
	return []net.Listener{ln}, what, nil
}

// adoptSystemd takes the one socket that systemd passed (see parseListenFDs).
func adoptSystemd(env *listenEnv) (net.Listener, error) {
	n, _, err := parseListenFDs(env.lookup, env.pid)
	// sd_listen_fds(unset_environment=1): child processes must not think that
	// the sockets are theirs. As in sd_listen_fds this happens on every path,
	// including a LISTEN_PID that is not ours.
	for _, k := range []string{"LISTEN_PID", "LISTEN_FDS", "LISTEN_FDNAMES"} {
		env.unset(k)
	}
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, fmt.Errorf("uvicorn: systemd passed %d sockets, exactly one is supported", n)
	}
	return adoptFD(env.firstFD, 0, true)
}

// listenNetwork returns the network and address for net.Listen for host and
// port, with uvicorn's choice of address family: a host with a ":" is IPv6 (the
// wildcard "::" is dual-stack where the OS makes AF_INET6 sockets so), an IPv4
// literal is IPv4 only (Go's "tcp" would make 0.0.0.0 dual-stack), and a name
// is resolved by Go. Square brackets around an IPv6 host are accepted.
func listenNetwork(host string, port int) (network, addr string) {
	host = strings.Trim(host, "[]")
	network = "tcp"
	if ip := net.ParseIP(host); ip != nil && !strings.Contains(host, ":") {
		network = "tcp4"
	}
	return network, net.JoinHostPort(host, strconv.Itoa(port))
}

// describeAddr is the part of "Uvicorn running on ..." for a listener that the
// caller (Config.Listener, systemd) created.
func describeAddr(addr net.Addr) string {
	switch a := addr.(type) {
	case *net.TCPAddr:
		host := "0.0.0.0"
		if a.IP != nil {
			host = a.IP.String()
		}
		return "http://" + net.JoinHostPort(host, strconv.Itoa(a.Port))
	case *net.UnixAddr:
		return "unix socket " + a.Name
	}
	return addr.Network() + " " + addr.String()
}

// pySockName formats a socket address like Python's socket.getsockname(), which
// is what uvicorn logs for --fd: ('127.0.0.1', 8000), ('::1', 8000, 0, 0) or a
// path.
func pySockName(addr net.Addr) string {
	switch a := addr.(type) {
	case *net.TCPAddr:
		ip := "0.0.0.0"
		if a.IP != nil {
			ip = a.IP.String()
		}
		if strings.Contains(ip, ":") {
			return fmt.Sprintf("('%s', %d, 0, 0)", ip, a.Port)
		}
		return fmt.Sprintf("('%s', %d)", ip, a.Port)
	case *net.UnixAddr:
		return a.Name
	}
	return addr.String()
}

// clampBacklog fits n into what listen(2) takes.
func clampBacklog(n int) int {
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	return n
}
