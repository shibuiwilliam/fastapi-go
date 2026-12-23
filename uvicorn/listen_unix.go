//go:build unix

package uvicorn

import (
	"fmt"
	"net"
	"os"
	"syscall"
)

// setBacklog calls listen(2) again on the listening socket of ln. Go's
// net.Listen always uses the system maximum (somaxconn); a second listen() on
// a listening socket only changes the backlog, which is how --backlog is
// honoured with the standard library alone. The kernel caps n at its own
// limit, as it does for Python.
func setBacklog(ln net.Listener, n int) error {
	sc, ok := ln.(syscall.Conn)
	if !ok || n <= 0 {
		return nil
	}
	rc, err := sc.SyscallConn()
	if err != nil {
		return err
	}
	var serr error
	if err := rc.Control(func(fd uintptr) { serr = syscall.Listen(int(fd), clampBacklog(n)) }); err != nil {
		return err
	}
	if serr != nil {
		return os.NewSyscallError("listen", serr)
	}
	return nil
}

// listenUnixSocket binds the Unix domain socket path (uvicorn: --uds), the way
// uvicorn does through asyncio: a stale socket file is replaced (a file that
// is not a socket is not, and the bind fails), and the file gets mode 0666, or
// the mode that an existing file had. Closing the listener removes the file.
func listenUnixSocket(path string) (net.Listener, error) {
	mode := os.FileMode(0o666)
	// Lstat: a symbolic link is never followed, neither for its mode nor to
	// remove what it points to. It is not a socket, so the bind below fails.
	if st, err := os.Lstat(path); err == nil {
		mode = st.Mode() & (os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky)
		if st.Mode()&os.ModeSocket != 0 {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	// os.Chmod follows symbolic links: make sure that the path is still the
	// socket just bound and was not replaced by a link in the meantime.
	if st, err := os.Lstat(path); err != nil || st.Mode()&os.ModeSocket == 0 {
		ln.Close()
		if err == nil {
			err = fmt.Errorf("uvicorn: %s is not the socket that was just bound", path)
		}
		return nil, err
	}
	if err := os.Chmod(path, mode); err != nil {
		ln.Close() // removes the file
		return nil, err
	}
	return ln, nil
}

// adoptFD turns the inherited descriptor fd into a listener (uvicorn: --fd,
// socket.fromfd). The socket is duplicated, so the listener owns its own
// descriptor, and fd is closed afterwards when closeOriginal is set: the
// server owns what it is given, and the socket is released when the listener
// closes. Descriptors 0 to 2 are left open (supervisord hands the socket over
// as stdin, and a closed descriptor 0 would be reused by the next file that is
// opened). backlog > 0 calls listen(backlog), as asyncio does for a socket that
// it is given; this also makes a socket that was only bound work.
func adoptFD(fd, backlog int, closeOriginal bool) (net.Listener, error) {
	syscall.ForkLock.RLock()
	nfd, err := syscall.Dup(fd)
	if err == nil {
		syscall.CloseOnExec(nfd)
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, fmt.Errorf("uvicorn: file descriptor %d: %w", fd, os.NewSyscallError("dup", err))
	}
	f := os.NewFile(uintptr(nfd), "uvicorn-listener")
	ln, err := net.FileListener(f) // dups again
	f.Close()
	if closeOriginal {
		syscall.Close(fd)
	}
	if err != nil {
		return nil, fmt.Errorf("uvicorn: file descriptor %d is not a usable socket: %w", fd, err)
	}
	if backlog > 0 {
		if err := setBacklog(ln, backlog); err != nil {
			ln.Close()
			return nil, fmt.Errorf("uvicorn: file descriptor %d: %w", fd, err)
		}
	}
	return ln, nil
}
