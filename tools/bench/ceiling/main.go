// Command ceiling is the calibration server of the load comparison
// (development only): it answers every request with a fixed 19-byte JSON
// response straight from a net.Conn, with no HTTP framework at all. The request
// rate that tools/bench/loadgen reaches against it is the ceiling of the
// measurement setup (load generator, loopback, machine load), so a server that
// reaches about that rate is limited by the setup, not by itself.
//
//	go run ./tools/bench/ceiling -addr 127.0.0.1:39501
package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"net"
	"os"
)

var response = []byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 19\r\n\r\n{\"message\":\"hello\"}")

// serve answers every request on c (bodies are not supported) until it closes.
func serve(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)
	for {
		for {
			line, err := br.ReadSlice('\n')
			if err != nil {
				return
			}
			if len(bytes.TrimRight(line, "\r\n")) == 0 { // end of the headers
				break
			}
		}
		if _, err := c.Write(response); err != nil {
			return
		}
	}
}

func main() {
	addr := flag.String("addr", "127.0.0.1:39501", "listen address")
	flag.Parse()
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ceiling:", err)
		os.Exit(1)
	}
	for {
		c, err := ln.Accept()
		if err != nil {
			fmt.Fprintln(os.Stderr, "ceiling:", err)
			os.Exit(1)
		}
		go serve(c)
	}
}
