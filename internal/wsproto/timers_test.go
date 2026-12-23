package wsproto

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"testing/synctest"
	"time"
)

func TestCloseWaitsForEchoThenTimesOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := net.Pipe()
		srv := NewConn(a, nil, RoleServer, Options{})
		// The peer reads the close frame but never echoes.
		got := make(chan rawFrame, 1)
		go func() { f, _ := readRawErr(b); got <- f }()
		start := time.Now()
		err := srv.Close(CloseNormal, "bye")
		if !errors.Is(err, ErrCloseTimeout) {
			t.Fatalf("got %v", err)
		}
		if d := time.Since(start); d != 10*time.Second {
			t.Fatalf("waited %v, want 10s", d)
		}
		f := <-got
		if f.op != OpClose || string(f.payload[2:]) != "bye" {
			t.Fatalf("close frame %+v", f)
		}
		b.Close()
		synctest.Wait()
	})
}

func TestCloseReturnsWhenEchoArrives(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := net.Pipe()
		srv := NewConn(a, nil, RoleServer, Options{})
		go func() {
			readRawErr(b)
			time.Sleep(3 * time.Second)
			b.Write(wire(true, 0, OpClose, closePayload(1000, ""), true))
		}()
		start := time.Now()
		if err := srv.Close(CloseNormal, ""); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d != 3*time.Second {
			t.Fatalf("waited %v", d)
		}
		b.Close()
		synctest.Wait()
	})
}

func TestCloseTimeoutOption(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := net.Pipe()
		srv := NewConn(a, nil, RoleServer, Options{CloseTimeout: 2 * time.Second})
		go readRawErr(b)
		start := time.Now()
		if err := srv.Close(CloseNormal, ""); !errors.Is(err, ErrCloseTimeout) {
			t.Fatal(err)
		}
		if d := time.Since(start); d != 2*time.Second {
			t.Fatalf("waited %v", d)
		}
		b.Close()
		synctest.Wait()
	})
}

func TestKeepaliveSendsPingsAndAcceptsPongs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := net.Pipe()
		srv := NewConn(a, nil, RoleServer, Options{PingInterval: 20 * time.Second, PingTimeout: 20 * time.Second})
		start := time.Now()
		for i := 1; i <= 3; i++ {
			f := readRaw(t, b)
			if f.op != OpPing || len(f.payload) != 4 {
				t.Fatalf("ping %d: %+v", i, f)
			}
			if d := time.Since(start); d != time.Duration(i)*20*time.Second {
				t.Fatalf("ping %d at %v", i, d)
			}
			b.Write(wire(true, 0, OpPong, f.payload, true))
		}
		// A pong with an unknown payload is ignored.
		b.Write(wire(true, 0, OpPong, []byte("zzzz"), true))
		synctest.Wait()
		srv.CloseNow()
		b.Close()
		synctest.Wait()
	})
}

func TestKeepaliveTimeoutCloses1011(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := net.Pipe()
		srv := NewConn(a, nil, RoleServer, Options{PingInterval: 20 * time.Second, PingTimeout: 20 * time.Second})
		start := time.Now()
		f := readRaw(t, b)
		if f.op != OpPing {
			t.Fatalf("got %+v", f)
		}
		f = readRaw(t, b) // no pong sent
		if f.op != OpClose || closeCodeOf(f.payload) != 1011 || string(f.payload[2:]) != "keepalive ping timeout" {
			t.Fatalf("got %+v", f)
		}
		if d := time.Since(start); d != 40*time.Second {
			t.Fatalf("timeout at %v", d)
		}
		_, _, err := srv.ReadMessage(context.Background())
		if closeCode(err) != 1011 {
			t.Fatalf("ReadMessage: %v", err)
		}
		b.Close()
		synctest.Wait()
	})
}

func TestKeepaliveWithoutTimeoutNeverCloses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := net.Pipe()
		srv := NewConn(a, nil, RoleServer, Options{PingInterval: time.Second})
		for i := 0; i < 5; i++ {
			if f := readRaw(t, b); f.op != OpPing {
				t.Fatalf("got %+v", f)
			}
		}
		srv.CloseNow()
		b.Close()
		synctest.Wait()
	})
}

func closeCodeOf(p []byte) int { return int(p[0])<<8 | int(p[1]) }

func TestPingContextCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := net.Pipe()
		srv := NewConn(a, nil, RoleServer, Options{})
		go io.Copy(io.Discard, b) // reads the ping, never pongs
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		if err := srv.Ping(ctx, []byte("x")); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v", err)
		}
		// A timed-out Ping does not hurt the connection.
		if err := srv.WriteMessage(context.Background(), MessageText, []byte("still alive")); err != nil {
			t.Fatalf("write after ping timeout: %v", err)
		}
		srv.CloseNow()
		b.Close()
		synctest.Wait()
	})
}

func TestReadMessageContextCancelKeepsConn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, cli := pipePair(t, Options{}, Options{})
		ctx, cancel := context.WithCancel(context.Background())
		errc := make(chan error, 1)
		go func() { _, _, err := srv.ReadMessage(ctx); errc <- err }()
		time.Sleep(time.Second)
		cancel()
		if err := <-errc; !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v", err)
		}
		// Connection is still usable.
		mustWrite(t, cli, MessageText, []byte("after"))
		if _, data := mustRead(t, srv); string(data) != "after" {
			t.Fatalf("got %q", data)
		}
		srv.CloseNow()
		cli.CloseNow()
		synctest.Wait()
	})
}

func TestWriteContextDeadlineMidWriteFailsConn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := net.Pipe()
		srv := NewConn(a, nil, RoleServer, Options{})
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		// Nobody reads b, so the write is stuck on the wire until the deadline.
		err := srv.WriteMessage(ctx, MessageText, []byte("stuck"))
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v", err)
		}
		// A frame that may be partially written makes the stream unusable.
		if err := srv.WriteMessage(context.Background(), MessageText, []byte("x")); !errors.Is(err, ErrClosed) {
			t.Fatalf("after failed write: %v", err)
		}
		_, _, err = srv.ReadMessage(context.Background())
		if closeCode(err) != CloseAbnormal {
			t.Fatalf("read after fail: %v", err)
		}
		b.Close()
		synctest.Wait()
	})
}

// Under read backpressure the reader pauses, so a ping from the peer is not
// answered until the application drains the queue (same as uvicorn).
func TestMaxQueueBackpressureDelaysPong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := net.Pipe()
		srv := NewConn(a, nil, RoleServer, Options{MaxQueue: 1})
		pong := make(chan rawFrame, 1)
		go func() {
			for i := 0; i < 3; i++ {
				b.Write(wire(true, 0, OpText, []byte(fmt.Sprint("m", i)), true))
			}
			b.Write(wire(true, 0, OpPing, []byte("p"), true))
			f, err := readRawErr(b)
			if err == nil {
				pong <- f
			}
		}()
		time.Sleep(time.Hour) // far longer than any ping timeout would be
		synctest.Wait()
		select {
		case <-pong:
			t.Fatal("pong arrived while the reader was blocked on a full queue")
		default:
		}
		for i := 0; i < 3; i++ {
			_, data := mustRead(t, srv)
			if string(data) != fmt.Sprint("m", i) {
				t.Fatalf("order: got %q at %d", data, i)
			}
		}
		synctest.Wait()
		select {
		case f := <-pong:
			if f.op != OpPong || string(f.payload) != "p" {
				t.Fatalf("got %+v", f)
			}
		default:
			t.Fatal("pong missing after the queue was drained")
		}
		srv.CloseNow()
		b.Close()
		synctest.Wait()
	})
}
