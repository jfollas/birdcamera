// Package ws is a tiny WebSocket client (RFC 6455): just what the cloud link needs — a client
// handshake, masked text frames out, and reads that answer pings and follow continuations. No
// dependencies, so the agent stays a single static binary.
package ws

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	opContinuation = 0x0
	opText         = 0x1
	opBinary       = 0x2
	opClose        = 0x8
	opPing         = 0x9
	opPong         = 0xA

	maxFrame     = 1 << 20 // 1 MiB; link messages are tiny, this only caps a hostile peer
	wsGUID       = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	writeTimeout = 10 * time.Second
)

// Conn is one WebSocket connection. Writes are serialised; Read is meant for a single reader.
type Conn struct {
	nc  net.Conn
	br  *bufio.Reader
	wmu sync.Mutex

	// ReplyBytes is the size of the server's handshake reply.
	ReplyBytes int
}

type countReader struct {
	r io.Reader
	n int
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

// Dial opens ws:// or wss:// and completes the handshake. tlsConf is used for wss (nil = default
// verification); headers are added to the upgrade request (e.g. Authorization).
func Dial(rawurl string, headers map[string]string, tlsConf *tls.Config, timeout time.Duration) (*Conn, error) {
	u, err := url.Parse(rawurl)
	if err != nil {
		return nil, err
	}
	d := net.Dialer{Timeout: timeout}
	var nc net.Conn
	switch u.Scheme {
	case "ws":
		nc, err = d.Dial("tcp", hostPort(u, "80"))
	case "wss":
		cfg := tlsConf.Clone()
		if cfg == nil {
			cfg = &tls.Config{}
		}
		if cfg.ServerName == "" {
			cfg.ServerName = u.Hostname()
		}
		nc, err = tls.DialWithDialer(&d, "tcp", hostPort(u, "443"), cfg)
	default:
		return nil, fmt.Errorf("ws: unsupported scheme %q", u.Scheme)
	}
	if err != nil {
		return nil, err
	}
	cr := &countReader{r: nc}
	c := &Conn{nc: nc, br: bufio.NewReader(cr)}
	if err := c.handshake(u, headers, timeout); err != nil {
		nc.Close()
		return nil, err
	}
	c.ReplyBytes = cr.n - c.br.Buffered()
	return c, nil
}

func (c *Conn) handshake(u *url.URL, headers map[string]string, timeout time.Duration) error {
	keyRaw := make([]byte, 16)
	if _, err := rand.Read(keyRaw); err != nil {
		return err
	}
	key := base64.StdEncoding.EncodeToString(keyRaw)
	var b strings.Builder
	path := u.RequestURI()
	if path == "" {
		path = "/"
	}
	fmt.Fprintf(&b, "GET %s HTTP/1.1\r\n", path)
	fmt.Fprintf(&b, "Host: %s\r\n", u.Host)
	b.WriteString("Upgrade: websocket\r\nConnection: Upgrade\r\n")
	fmt.Fprintf(&b, "Sec-WebSocket-Key: %s\r\n", key)
	b.WriteString("Sec-WebSocket-Version: 13\r\n")
	for k, v := range headers {
		fmt.Fprintf(&b, "%s: %s\r\n", k, v)
	}
	b.WriteString("\r\n")

	c.nc.SetDeadline(time.Now().Add(timeout))
	if _, err := c.nc.Write([]byte(b.String())); err != nil {
		return err
	}
	resp, err := http.ReadResponse(c.br, &http.Request{Method: "GET"})
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		return fmt.Errorf("ws: handshake status %d", resp.StatusCode)
	}
	sum := sha1.Sum([]byte(key + wsGUID))
	if resp.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(sum[:]) {
		return errors.New("ws: bad Sec-WebSocket-Accept")
	}
	c.nc.SetDeadline(time.Time{}) // clear; callers set their own
	return nil
}

func hostPort(u *url.URL, def string) string {
	if u.Port() != "" {
		return u.Host
	}
	return net.JoinHostPort(u.Hostname(), def)
}

// SetReadDeadline bounds the next Read (including the frames it consumes).
func (c *Conn) SetReadDeadline(t time.Time) error { return c.nc.SetReadDeadline(t) }

// WriteText sends one masked text message.
func (c *Conn) WriteText(p []byte) error { return c.write(opText, p) }

// WriteBinary sends one masked binary message.
func (c *Conn) WriteBinary(p []byte) error { return c.write(opBinary, p) }

// SetWriteBuffer limits what the system holds for a slow connection. Writes block beyond it, so the
// sender notices that it is behind.
func (c *Conn) SetWriteBuffer(n int) error {
	nc := c.nc
	if t, ok := nc.(*tls.Conn); ok {
		nc = t.NetConn()
	}
	if t, ok := nc.(*net.TCPConn); ok {
		return t.SetWriteBuffer(n)
	}
	return nil
}

func (c *Conn) write(op byte, p []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.nc.SetWriteDeadline(time.Now().Add(writeTimeout))
	return writeFrame(c.nc, op, p, true)
}

// Read returns the next text or binary message. Pings are answered, pongs ignored, and a close
// frame returns io.EOF. Continuation frames are joined.
func (c *Conn) Read() ([]byte, error) {
	var msg []byte
	for {
		fin, op, payload, err := readFrame(c.br)
		if err != nil {
			return nil, err
		}
		switch op {
		case opPing:
			if err := c.write(opPong, payload); err != nil {
				return nil, err
			}
		case opPong:
			// keep-alive reply; nothing to do
		case opClose:
			c.write(opClose, nil)
			return nil, io.EOF
		case opText, opBinary, opContinuation:
			msg = append(msg, payload...)
			if fin {
				return msg, nil
			}
		}
	}
}

// Close sends a close frame (best effort) and shuts the socket.
func (c *Conn) Close() error {
	c.write(opClose, nil)
	return c.nc.Close()
}

// writeFrame writes one final frame. Client frames must be masked (RFC 6455 §5.3).
func writeFrame(w io.Writer, op byte, payload []byte, mask bool) error {
	var hdr [14]byte
	hdr[0] = 0x80 | op // FIN + opcode
	n := 2
	l := len(payload)
	switch {
	case l < 126:
		hdr[1] = byte(l)
	case l < 1<<16:
		hdr[1] = 126
		binary.BigEndian.PutUint16(hdr[2:], uint16(l))
		n = 4
	default:
		hdr[1] = 127
		binary.BigEndian.PutUint64(hdr[2:], uint64(l))
		n = 10
	}
	var mk [4]byte
	if mask {
		hdr[1] |= 0x80
		if _, err := rand.Read(mk[:]); err != nil {
			return err
		}
		copy(hdr[n:], mk[:])
		n += 4
	}
	msg := make([]byte, n+l) // in one piece, so that it is not split into two packets
	copy(msg, hdr[:n])
	copy(msg[n:], payload)
	if mask {
		for i := range msg[n:] {
			msg[n+i] ^= mk[i&3]
		}
	}
	_, err := w.Write(msg)
	return err
}

// readFrame reads one frame. A masked frame (a server should not send one, but handle it) is
// unmasked in place.
func readFrame(r *bufio.Reader) (fin bool, op byte, payload []byte, err error) {
	var h [2]byte
	if _, err = io.ReadFull(r, h[:]); err != nil {
		return
	}
	fin = h[0]&0x80 != 0
	op = h[0] & 0x0f
	masked := h[1]&0x80 != 0
	l := int(h[1] & 0x7f)
	switch l {
	case 126:
		var e [2]byte
		if _, err = io.ReadFull(r, e[:]); err != nil {
			return
		}
		l = int(binary.BigEndian.Uint16(e[:]))
	case 127:
		var e [8]byte
		if _, err = io.ReadFull(r, e[:]); err != nil {
			return
		}
		l = int(binary.BigEndian.Uint64(e[:]))
	}
	if l < 0 || l > maxFrame {
		err = fmt.Errorf("ws: frame length %d out of range", l)
		return
	}
	var mk [4]byte
	if masked {
		if _, err = io.ReadFull(r, mk[:]); err != nil {
			return
		}
	}
	payload = make([]byte, l)
	if _, err = io.ReadFull(r, payload); err != nil {
		return
	}
	if masked {
		for i := range payload {
			payload[i] ^= mk[i&3]
		}
	}
	return
}
