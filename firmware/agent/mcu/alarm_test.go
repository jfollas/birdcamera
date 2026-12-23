package mcu

import (
	"bytes"
	"testing"
)

func TestAlarmPayload(t *testing.T) {
	// 3600 as read back from the camera, 2026-12-23.
	if got := alarmPayload(3600); !bytes.Equal(got, []byte{1, 0x10, 0x0e, 0, 0, 0, 0}) {
		t.Errorf("3600: %x", got)
	}
	if got := alarmPayload(0); !bytes.Equal(got, make([]byte, 7)) {
		t.Errorf("off: %x", got)
	}
}
