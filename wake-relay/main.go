// Command birdcam-wake-relay lets the camera's Wi-Fi chip reach the birdcam Worker.
//
// While the camera sleeps, its Wi-Fi chip holds a WebSocket and powers the camera on when told to.
// The chip has only 256 bytes for the server's handshake reply, and Cloudflare sends about 600, so it
// cannot connect directly. This relay answers the chip with a short reply and passes everything else
// through to the Worker over TLS. The Worker checks the chip's login; the relay knows no secrets.
//
// It faces the internet, so it accepts one path only, connects to one fixed host only, and limits
// connections, sizes and time.
package main

import (
	"bufio"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"sync"
	"time"
)

const (
	maxConns      = 32
	maxConnsPerIP = 8
	perMinute     = 30 // new connections in all: keeps a flood inside the Worker's free daily requests
	perMinuteIP   = 12 // the chip retries every 10 s or so
	maxRequest    = 2 << 10
	setupTimeout  = 15 * time.Second
	writeTimeout  = 10 * time.Second
	maxToWorker   = 1 << 20 // per connection each minute; the chip sends about 1 KB
)

var (
	chipPath = regexp.MustCompile(`^/v1/chip/[A-Za-z0-9_-]{1,32}$`)
	wsKey    = regexp.MustCompile(`^[A-Za-z0-9+/]{22}==$`)
	wsAccept = regexp.MustCompile(`^[A-Za-z0-9+/]{27}=$`)
)

type relay struct {
	host string // the Worker
	dial func() (net.Conn, error)
	idle time.Duration // the chip sends a keep-alive every 13 to 30 s

	mu     sync.Mutex
	open   map[string]int
	total  int
	recent map[string]int // new connections this minute, by address; "" counts all
	minute int64
}

func newRelay(host string) *relay {
	d := &tls.Dialer{NetDialer: &net.Dialer{Timeout: setupTimeout},
		Config: &tls.Config{ServerName: host, NextProtos: []string{"http/1.1"}}}
	return &relay{host: host, idle: 90 * time.Second, open: map[string]int{}, recent: map[string]int{},
		dial: func() (net.Conn, error) { return d.Dial("tcp", net.JoinHostPort(host, "443")) }}
}

func (r *relay) admit(ip string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if m := now.Unix() / 60; m != r.minute {
		r.minute, r.recent = m, map[string]int{}
	}
	// A refused address does not use up the shared allowance.
	if r.total >= maxConns || r.open[ip] >= maxConnsPerIP || r.recent[ip] >= perMinuteIP || r.recent[""] >= perMinute {
		return false
	}
	r.total++
	r.open[ip]++
	r.recent[ip]++
	r.recent[""]++
	return true
}

func (r *relay) release(ip string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.total--
	if r.open[ip]--; r.open[ip] == 0 {
		delete(r.open, ip)
	}
}

func (r *relay) serve(ln net.Listener) error {
	for {
		c, err := ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return err
		}
		if err != nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		ip, _, _ := net.SplitHostPort(c.RemoteAddr().String())
		if !r.admit(ip, time.Now()) {
			c.Close()
			continue
		}
		go func() {
			defer r.release(ip)
			defer c.Close()
			start := time.Now()
			if up, err := r.handle(c); up {
				log.Printf("%s: chip link ended after %s: %v", ip, time.Since(start).Round(time.Second), err)
			}
		}()
	}
}

// handle runs one connection. up reports whether it got as far as the Worker accepting it.
func (r *relay) handle(c net.Conn) (up bool, err error) {
	c.SetDeadline(time.Now().Add(setupTimeout))
	lim := &io.LimitedReader{R: c, N: maxRequest}
	cr := bufio.NewReader(lim)
	req, err := http.ReadRequest(cr)
	if err != nil {
		return false, err
	}
	key := req.Header.Get("Sec-WebSocket-Key")
	if req.Method != http.MethodGet || !chipPath.MatchString(req.RequestURI) || !wsKey.MatchString(key) {
		io.WriteString(c, "HTTP/1.1 404 Not Found\r\nConnection: close\r\nContent-Length: 0\r\n\r\n")
		return false, errors.New("not a chip")
	}

	w, err := r.dial()
	if err != nil {
		log.Printf("worker: %v", err)
		return false, err
	}
	defer w.Close()
	w.SetDeadline(time.Now().Add(setupTimeout))
	fmt.Fprintf(w, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n",
		req.RequestURI, r.host, key)
	wr := bufio.NewReader(w)
	resp, err := http.ReadResponse(wr, &http.Request{Method: http.MethodGet})
	if err != nil {
		return false, err
	}
	accept := resp.Header.Get("Sec-WebSocket-Accept")
	if resp.StatusCode != http.StatusSwitchingProtocols || !wsAccept.MatchString(accept) {
		io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\nContent-Length: 0\r\n\r\n")
		return false, fmt.Errorf("worker answered %d", resp.StatusCode)
	}
	// 129 bytes. The chip hangs up if this passes 255.
	if _, err := io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "+accept+"\r\n\r\n"); err != nil {
		return false, err
	}
	c.SetDeadline(time.Time{})
	w.SetDeadline(time.Time{})

	done := make(chan error, 2)
	go func() { done <- r.fromChip(w, c, cr, lim) }()
	go func() { done <- fromWorker(c, w, wr) }()
	err = <-done
	c.Close()
	w.Close()
	<-done
	return true, err
}

// fromChip ends the connection when the chip goes quiet: a camera that lost its network is not
// wakeable, and the Worker should know.
func (r *relay) fromChip(w, c net.Conn, cr *bufio.Reader, lim *io.LimitedReader) error {
	buf := make([]byte, 2048)
	var minute int64
	for {
		if m := time.Now().Unix() / 60; m != minute {
			minute, lim.N = m, maxToWorker
		}
		c.SetReadDeadline(time.Now().Add(r.idle))
		n, err := cr.Read(buf)
		if n > 0 {
			w.SetWriteDeadline(time.Now().Add(writeTimeout))
			if _, err := w.Write(buf[:n]); err != nil {
				return fmt.Errorf("to worker: %w", err)
			}
		}
		if err != nil {
			return fmt.Errorf("from chip: %w", err)
		}
	}
}

func fromWorker(c, w net.Conn, wr *bufio.Reader) error {
	buf := make([]byte, 2048)
	for {
		n, err := wr.Read(buf)
		if n > 0 {
			c.SetWriteDeadline(time.Now().Add(writeTimeout))
			if _, err := c.Write(buf[:n]); err != nil {
				return fmt.Errorf("to chip: %w", err)
			}
		}
		if err != nil {
			return fmt.Errorf("from worker: %w", err)
		}
	}
}

func main() {
	listen := flag.String("listen", ":9999", "address the chip connects to")
	host := flag.String("worker", os.Getenv("WORKER_HOST"), "the Worker's hostname")
	flag.Parse()
	log.SetFlags(0) // journald adds the time
	if *host == "" {
		log.Fatal("set -worker or WORKER_HOST")
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("relaying %s to %s", *listen, *host)
	log.Fatal(newRelay(*host).serve(ln))
}
