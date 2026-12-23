package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

const accept = "s3pPLMBiTxaQ9kYGzzhZRbK+xOo="

// start runs a relay whose worker answers with status and then echoes in upper case.
func start(t *testing.T, status int, idle time.Duration) (addr string, seen chan string) {
	t.Helper()
	lis := func() net.Listener {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	worker, front := lis(), lis()
	seen = make(chan string, 100)
	go func() {
		for {
			c, err := worker.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				req, err := http.ReadRequest(r)
				if err != nil {
					return
				}
				seen <- req.Host + req.RequestURI
				fmt.Fprintf(c, "HTTP/1.1 %d X\r\nReport-To: %s\r\nSec-WebSocket-Accept: %s\r\n\r\nhello", status, strings.Repeat("x", 500), accept)
				b := make([]byte, 100)
				for {
					n, err := r.Read(b)
					if err != nil {
						seen <- "closed"
						return
					}
					c.Write([]byte(strings.ToUpper(string(b[:n]))))
				}
			}()
		}
	}()
	r := newRelay("worker.example")
	r.idle = idle
	r.dial = func() (net.Conn, error) { return net.Dial("tcp", worker.Addr().String()) }
	go r.serve(front)
	return front.Addr().String(), seen
}

func ask(t *testing.T, addr, line, extra string) (net.Conn, string) {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(3 * time.Second))
	fmt.Fprintf(c, "%s HTTP/1.1\r\nUpgrade: websocket\r\nHost: x\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n%s\r\n", line, extra)
	b := make([]byte, 0, 2048)
	for !strings.Contains(string(b), "\r\n\r\n") {
		p := make([]byte, 1)
		if _, err := c.Read(p); err != nil {
			break
		}
		b = append(b, p...)
	}
	return c, string(b)
}

func TestRelaysWithAShortReply(t *testing.T) {
	addr, seen := start(t, 101, time.Minute)
	c, reply := ask(t, addr, "GET /v1/chip/cam-1", "")
	if !strings.HasPrefix(reply, "HTTP/1.1 101 Switching Protocols\r\n") || !strings.Contains(reply, "Accept: "+accept+"\r\n") || len(reply) > 255 {
		t.Fatalf("%d bytes: %q", len(reply), reply)
	}
	if got := <-seen; got != "worker.example/v1/chip/cam-1" {
		t.Errorf("worker saw %q", got)
	}
	io.WriteString(c, "ping")
	b := make([]byte, 9)
	if _, err := io.ReadFull(c, b); err != nil || string(b) != "helloPING" {
		t.Errorf("%q %v", b, err)
	}
	c.Close()
	if got := <-seen; got != "closed" {
		t.Errorf("worker side stayed open: %q", got)
	}
}

func TestDropsAQuietChip(t *testing.T) {
	addr, seen := start(t, 101, 200*time.Millisecond)
	ask(t, addr, "GET /v1/chip/cam", "")
	<-seen
	select {
	case <-seen:
	case <-time.After(2 * time.Second):
		t.Error("still open")
	}
}

func TestRefusesEverythingElse(t *testing.T) {
	addr, seen := start(t, 101, time.Minute)
	for _, c := range [][2]string{{"GET /", ""}, {"GET /v1/link", ""}, {"POST /v1/chip/cam", ""}, {"GET /v1/chip/../link", ""},
		{"GET /v1/chip/a%2fb", ""}, {"GET /v1/chip/cam?x=1", ""}, {"GET http://evil/v1/chip/cam", ""},
		{"GET /v1/chip/cam", "X: " + strings.Repeat("x", 3000) + "\r\n"}} {
		if _, reply := ask(t, addr, c[0], c[1]); strings.Contains(reply, "101") {
			t.Errorf("%s: %q", c[0], reply)
		}
	}
	if len(seen) != 0 {
		t.Errorf("reached the worker: %q", <-seen)
	}
	addr, _ = start(t, 404, time.Minute)
	if _, reply := ask(t, addr, "GET /v1/chip/cam", ""); !strings.HasPrefix(reply, "HTTP/1.1 502") {
		t.Errorf("worker said no: %q", reply)
	}
}

func TestLimits(t *testing.T) {
	r, now := newRelay("x"), time.Unix(600, 0)
	n := 0
	for i := 0; i < 50; i++ {
		if r.admit("a", now) {
			n++
		}
	}
	if n != maxConnsPerIP {
		t.Errorf("open per address: %d", n)
	}
	for ; n > 0; n-- {
		r.release("a")
	}
	for i := 0; i < 50; i++ {
		if r.admit("a", now) {
			n++
			r.release("a")
		}
	}
	if n+maxConnsPerIP != perMinuteIP {
		t.Errorf("per minute and address: %d", n+maxConnsPerIP)
	}
	if !r.admit("chip", now) {
		t.Error("one busy address locked out another")
	}
	for i := 0; i < 100; i++ {
		r.admit(fmt.Sprint(i), now)
	}
	if r.recent[""] != perMinute || r.total > maxConns {
		t.Errorf("in all: %d this minute, %d open", r.recent[""], r.total)
	}
	if !r.admit("later", now.Add(time.Minute)) {
		t.Error("the limit never resets")
	}
}
