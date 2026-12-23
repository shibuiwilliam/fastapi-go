package wsproto

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"testing"
)

func BenchmarkDecodeText(b *testing.B) {
	frame := wire(true, 0, OpText, bytes.Repeat([]byte("hello, world "), 40), true)
	var stream bytes.Buffer
	for i := 0; i < 1000; i++ {
		stream.Write(frame)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(frame)))
	for b.Loop() {
		d := newFrameDecoder(bufio.NewReader(bytes.NewReader(stream.Bytes())), true, -1, 0)
		for {
			if _, err := d.next(); err != nil {
				break
			}
		}
	}
}

func BenchmarkMaskBytes(b *testing.B) {
	p := make([]byte, 4096)
	b.SetBytes(int64(len(p)))
	for b.Loop() {
		maskBytes(testKey, 0, p)
	}
}

func BenchmarkWriteMessage(b *testing.B) {
	a, c := net.Pipe()
	go io.Copy(io.Discard, c)
	conn := NewConn(a, nil, RoleServer, Options{})
	defer conn.CloseNow()
	msg := bytes.Repeat([]byte("x"), 512)
	b.ReportAllocs()
	b.SetBytes(int64(len(msg)))
	for b.Loop() {
		if err := conn.WriteMessage(context.Background(), MessageText, msg); err != nil {
			b.Fatal(err)
		}
	}
}
