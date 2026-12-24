package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"birdcam-agent/mcu"
)

// Sleep mode (firmware/SLEEP.md). Sleeping cuts the processor's power; motion, a timer, the button
// or USB boots it again. The agent decides when, then exits with sleepExit so that boot.sh can
// unmount the card, set the timer and send the command.

const (
	sleepExit   = 42
	maxCheckinS = 7 * 24 * 3600
	// offlineWait is how long to stay up without getting anything done, such as with no Wi-Fi.
	offlineWait = 60 * time.Second

	// remoteWait is how long to stay up after a remote wake for the cloud to say why (link.go).
	remoteWait = 45 * time.Second

	wakeMotion    = "0" // vendor wake reasons, from /tmp/wakeup_type
	wakeRemote    = "1"
	wakeTimer     = "6"
	wakeRemoteWeb = "23" // what the chip's WebSocket wake really reports
)

var (
	wakeReasonFile = "/tmp/wakeup_type"
	wakeDoneFile   = "/tmp/birdcam.wake-handled"
	sleepFile      = "/tmp/birdcam.sleep" // what the timer is set to, for boot.sh to check
	stayAwakeFile  = "/tmp/birdcam.stay-awake"
	procNetTCP     = "/proc/net/tcp"
)

type Sleeper struct {
	cfg    *Config
	spool  *Spool
	reason string
	fresh  bool // this is the agent's first start since the camera woke

	// capture is held while a photo is taken, and for good once the agent decides to sleep.
	capture sync.Mutex

	mu        sync.Mutex
	active    time.Duration // uptime when something last got done
	photoAt   time.Duration // uptime of the first photo
	onlineAt  time.Duration
	holdUntil time.Duration // uptime until which a cloud wake asked us to stay awake
	photos    int
	checkedIn bool
	armed     bool // the chip has a working wake server (chipwake.go)
}

func NewSleeper(cfg *Config, spool *Spool) *Sleeper {
	b, _ := os.ReadFile(wakeReasonFile)
	z := &Sleeper{cfg: cfg, spool: spool, reason: strings.TrimSpace(string(b)), active: uptime()}
	if _, err := os.Stat(wakeDoneFile); os.IsNotExist(err) {
		z.fresh = true
		_ = os.WriteFile(wakeDoneFile, nil, 0o600)
	}
	return z
}

// Active notes progress, which postpones giving up on the network.
func (z *Sleeper) Active() {
	z.mu.Lock()
	z.active = uptime()
	z.mu.Unlock()
}

// HoldAwake keeps the camera awake for at least d, at the cloud's request (a live-view wake).
func (z *Sleeper) HoldAwake(d time.Duration) {
	z.mu.Lock()
	if end := uptime() + d; end > z.holdUntil {
		z.holdUntil = end
	}
	z.active = uptime()
	z.mu.Unlock()
}

// heldNow reports whether the camera must stay awake: a cloud wake window, an SSH/telnet session,
// or the stay-awake file.
func (z *Sleeper) heldNow() bool {
	z.mu.Lock()
	hold := z.holdUntil
	z.mu.Unlock()
	if uptime() < hold {
		return true
	}
	return held()
}

// SetArmed notes whether the chip can be woken remotely during the next sleep.
func (z *Sleeper) SetArmed(v bool) {
	z.mu.Lock()
	z.armed = v
	z.mu.Unlock()
}

// CheckedIn notes that the cloud has heard from the camera since it woke.
func (z *Sleeper) CheckedIn() {
	z.mu.Lock()
	z.active, z.checkedIn = uptime(), true
	if z.onlineAt == 0 {
		z.onlineAt = z.active
	}
	z.mu.Unlock()
}

// Capture runs f, which takes a photo, so that the camera cannot fall asleep during it.
func (z *Sleeper) Capture(f func() error) error {
	z.capture.Lock()
	defer z.capture.Unlock()
	if err := f(); err != nil {
		return err
	}
	z.mu.Lock()
	z.active = uptime()
	if z.photos++; z.photos == 1 {
		z.photoAt = z.active
	}
	z.mu.Unlock()
	z.savePhotoTime(time.Now())
	return nil
}

// WantsWakePhoto reports whether motion woke the camera and that visit still needs its photo.
func (z *Sleeper) WantsWakePhoto() bool {
	if !z.cfg.Sleep || !z.cfg.Settings().Motion || !z.fresh || z.reason != wakeMotion {
		return false
	}
	if ago, ok := z.sincePhoto(time.Now()); ok && ago < time.Duration(z.cfg.Settings().GapS)*time.Second {
		log.Printf("motion %s after the last photo; skipped (pir_cooldown_s)", ago.Round(time.Second))
		return false
	}
	return true
}

// The time of the last photo is kept on the card, as the cooldown has to outlive a sleep.
func (z *Sleeper) photoTimePath() string {
	return filepath.Join(filepath.Dir(z.cfg.SpoolDir), "last-photo")
}

func (z *Sleeper) savePhotoTime(now time.Time) {
	if z.cfg.Sleep && clockSet(now) {
		_ = writeFileSync(z.photoTimePath(), []byte(now.UTC().Format(time.RFC3339)))
	}
}

func (z *Sleeper) sincePhoto(now time.Time) (time.Duration, bool) {
	b, _ := os.ReadFile(z.photoTimePath())
	t, err := time.Parse(time.RFC3339, string(b))
	if err != nil || !clockSet(now) || now.Before(t) {
		return 0, false
	}
	return now.Sub(t), true
}

// shouldSleep decides from the current state. Call it with capture held.
func (z *Sleeper) shouldSleep(up time.Duration, pending int) bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	switch z.reason {
	case wakeMotion, wakeTimer:
	case wakeRemote, wakeRemoteWeb:
		if up < remoteWait {
			return false
		}
	default:
		// Power-on, button, USB or unknown: someone may want to connect.
		if up < time.Duration(z.cfg.AwakeS)*time.Second {
			return false
		}
	}
	if z.checkedIn && pending == 0 {
		return true
	}
	return up-z.active >= offlineWait
}

// Run puts the camera to sleep once there is nothing left to do. It returns only if sleep is off.
func (z *Sleeper) Run() {
	if !z.cfg.Sleep {
		return
	}
	for ; ; time.Sleep(500 * time.Millisecond) {
		if z.heldNow() {
			z.Active()
			continue
		}
		if !z.capture.TryLock() {
			continue // taking a photo
		}
		if up := uptime(); z.shouldSleep(up, len(z.spool.pending())) {
			z.sleep(up)
		}
		z.capture.Unlock()
	}
}

// held reports whether someone is connected over SSH or telnet, or asked the camera to stay up.
func held() bool {
	if _, err := os.Stat(stayAwakeFile); err == nil {
		return true
	}
	b, _ := os.ReadFile(procNetTCP)
	return remoteShell(string(b))
}

func remoteShell(table string) bool {
	for _, line := range strings.Split(table, "\n") {
		f := strings.Fields(line)
		if len(f) > 3 && f[3] == "01" && (strings.HasSuffix(f[1], ":0016") || strings.HasSuffix(f[1], ":0017")) {
			return true
		}
	}
	return false
}

func (z *Sleeper) sleep(up time.Duration) {
	if z.cfg.Settings().Motion {
		if err := mcu.EnsurePIR(z.cfg.pirNumber()); err != nil {
			log.Printf("sleep: motion sensor: %v", err) // the timer still wakes the camera
		}
	}
	if now := time.Now(); clockSet(now) {
		if err := mcu.SetTime(now); err != nil {
			log.Printf("sleep: clock: %v", err)
		}
	}
	z.mu.Lock()
	armed := z.armed
	z.mu.Unlock()
	if !armed {
		// A server left from an earlier sleep would make the chip wake us when it cannot connect.
		if err := clearChipServer(); err != nil {
			log.Printf("sleep: remote wake: %v", err)
		}
	}
	z.logWake(up)
	// Not corrected for the fast clock on USB power (SLEEP.md): early check-ins are cheap, and whether
	// solar power speeds it up too is unknown.
	ticks := uint32(z.cfg.CheckinS)
	if err := os.WriteFile(sleepFile, []byte(fmt.Sprintln(ticks)), 0o600); err != nil {
		log.Printf("sleep: %v", err)
		return
	}
	if err := setAlarm(ticks); err != nil {
		log.Printf("sleep: timer: %v", err) // boot.sh checks it, and falls back to a short one
	}
	log.Printf("sleeping; check-in in %ds, remote wake %v", ticks, armed)
	exit(sleepExit)
}

var (
	exit     = os.Exit
	setAlarm = mcu.SetAlarm
)

// logWake keeps one line per wake on the card, for working out what drains the battery.
func (z *Sleeper) logWake(up time.Duration) {
	path := filepath.Join(filepath.Dir(z.cfg.SpoolDir), "wakes.csv")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() == 0 {
		fmt.Fprintln(f, "slept_utc,wake_reason,first_photo_s,online_s,awake_s,photos,waiting,battery_mv")
	}
	t := readTelemetry(z.cfg)
	z.mu.Lock()
	defer z.mu.Unlock()
	fmt.Fprintf(f, "%s,%s,%.1f,%.1f,%.1f,%d,%d,%d\n", time.Now().UTC().Format(time.RFC3339), z.reason,
		z.photoAt.Seconds(), z.onlineAt.Seconds(), up.Seconds(), z.photos, len(z.spool.pending()), t.BatteryMv)
	_ = f.Sync()
}
