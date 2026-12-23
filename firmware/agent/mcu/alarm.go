package mcu

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

const alarmPayloadLen = 7

// alarmPayload is 1 = on, seconds from now (uint32), and 2 bytes that stay 0.
func alarmPayload(seconds uint32) []byte {
	p := make([]byte, alarmPayloadLen)
	if seconds > 0 {
		p[0] = 1
		binary.LittleEndian.PutUint32(p[1:], seconds)
	}
	return p
}

// SetAlarm sets the one-shot timer that wakes the camera, and reads it back; 0 turns it off. Use it
// instead of dev_mcu_test --alarm_set, which keeps only the low byte of the time (3600 becomes 16).
func SetAlarm(seconds uint32) error {
	want := alarmPayload(seconds)
	if err := Signal("set.alarm", want); err != nil {
		return err
	}
	time.Sleep(200 * time.Millisecond)
	got, err := GetAlarm()
	if err != nil {
		return err
	}
	if string(got[:5]) != string(want[:5]) {
		return fmt.Errorf("mcu: timer reads back as %x, want %x", got, want)
	}
	return nil
}

// GetAlarm returns the raw timer message.
func GetAlarm() ([]byte, error) {
	b, err := Call("get.alarm", nil)
	if err == nil && len(b) < alarmPayloadLen {
		err = errors.New("mcu: short timer reply")
	}
	return b, err
}
