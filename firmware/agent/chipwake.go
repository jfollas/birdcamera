package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"time"

	"birdcam-agent/mcu"
	"birdcam-agent/ws"
)

// Remote wake. While the camera sleeps, the Wi-Fi chip keeps its own WebSocket to the wake server
// (the Worker, through wake-relay/) and powers the processor on when told to. The agent hands it the address before a
// sleep. After repeated failures the chip wakes the processor by itself, so it is only given a
// server that has just accepted our login, and is cleared whenever that is not the case.

const (
	// While connected and asleep, the chip's timers run 2.4 times fast (measured, ../SLEEP.md).
	chipFastNum, chipFastDen = 12, 5

	chipKeepAliveS  = 30 * chipFastNum / chipFastDen // 30 s asleep, 72 s awake; the relay allows 90
	wakeDialTimeout = 5 * time.Second
	// The chip reads the handshake reply into 256 bytes and fails on anything longer. Cloudflare
	// normally sends about 600.
	chipReplyMax = 255
)

// chipSeconds is what to set the wake timer to for a sleep of s real seconds.
func chipSeconds(s int, connected bool) uint32 {
	if connected {
		s = s * chipFastNum / chipFastDen
	}
	return uint32(s)
}

var (
	setChipServer   = mcu.SetWebsocketInfo
	clearChipServer = mcu.ClearWebsocketInfo
)

// chipServer turns the settings into the chip's config, all but the IP address.
func chipServer(cfg *Config) (mcu.WebsocketConfig, string, error) {
	var c mcu.WebsocketConfig
	u, err := url.Parse(cfg.WakeURL)
	if err != nil {
		return c, "", errors.New("wake_url is not a URL")
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	// TLS on the chip is untested, and it switches to TLS by itself on port 443.
	if u.Scheme != "ws" || u.Hostname() == "" || err != nil || port == 0 || port == 443 {
		return c, "", errors.New("wake_url must look like ws://host:port/path, and not port 443")
	}
	if cfg.WakeToken == "" {
		return c, "", errors.New("wake_token is not set")
	}
	if cfg.WakeToken == cfg.Token {
		return c, "", errors.New("wake_token must differ from token, as it is sent unencrypted")
	}
	path := u.Path
	if path == "" {
		path = "/"
	}
	return mcu.WebsocketConfig{Server: "ws://" + u.Host, Path: path, Token: cfg.WakeToken,
		Serial: cfg.DeviceID, KeepAliveS: chipKeepAliveS, Port: uint16(port)}, u.Hostname(), nil
}

// armChip checks the wake server and points the chip at it. The chip connects at once, awake or not.
func armChip(cfg *Config) error {
	// First: while it is set, the chip takes over all traffic with that server, our check included.
	if err := clearChipServer(); err != nil {
		return err
	}
	c, host, err := chipServer(cfg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), wakeDialTimeout)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil {
		return err
	}
	if len(ips) == 0 {
		return errors.New("wake server has no IPv4 address")
	}
	c.Addr = ips[0]
	if err := checkWakeServer(c); err != nil {
		return fmt.Errorf("wake server: %w", err)
	}
	return setChipServer(c)
}

// checkWakeServer logs in the way the chip will.
func checkWakeServer(c mcu.WebsocketConfig) error {
	conn, err := ws.Dial(c.Server+c.Path, // by name, as a shared server like Cloudflare needs it
		nil, nil, wakeDialTimeout)
	if err != nil {
		return err
	}
	defer conn.Close()
	if conn.ReplyBytes > chipReplyMax {
		return fmt.Errorf("its %d-byte handshake reply is too long for the chip", conn.ReplyBytes)
	}
	auth, _ := json.Marshal(map[string]string{"method": "AUTH", "status": "check", "accessToken": c.Token, "id": c.Serial})
	if err := conn.WriteText(auth); err != nil {
		return err
	}
	conn.SetReadDeadline(time.Now().Add(wakeDialTimeout))
	b, err := conn.Read()
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}
	var r struct {
		Method string `json:"method"`
		Code   *int   `json:"code"`
	}
	if json.Unmarshal(b, &r) != nil || r.Method != "AUTH_RESPONSE" || r.Code == nil || *r.Code != 0 {
		return errors.New("login refused")
	}
	return nil
}
