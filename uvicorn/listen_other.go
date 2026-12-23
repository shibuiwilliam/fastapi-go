//go:build !unix

package uvicorn

import (
	"errors"
	"net"
	"runtime"
)

// Unix domain sockets and inherited descriptors are not supported where uvicorn
// does not support them either (its "pragma: py-win32" branches). The listen
// backlog cannot be changed after net.Listen.

func errUnsupportedListener(what string) error {
	return errors.New("uvicorn: " + what + " is not supported on " + runtime.GOOS)
}

func setBacklog(net.Listener, int) error { return nil }

func listenUnixSocket(string) (net.Listener, error) {
	return nil, errUnsupportedListener("--uds")
}

func adoptFD(int, int, bool) (net.Listener, error) {
	return nil, errUnsupportedListener("--fd and systemd socket activation")
}
