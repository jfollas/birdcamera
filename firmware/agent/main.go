package main

import (
	"log"
	"os"
	"sync/atomic"
	"time"
)

// ISO-8601 UTC with milliseconds (INTERFACES §2). Times are formatted from .UTC() values,
// so the Z07:00 element renders as "Z".
const isoMillis = "2006-01-02T15:04:05.000Z07:00"

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	cfg := MustLoadConfig()
	if cfg.DeviceID == "" || cfg.Token == "" || cfg.CloudURL == "" {
		log.Fatal("birdcam-agent: device_id, token and cloud_url are required " +
			"(set them in /config/birdcam.conf)")
	}
	log.Printf("birdcam-agent start device=%s cloud=%s spool=%s", cfg.DeviceID, cfg.CloudURL, cfg.SpoolDir)

	spool, err := NewSpool(cfg.SpoolDir)
	if err != nil {
		log.Fatalf("spool: %v", err)
	}
	spool.Clean(log.Printf)

	// Taking photos never waits for the network. Everything that needs it runs separately.
	var preRollMs atomic.Int64
	preRollMs.Store(int64(cfg.PreRollMs))
	startSound(cfg)
	go logTelemetry(cfg, time.Duration(cfg.HeartbeatS)*time.Second)
	sleeper := NewSleeper(cfg, spool)
	spool.Progress = sleeper.Active
	go goOnline(*cfg, spool, &preRollMs, sleeper)

	stub := NewStubCapturer(cfg)
	var cap Capturer = &SDKCapturer{stub}
	if cfg.Capture == "stub" {
		cap = stub
	}
	capture := func(trig string) error {
		return sleeper.Capture(func() error {
			return captureEvent(cfg, spool, cap, trig, int(preRollMs.Load()))
		})
	}
	p := NewPIRTrigger(cfg)
	if sleeper.WantsWakePhoto() {
		// The visitor that woke the camera is there now. The encoder may still be starting.
		err := capture("pir")
		for t := time.Now(); err != nil && time.Since(t) < 10*time.Second; {
			time.Sleep(300 * time.Millisecond)
			err = capture("pir")
		}
		if err != nil {
			log.Printf("wake photo: %v", err)
		} else {
			p.last = time.Now()
			spool.Kick()
		}
	}
	go sleeper.Run()
	log.Printf("ready; wake=%s sleep=%v pir=%v capture=%s; trigger with: touch %s", sleeper.reason, cfg.Sleep, cfg.Settings().Motion, cfg.Capture, cfg.TriggerFile)
	for {
		trig, err := p.Wait()
		if err != nil {
			log.Printf("wait: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}
		if err := capture(trig); err != nil {
			log.Printf("capture: %v", err)
			continue
		}
		spool.Kick()
	}
}

// captureEvent takes one photo and stores it safely on the card.
func captureEvent(cfg *Config, spool *Spool, cap Capturer, trigger string, preRollMs int) error {
	start, up := time.Now(), uptime()
	id := eventIDAt(start)
	dir, err := spool.NewEventDir(id)
	if err != nil {
		return err
	}
	kf, clip, err := cap.Capture(dir, preRollMs)
	if err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	ev := &spooledEvent{Event: Event{
		SchemaVersion: SchemaVersion,
		DeviceID:      cfg.DeviceID,
		DurationMs:    time.Since(start).Milliseconds(), // monotonic, so a clock change is harmless
		Trigger:       trigger,
		Keyframe:      kf,
		Clip:          clip,
		Device:        readTelemetry(cfg),
	}}
	ev.setStart(id, start)
	if !clockSet(start) {
		ev.BootID, ev.UptimeMs = bootID(), up.Milliseconds()
	}
	if err := spool.Finalize(id, ev); err != nil {
		return err
	}
	log.Printf("captured %s trigger=%s -> saved", id, trigger)
	return nil
}

// goOnline waits for the network, sets the clock, then starts uploads and heartbeats.
func goOnline(cfg Config, spool *Spool, preRollMs *atomic.Int64, sleeper *Sleeper) {
	useEmbeddedRoots()
	fixResolver()
	for tries := 0; ; tries++ {
		err := syncClock("time.cloudflare.com")
		if err == nil || clockSet(time.Now()) && tries >= 5 { // time servers may be blocked
			break
		}
		if tries%300 == 0 && tries > 0 { // the log lives in memory, so keep a long outage quiet
			log.Printf("offline, still taking photos: %v", err)
		}
		time.Sleep(time.Second)
	}
	if cfg.Sleep && cfg.WakeURL != "" {
		// Before the first check-in, after which the camera may go to sleep.
		err := armChip(&cfg)
		if err != nil {
			log.Printf("remote wake is off for the next sleep: %v", err)
		}
		sleeper.SetArmed(err == nil)
	}
	cl := NewClient(&cfg)
	rc, err := cl.GetConfig()
	for i := 0; i < 3 && err != nil; i++ {
		time.Sleep(3 * time.Second)
		rc, err = cl.GetConfig()
	}
	if err != nil {
		log.Printf("config fetch failed (using defaults): %v", err)
	} else {
		cfg.ApplyRemote(rc)
		preRollMs.Store(int64(cfg.PreRollMs))
		log.Printf("remote config: heartbeat=%ds preroll=%dms thresh=%.2f",
			cfg.HeartbeatS, cfg.PreRollMs, cfg.ConfThresh)
	}
	go heartbeatLoop(cl, &cfg, sleeper)
	live := NewLive(cl, cfg.Capture != "stub") // live view while awake (live.go)
	live.dial = dialPush(&cfg)
	go runLink(&cfg, sleeper, spool, live, log.Printf) // cloud link for live-view wake (link.go)
	log.Printf("online; uploading")
	spool.RunUploader(cl, log.Printf) // starts with anything left from before
}

func heartbeatLoop(cl *Client, cfg *Config, sleeper *Sleeper) {
	for {
		if err := checkIn(cl, cfg); err != nil {
			log.Printf("heartbeat: %v", err)
			time.Sleep(30 * time.Second)
			continue
		}
		sleeper.CheckedIn()
		select {
		case <-time.After(time.Duration(cfg.HeartbeatS) * time.Second):
		case <-cfg.app.kick:
		}
	}
}

// checkIn sends a heartbeat. If the answer brings new settings, it uses them and sends another, so that
// the web app can show that they have arrived before the camera may go to sleep.
func checkIn(cl *Client, cfg *Config) error {
	s, err := cl.Heartbeat(readTelemetry(cfg), cfg.Settings())
	if err == nil && s != nil && cfg.app.Take(*s) {
		_, err = cl.Heartbeat(readTelemetry(cfg), cfg.Settings())
	}
	return err
}
