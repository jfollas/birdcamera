package mcu

import (
	"encoding/binary"
	"errors"
	"net"
)

// Wake-on-Wireless (netpattern standby) config, sent to the always-on chip so it can hold a
// plain-TCP socket to our wake server open across deep sleep: it sends KeepAlive periodically and
// boots the SoC when it receives Wakeup.
//
// Layout recovered by relaying dev_mcu_test --set_keepalive and decoding the 0xa4-byte payload of
// signal.addx.mcu.set.wifi.keepalive (firmware/agent/mcu/wow_test.go pins it). The patterns default
// to the vendor's, since the chip's wake matcher may expect them.
const (
	kaPayloadLen = 0xa4 // 164

	offKAFlags   = 0
	offKAPattern = 4
	offKALen     = 68
	offWakePat   = 70
	offWakeLen   = 134
	offAddr      = 136
	offPort      = 140
	offKATail    = 160

	patBufLen = 64
)

// KeepaliveConfig mirrors the fields of the cloud's PbWowConfig that the chip actually consumes.
type KeepaliveConfig struct {
	Addr      net.IP // wake-server address, stored as 4 raw bytes
	Port      uint16
	KeepAlive string // pattern the chip sends; default "hi3861l keepalive"
	Wakeup    string // pattern that wakes the SoC; default "wakeup"
	// Tail bytes observed as 01 01 0a 00 (retry flags / 10s interval); replicated verbatim.
}

func (c KeepaliveConfig) keepAlive() string {
	if c.KeepAlive == "" {
		return "hi3861l keepalive"
	}
	return c.KeepAlive
}

func (c KeepaliveConfig) wakeup() string {
	if c.Wakeup == "" {
		return "wakeup"
	}
	return c.Wakeup
}

func (c KeepaliveConfig) payload() ([]byte, error) {
	ka, wk := c.keepAlive(), c.wakeup()
	if len(ka) >= patBufLen || len(wk) >= patBufLen {
		return nil, errors.New("mcu: keepalive pattern too long")
	}
	ip := c.Addr.To4()
	if ip == nil {
		return nil, errors.New("mcu: wake addr must be IPv4")
	}
	p := make([]byte, kaPayloadLen)
	le := binary.LittleEndian
	copy(p[offKAFlags:], []byte{1, 1, 1, 0})
	copy(p[offKAPattern:], ka)
	le.PutUint16(p[offKALen:], uint16(len(ka)))
	copy(p[offWakePat:], wk)
	le.PutUint16(p[offWakeLen:], uint16(len(wk)))
	copy(p[offAddr:], ip) // network order
	le.PutUint32(p[offPort:], uint32(c.Port))
	copy(p[offKATail:], []byte{1, 1, 0x0a, 0})
	return p, nil
}

// SetWifiKeepalive arms the chip's netpattern keepalive. One-way signal (no reply).
func SetWifiKeepalive(c KeepaliveConfig) error {
	p, err := c.payload()
	if err != nil {
		return err
	}
	return Signal("set.wifi.keepalive", p)
}

const (
	wsPayloadLen = 0x228 // 552

	offWsServer   = 0x000 // [64]
	offWsAddr     = 0x040 // [64], dotted IPv4 text
	offWsPath     = 0x080 // [64]
	offWsToken    = 0x0c0 // [256]
	offWsSerial   = 0x1c0 // [64]
	offWsInterval = 0x200 // uint16, seconds
	offWsPort     = 0x202 // uint16
	// 0x204: uint32, logged by the chip as userId. 0x208 on: never set by the vendor. Both left 0.
)

// WebsocketConfig points the chip's own WebSocket client at a server. The chip dials it itself,
// reconnects, and powers the SoC on when the server sends WAKE_UP. The message is a fixed binary
// struct, not the JSON the vendor caches in /config/websocket_info.json.
type WebsocketConfig struct {
	Server     string // URL with scheme and port, e.g. ws://host:9999; the chip dials this port
	Addr       net.IP
	Path       string
	Token      string // the chip will not connect without a token and a serial
	Serial     string
	KeepAliveS uint16 // the chip raises anything under 10 to 10
	Port       uint16 // only sets the chip's traffic filter: must match the URL's port
}

func (c WebsocketConfig) payload() ([]byte, error) {
	ip := c.Addr.To4()
	if ip == nil {
		return nil, errors.New("mcu: websocket addr must be IPv4")
	}
	if c.Server == "" || c.Token == "" || c.Serial == "" || c.Port == 0 || c.KeepAliveS < 10 {
		return nil, errors.New("mcu: websocket config needs server, token, serial, port and interval >= 10")
	}
	p := make([]byte, wsPayloadLen)
	for _, f := range []struct {
		off, size int
		v         string
	}{
		{offWsServer, 64, c.Server}, {offWsAddr, 64, ip.String()}, {offWsPath, 64, c.Path},
		{offWsToken, 256, c.Token}, {offWsSerial, 64, c.Serial},
	} {
		if len(f.v) >= f.size {
			return nil, errors.New("mcu: websocket field too long")
		}
		copy(p[f.off:], f.v)
	}
	binary.LittleEndian.PutUint16(p[offWsInterval:], c.KeepAliveS)
	binary.LittleEndian.PutUint16(p[offWsPort:], c.Port)
	return p, nil
}

// SetWebsocketInfo configures the chip's WebSocket client. One-way signal (no reply).
func SetWebsocketInfo(c WebsocketConfig) error {
	p, err := c.payload()
	if err != nil {
		return err
	}
	return Signal("set.websocket.info", p)
}

// ClearWebsocketInfo makes the chip drop its connection and stop dialing. Without it the chip keeps
// retrying a server that is gone, and wakes the SoC after repeated failures.
func ClearWebsocketInfo() error {
	return Signal("set.websocket.info", make([]byte, wsPayloadLen))
}
