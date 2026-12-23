package sdkenc

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func TestLowDelay(t *testing.T) {
	sps, _ := hex.DecodeString("67640016ac3b505017fcb080000003008000000f42") // from the camera
	rest := []byte("\x00\x00\x00\x01\x68\xee\x00\x00\x00\x01\x65picture")
	frame := append(append([]byte("\x00\x00\x00\x01"), sps...), rest...)
	got := LowDelay(frame)
	if !bytes.HasSuffix(got, rest) || bytes.Equal(got, frame) {
		t.Fatalf("%x", got)
	}
	n := got[4 : len(got)-len(rest)]
	if !bytes.HasPrefix(n, sps[:20]) { // only the end differs
		t.Fatalf("changed too much: %x", n)
	}
	if again := LowDelay(got); !bytes.Equal(again, got) {
		t.Fatal("added twice")
	}
	for i := 0; i <= len(sps); i++ { // cut short: no panic
		LowDelay(append(append([]byte("\x00\x00\x00\x01"), sps[:i]...), rest...))
	}
	LowDelay(nil)
}
