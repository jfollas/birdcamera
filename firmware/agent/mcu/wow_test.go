package mcu

import (
	"bytes"
	"encoding/binary"
	"net"
	"testing"
)

// Pins the payload layout to the bytes captured from the vendor's
// `dev_mcu_test --set_keepalive <ip>` (port default 9999, patterns "hi3861l keepalive" /
// "wakeup"). If this breaks, capture it again.
func TestKeepalivePayloadMatchesCapture(t *testing.T) {
	p, err := KeepaliveConfig{Addr: net.IPv4(203, 0, 113, 30), Port: 9999}.payload()
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 0xa4 {
		t.Fatalf("len %#x, want 0xa4", len(p))
	}
	if !bytes.Equal(p[0:4], []byte{1, 1, 1, 0}) {
		t.Errorf("flags %x", p[0:4])
	}
	if got := string(bytes.TrimRight(p[offKAPattern:offKALen], "\x00")); got != "hi3861l keepalive" {
		t.Errorf("keepAlive pattern %q", got)
	}
	if n := binary.LittleEndian.Uint16(p[offKALen:]); n != 17 {
		t.Errorf("keepAlive len %d, want 17", n)
	}
	if got := string(bytes.TrimRight(p[offWakePat:offWakeLen], "\x00")); got != "wakeup" {
		t.Errorf("wakeup pattern %q", got)
	}
	if n := binary.LittleEndian.Uint16(p[offWakeLen:]); n != 6 {
		t.Errorf("wakeup len %d, want 6", n)
	}
	if !bytes.Equal(p[offAddr:offAddr+4], []byte{203, 0, 113, 30}) {
		t.Errorf("addr %x, want cb00711e", p[offAddr:offAddr+4])
	}
	if port := binary.LittleEndian.Uint32(p[offPort:]); port != 9999 {
		t.Errorf("port %d", port)
	}
	if !bytes.Equal(p[offKATail:offKATail+4], []byte{1, 1, 0x0a, 0}) {
		t.Errorf("tail %x", p[offKATail:offKATail+4])
	}
}

func TestKeepaliveRejectsBadInput(t *testing.T) {
	if _, err := (KeepaliveConfig{Addr: net.IPv4(1, 2, 3, 4), KeepAlive: string(make([]byte, 64))}).payload(); err == nil {
		t.Error("want error for overlong pattern")
	}
	if _, err := (KeepaliveConfig{}).payload(); err == nil {
		t.Error("want error for missing IPv4 addr")
	}
}

// Offsets come from the vendor's mcuctrl_set_websocket_info and ADDX_MCU_SetWebsocketInfo (static
// analysis); confirmed on the camera 2026-12-23.
func TestWebsocketPayloadLayout(t *testing.T) {
	c := WebsocketConfig{Server: "ws://wake.example:9999", Addr: net.IPv4(203, 0, 113, 30), Path: "/chip",
		Token: "tok", Serial: "cam1", KeepAliveS: 61, Port: 9999}
	p, err := c.payload()
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 0x228 {
		t.Fatalf("len %#x, want 0x228", len(p))
	}
	for off, want := range map[int]string{0: "ws://wake.example:9999", 0x40: "203.0.113.30", 0x80: "/chip", 0xc0: "tok", 0x1c0: "cam1"} {
		if got := string(p[off : off+len(want)+1]); got != want+"\x00" {
			t.Errorf("%#x: %q, want %q", off, got, want)
		}
	}
	le := binary.LittleEndian
	if k, port := le.Uint16(p[0x200:]), le.Uint16(p[0x202:]); k != 61 || port != 9999 {
		t.Errorf("interval %d port %d", k, port)
	}
}

func TestWebsocketRejectsBadInput(t *testing.T) {
	ok := WebsocketConfig{Server: "ws://a", Addr: net.IPv4(203, 0, 113, 30), Path: "/", Token: "t", Serial: "s", KeepAliveS: 61, Port: 1}
	for name, f := range map[string]func(*WebsocketConfig){
		"long server": func(c *WebsocketConfig) { c.Server = string(make([]byte, 64)) },
		"no addr":     func(c *WebsocketConfig) { c.Addr = nil },
		"no token":    func(c *WebsocketConfig) { c.Token = "" },
		"no serial":   func(c *WebsocketConfig) { c.Serial = "" },
		"no port":     func(c *WebsocketConfig) { c.Port = 0 },
		"fast ka":     func(c *WebsocketConfig) { c.KeepAliveS = 9 },
	} {
		c := ok
		f(&c)
		if _, err := c.payload(); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}
