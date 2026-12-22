package ws

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"testing"
	"time"
)

// server reads one client frame and checks it was masked and decodes correctly.
func TestClientFrameIsMaskedAndReadable(t *testing.T) {
	var buf bytes.Buffer
	if err := writeFrame(&buf, opText, []byte("hello"), true); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	if raw[1]&0x80 == 0 {
		t.Error("client frame not masked")
	}
	fin, op, payload, err := readFrame(bufio.NewReader(&buf))
	if err != nil || !fin || op != opText || string(payload) != "hello" {
		t.Fatalf("decoded op=%d fin=%v payload=%q err=%v", op, fin, payload, err)
	}
}

// A full Conn over a pipe: client writes (masked), server reads; server writes (unmasked), client
// reads; a server ping is answered with a pong.
func TestConnRoundTripAndPing(t *testing.T) {
	cPipe, sPipe := net.Pipe()
	client := &Conn{nc: cPipe, br: bufio.NewReader(cPipe)}
	sr := bufio.NewReader(sPipe)
	defer client.Close()

	errc := make(chan error, 1)
	go func() {
		// 1. expect the client's "hi"
		_, op, p, err := readFrame(sr)
		if err != nil || op != opText || string(p) != "hi" {
			errc <- errOf("server read1", op, p, err)
			return
		}
		// 2. send a ping, then the wake message
		if err := writeFrame(sPipe, opPing, []byte("P"), false); err != nil {
			errc <- err
			return
		}
		// 3. the client should answer the ping with a pong carrying "P"
		_, op, p, err = readFrame(sr)
		if err != nil || op != opPong || string(p) != "P" {
			errc <- errOf("server read pong", op, p, err)
			return
		}
		if err := writeFrame(sPipe, opText, []byte(`{"t":"wake"}`), false); err != nil {
			errc <- err
			return
		}
		errc <- nil
	}()

	if err := client.WriteText([]byte("hi")); err != nil {
		t.Fatal(err)
	}
	client.SetReadDeadline(time.Now().Add(2 * time.Second))
	msg, err := client.Read() // skips the ping, returns the text
	if err != nil || string(msg) != `{"t":"wake"}` {
		t.Fatalf("client read: %q err=%v", msg, err)
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
}

func TestReadClosedReturnsEOF(t *testing.T) {
	cPipe, sPipe := net.Pipe()
	client := &Conn{nc: cPipe, br: bufio.NewReader(cPipe)}
	go func() { writeFrame(sPipe, opClose, nil, false); io.Copy(io.Discard, sPipe) }()
	client.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := client.Read(); err != io.EOF {
		t.Fatalf("want EOF, got %v", err)
	}
	client.Close()
}

func errOf(where string, op byte, p []byte, err error) error {
	return &testErr{where, op, p, err}
}

type testErr struct {
	where string
	op    byte
	p     []byte
	err   error
}

func (e *testErr) Error() string {
	return e.where + ": op=" + string('0'+e.op) + " payload=" + string(e.p) + " err=" + errStr(e.err)
}
func errStr(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}
