package mcu

import (
	"bytes"
	"testing"
	"time"
)

func TestIsMotion(t *testing.T) {
	// Recorded on the camera, 2026-12-22.
	ev := make([]byte, 52)
	copy(ev, []byte{0, 1, 0x10, 0, 0, 2, 0x20, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0x20})
	if !IsMotion(ev) {
		t.Error("recorded event not recognised")
	}
	ev[0] = 0x55 // stale pointer bytes must not matter
	if !IsMotion(ev) {
		t.Error("pointer bytes changed the result")
	}
	ev[9] = 1
	if IsMotion(ev) || IsMotion(nil) {
		t.Error("other or empty event taken for motion")
	}
}

func TestTimePayload(t *testing.T) {
	at := time.Date(2026, 12, 22, 13, 34, 5, 0, time.FixedZone("", -5*3600))
	if got := timePayload(at); !bytes.Equal(got, []byte{26, 12, 22, 18, 34, 5, 0, 0, 0, 0}) {
		t.Errorf("%v", got)
	}
}
