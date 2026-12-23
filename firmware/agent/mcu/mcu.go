// Package mcu talks to the vendor's dev_mcu_daemon, the gateway to the always-on Wi-Fi/power
// chip (Hi3861L) that owns the PIR sensor, battery and wake-up logic.
//
// Wire format (recovered by relaying dev_mcu_test): fixed 8436-byte little-endian frames over a
// unix stream socket. "method.*" calls get a reply frame; "signal.*" calls do not.
package mcu

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"time"
)

const (
	Socket = "/tmp/dbus-addx.mcu.daemon"

	frameSize  = 8436
	magic      = 0x5aa55aa5
	offCookie  = 0x04
	offSrc     = 0x08
	offDst     = 0x48
	offKind    = 0x88 // 1 = method, 0 = signal
	offName    = 0x8c
	offLen     = 0xd0
	offPayload = 0xd4

	daemonName = "addx.mcu.daemon"
)

// ClientName identifies us to the daemon, which keeps one event queue per name in a small fixed
// table. Keep it stable so restarts do not fill the table; diagnostics use their own name so they
// do not take the agent's events.
var ClientName = "addx.mcu.birdcam"

func exchange(name string, method bool, payload []byte, timeout time.Duration) ([]byte, error) {
	if len(payload) > frameSize-offPayload {
		return nil, errors.New("mcu: payload too large")
	}
	f := make([]byte, frameSize)
	le := binary.LittleEndian
	le.PutUint32(f, magic)
	copy(f[offSrc:offSrc+63], ClientName)
	copy(f[offDst:offDst+63], daemonName)
	copy(f[offName:offName+63], name)
	if method {
		le.PutUint32(f[offCookie:], uint32(time.Now().UnixNano())|1)
		le.PutUint32(f[offKind:], 1)
	}
	le.PutUint32(f[offLen:], uint32(len(payload)))
	copy(f[offPayload:], payload)

	c, err := net.DialTimeout("unix", Socket, 2*time.Second)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(timeout))
	if _, err := c.Write(f); err != nil {
		return nil, err
	}
	if !method {
		return nil, nil
	}
	if _, err := io.ReadFull(c, f); err != nil {
		return nil, fmt.Errorf("mcu %s: %w", name, err)
	}
	n := le.Uint32(f[offLen:])
	if le.Uint32(f) != magic || n > frameSize-offPayload {
		return nil, fmt.Errorf("mcu %s: bad reply", name)
	}
	return f[offPayload : offPayload+n], nil
}

// Call sends a method and returns its reply payload.
func Call(name string, payload []byte) ([]byte, error) {
	return exchange("method.addx.mcu."+name, true, payload, 5*time.Second)
}

// Signal sends a one-way message.
func Signal(name string, payload []byte) error {
	_, err := exchange("signal.addx.mcu."+name, false, payload, 5*time.Second)
	return err
}

// An event is the daemon's own 52-byte struct: 8 bytes of stale list pointers, a constant 1, the
// event type at offset 9, the data length at 0x10 and 32 bytes of data. Type 0 is the one the
// vendor's app logs as "pir retrigger".
const (
	eventSize    = 52
	offEventType = 9
	eventMotion  = 0
)

// NextEvent pops one queued event, or returns nil if the queue is empty.
func NextEvent() ([]byte, error) { return Call("get.event.info", nil) }

func IsMotion(ev []byte) bool { return len(ev) == eventSize && ev[offEventType] == eventMotion }

// SwitchPIR turns the sensor on or off.
//
// Do not switch it off in normal use. Once off, it reports itself as on again when asked but sends
// no more events until the power chip loses power; a reboot is not enough. (Tested 2026-12-22 with
// a hand waving throughout: 96 events before an off/on cycle, 0 after.) Ignore events instead.
func SwitchPIR(on bool) error {
	arg := "--set_piroff"
	if on {
		arg = "--set_piron"
	}
	return exec.Command("dev_mcu_test", arg).Run()
}

// MaxPIRSensitivity: after 200 the sensor fell silent while still reporting itself as on, until it was
// told "on" again. (Tested 2026-12-23.)
const MaxPIRSensitivity = 100

// SetPIRSensitivity sets the sensor's number.
func SetPIRSensitivity(v int) error {
	if v < 1 || v > MaxPIRSensitivity {
		return fmt.Errorf("mcu: pir sensitivity %d", v)
	}
	return Signal("set.pir.sensitivity", []byte{byte(v)})
}

// EnsurePIR makes sure the sensor is on at the given sensitivity. It says "on" even if the sensor
// claims to be on, which is not to be trusted and does no harm.
func EnsurePIR(sensitivity int) error {
	info, err := Call("get.pir.info", nil)
	if err != nil {
		return err
	}
	if len(info) < 2 {
		return errors.New("mcu: short pir info")
	}
	if int(info[1]) != sensitivity {
		if err := SetPIRSensitivity(sensitivity); err != nil {
			return err
		}
		time.Sleep(300 * time.Millisecond)
	}
	return SwitchPIR(true)
}

// DrainEvents discards queued events.
func DrainEvents() error {
	for i := 0; i < 64; i++ {
		if ev, err := NextEvent(); err != nil || len(ev) == 0 {
			return err
		}
	}
	return nil
}

// SetTime sets the always-on chip's clock, in UTC. The system clock is started from it at boot, so
// this is what keeps the time across a sleep.
func SetTime(t time.Time) error { return Signal("set.time", timePayload(t)) }

// timePayload is year-2000, month, day, hour, minute, second and 4 unused bytes.
func timePayload(t time.Time) []byte {
	t = t.UTC()
	return []byte{byte(t.Year() - 2000), byte(t.Month()), byte(t.Day()),
		byte(t.Hour()), byte(t.Minute()), byte(t.Second()), 0, 0, 0, 0}
}
