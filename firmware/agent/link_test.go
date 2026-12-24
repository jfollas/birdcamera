package main

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"birdcam-agent/speaker"
)

type fakeWaker struct{ held time.Duration }

func (f *fakeWaker) HoldAwake(d time.Duration) { f.held = d }

type fakeLive struct{ woke time.Duration }

func (f *fakeLive) Wake(d time.Duration) { f.woke = d }

func TestHandleLinkWake(t *testing.T) {
	w, lv := &fakeWaker{}, &fakeLive{}
	handleLink(linkMsg{T: "wake", Reason: "watch", UntilMs: 120000}, w, lv, nil, func(string, ...any) {})
	if w.held != 2*time.Minute {
		t.Errorf("hold = %v, want 2m", w.held)
	}
	if lv.woke != 2*time.Minute {
		t.Errorf("live woke = %v, want 2m", lv.woke)
	}
}

func TestHandleLinkWakeClampsBadWindow(t *testing.T) {
	for _, until := range []int64{0, -5, 60 * 60 * 1000} { // zero, negative, and over the 15m cap
		w := &fakeWaker{}
		handleLink(linkMsg{T: "wake", UntilMs: until}, w, nil, nil, func(string, ...any) {})
		if w.held != 2*time.Minute {
			t.Errorf("untilMs=%d -> hold %v, want the 2m default", until, w.held)
		}
	}
}

func TestHandleLinkIgnoresKeepAlive(t *testing.T) {
	w, lv := &fakeWaker{}, &fakeLive{}
	for _, m := range []linkMsg{{T: "pong"}, {T: "ack"}, {T: ""}, {T: "mystery"}} {
		handleLink(m, w, lv, nil, func(string, ...any) {})
	}
	if w.held != 0 || lv.woke != 0 {
		t.Errorf("non-wake message triggered a hold (%v) or live (%v)", w.held, lv.woke)
	}
}

func TestWsURL(t *testing.T) {
	cases := map[string]string{
		"https://x.workers.dev": "wss://x.workers.dev",
		"http://192.0.2.1:8787": "ws://192.0.2.1:8787",
		"wss://already":         "wss://already",
	}
	for in, want := range cases {
		if got := wsURL(in); got != want {
			t.Errorf("wsURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPlaySound(t *testing.T) {
	for _, c := range []struct {
		sound, volume string
		err           error
		want          string
	}{
		{"chirp", "quiet", nil, ""},
		{"chirp", "quiet", speaker.ErrBusy, "busy"},
		{"scare", "loud", errors.New("no such device"), "failed"},
		{"siren", "loud", nil, "unknown"},
		{"chime", "", nil, "unknown"},
	} {
		w, played := &fakeWaker{}, 0
		b := playSound(linkMsg{T: "play", ID: "x1", Sound: c.sound, Volume: c.volume}, w,
			func(x []int16) error { played = len(x); return c.err }, func(string, ...any) {})
		var got struct{ T, ID, Error string }
		if json.Unmarshal(b, &got) != nil || got.T != "played" || got.ID != "x1" || got.Error != c.want {
			t.Errorf("%s %s: answered %s, want error %q", c.sound, c.volume, b, c.want)
		}
		if tried := c.want != "unknown"; tried != (played > 0) || tried != (w.held > 0) {
			t.Errorf("%s %s: played %d samples, held awake %v", c.sound, c.volume, played, w.held)
		}
	}
}
