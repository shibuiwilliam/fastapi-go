package main

import (
	"bufio"
	"net"
	"strings"
	"testing"
)

func TestServe(t *testing.T) {
	t.Parallel()
	client, server := net.Pipe()
	go serve(server)
	br := bufio.NewReader(client)
	for range 3 { // keep-alive: several requests on one connection
		if _, err := client.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n")); err != nil {
			t.Fatal(err)
		}
		status, err := br.ReadString('\n')
		if err != nil || !strings.HasPrefix(status, "HTTP/1.1 200") {
			t.Fatalf("status %q, %v", status, err)
		}
		for { // headers
			line, err := br.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if line == "\r\n" {
				break
			}
		}
		body := make([]byte, 19)
		if _, err := br.Read(body); err != nil || string(body) != `{"message":"hello"}` {
			t.Fatalf("body %q, %v", body, err)
		}
	}
	client.Close()
}
