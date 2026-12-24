package main

import (
	"encoding/json"
	"strings"
	"time"

	"birdcam-agent/speaker"
	"birdcam-agent/ws"
)

// The cloud link is a WebSocket the camera holds open while it is awake and online. The cloud can
// push a "wake" command down it (someone wants a live look), which keeps the camera awake for a
// window and prods it to upload. While the camera sleeps it is not connected, so the cloud queues
// the command and delivers it at the next check-in. See INTERFACES.md §6 and firmware/SLEEP.md.
//
// This does NOT wake the camera from deep sleep; that needs the Wi-Fi chip's own link (not built).

const (
	linkPingEvery   = 30 * time.Second
	linkReadTimeout = 90 * time.Second // must exceed linkPingEvery so a quiet link still reads pongs
	linkDialTimeout = 15 * time.Second
	linkBackoffBase = 5 * time.Second
	linkBackoffMax  = 2 * time.Minute
)

type linkMsg struct {
	T       string `json:"t"`
	ID      string `json:"id"`
	Reason  string `json:"reason"`
	UntilMs int64  `json:"untilMs"`
	Sound   string `json:"sound"`
	Volume  string `json:"volume"`
}

// waker is what a wake command acts on (the Sleeper in production; a fake in tests).
type waker interface {
	HoldAwake(time.Duration)
}

// liveWaker starts/extends the near-live snapshot feed (the Live streamer in production).
type liveWaker interface {
	Wake(time.Duration)
}

func runLink(cfg *Config, sleeper *Sleeper, spool *Spool, live liveWaker, logf func(string, ...any)) {
	if !cfg.Link || cfg.CloudURL == "" {
		return
	}
	backoff := linkBackoffBase
	for {
		start := time.Now()
		if err := linkOnce(cfg, sleeper, spool, live, logf); err != nil {
			logf("link: %v (retry in %s)", err, backoff)
		}
		if time.Since(start) > time.Minute {
			backoff = linkBackoffBase // the session held up for a while; start over cheap
		}
		time.Sleep(backoff)
		if backoff *= 2; backoff > linkBackoffMax {
			backoff = linkBackoffMax
		}
	}
}

func linkOnce(cfg *Config, sleeper *Sleeper, spool *Spool, live liveWaker, logf func(string, ...any)) error {
	conn, err := ws.Dial(wsURL(cfg.CloudURL)+"/v1/link",
		map[string]string{"Authorization": "Bearer " + cfg.Token}, clientTLS(), linkDialTimeout)
	if err != nil {
		return err
	}
	defer conn.Close()

	hello, _ := json.Marshal(map[string]any{"t": "hello", "fw": cfg.FwVersion, "uptimeS": int64(uptime().Seconds())})
	if err := conn.WriteText(hello); err != nil {
		return err
	}
	logf("link: connected")

	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(linkPingEvery)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if conn.WriteText([]byte(`{"t":"ping"}`)) != nil {
					return // the read loop will see the error and reconnect
				}
			}
		}
	}()

	for {
		conn.SetReadDeadline(time.Now().Add(linkReadTimeout))
		data, err := conn.Read()
		if err != nil {
			return err
		}
		var m linkMsg
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		if m.T == "settings" {
			cfg.app.Kick()
			continue
		}
		if m.T == "play" {
			go func() { conn.WriteText(playSound(m, sleeper, speaker.Play, logf)) }() // keep reading meanwhile
			continue
		}
		handleLink(m, sleeper, live, spool, logf)
	}
}

// playSound plays what the app asked for and returns the answer for the cloud.
func playSound(m linkMsg, w waker, play func([]int16) error, logf func(string, ...any)) []byte {
	why := ""
	if x := speaker.Make(m.Sound, m.Volume); x == nil {
		why = "unknown"
	} else {
		w.HoldAwake(10 * time.Second)
		if err := play(x); err == speaker.ErrBusy {
			why = "busy"
		} else if err != nil {
			why = "failed"
			logf("link: %v", err)
		} else {
			logf("link: played %s, %s", m.Sound, m.Volume)
		}
	}
	b, _ := json.Marshal(map[string]any{"t": "played", "id": m.ID, "error": why})
	return b
}

func handleLink(m linkMsg, w waker, live liveWaker, spool *Spool, logf func(string, ...any)) {
	switch m.T {
	case "wake":
		d := time.Duration(m.UntilMs) * time.Millisecond
		if d <= 0 || d > 15*time.Minute {
			d = 2 * time.Minute
		}
		w.HoldAwake(d)
		if live != nil {
			live.Wake(d)
		}
		if spool != nil {
			spool.Kick()
		}
		logf("link: wake (%s) staying awake %s", safeReason(m.Reason), d)
	case "pong", "ping", "ack", "":
		// keep-alive / acknowledgements: nothing to do
	default:
		logf("link: ignoring %q", m.T)
	}
}

func safeReason(s string) string {
	if len(s) > 32 {
		s = s[:32]
	}
	return s
}

// wsURL turns the cloud's https/http base into a wss/ws one.
func wsURL(base string) string {
	if s, ok := strings.CutPrefix(base, "https://"); ok {
		return "wss://" + s
	}
	if s, ok := strings.CutPrefix(base, "http://"); ok {
		return "ws://" + s
	}
	return base
}
