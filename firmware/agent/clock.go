package main

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// The camera boots with its clock at 1970 and only learns the time once it is online. Photos
// taken before then record the boot they belong to and the uptime, so the real time can be
// worked out later.

var buildFloor = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func clockSet(t time.Time) bool { return t.After(buildFloor) }

// uptime counts from boot and is unaffected by setting the clock.
var uptime = func() time.Duration {
	b, _ := os.ReadFile("/proc/uptime")
	s, _, _ := strings.Cut(string(b), " ")
	secs, _ := strconv.ParseFloat(s, 64)
	return time.Duration(secs * float64(time.Second))
}

var bootID = func() string {
	b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(b))
}

// spooledEvent is event.json on the card. The extra fields never leave the camera and are set
// only while the event's time is unknown.
type spooledEvent struct {
	Event
	BootID   string `json:"bootId,omitempty"`
	UptimeMs int64  `json:"uptimeMs,omitempty"`
}

// setStart fills in everything derived from the start time.
func (ev *Event) setStart(id string, start time.Time) {
	start = start.UTC()
	ev.EventID = id
	ev.StartedAt = start.Format(isoMillis)
	ev.EndedAt = start.Add(time.Duration(ev.DurationMs) * time.Millisecond).Format(isoMillis)
	base := ev.DeviceID + "/" + start.Format("2006/01/02") + "/" + ev.EventID
	if ev.Keyframe != nil {
		ev.Keyframe.Key = base + "/still.jpg"
		if ev.Keyframe.Full != nil {
			ev.Keyframe.Full.Key = base + "/full.mp4"
		}
	}
	if ev.Clip != nil {
		ev.Clip.Key = base + "/clip.mp4"
	}
}

// fixTime gives an event its real time once the clock is set, and reports whether it changed.
func (s *spooledEvent) fixTime(now time.Time) bool {
	if s.UptimeMs == 0 || !clockSet(now) {
		return false
	}
	up := uptime()
	start := now.Add(-up) // from an earlier boot: all we know is that it predates this one
	if s.BootID != "" && s.BootID == bootID() {
		start = start.Add(time.Duration(s.UptimeMs) * time.Millisecond)
	}
	s.setStart(eventIDAt(start), start)
	s.BootID, s.UptimeMs = "", 0
	return true
}
