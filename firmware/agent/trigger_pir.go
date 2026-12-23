package main

import (
	"log"
	"os"
	"time"

	"birdcam-agent/mcu"
)

// PIRTrigger waits for motion from the PIR sensor, or for the manual trigger file.
// Motion within the cooldown after a capture is dropped, so one visit is not many photos.
// While motion photos are off it leaves the sensor alone, which must never be switched off.
type PIRTrigger struct {
	cfg   *Config
	last  time.Time
	armed int // the sensitivity the sensor was set to, or -1
}

// Vars so that tests can replace them.
var (
	ensurePIR   = mcu.EnsurePIR
	drainEvents = mcu.DrainEvents
	nextEvent   = mcu.NextEvent
)

func NewPIRTrigger(cfg *Config) *PIRTrigger { return &PIRTrigger{cfg: cfg, armed: -1} }

func (p *PIRTrigger) Wait() (string, error) {
	drained := false
	for {
		if _, err := os.Stat(p.cfg.TriggerFile); err == nil {
			_ = os.Remove(p.cfg.TriggerFile)
			return "manual", nil
		}
		s := p.cfg.Settings() // they can change at any time
		if !s.Motion {
			drained = false
			time.Sleep(500 * time.Millisecond)
			continue
		}
		if n := p.cfg.pirNumber(); n != p.armed { // retried by the caller, as the vendor's daemon may still be starting
			if err := ensurePIR(n); err != nil {
				return "", err
			}
			p.armed = n
		}
		if !drained {
			// Motion queued during startup or the last capture and upload is old news.
			if err := drainEvents(); err != nil {
				return "", err
			}
			drained = true
		}
		ev, err := nextEvent()
		if err != nil {
			return "", err
		}
		if len(ev) == 0 {
			time.Sleep(200 * time.Millisecond)
			continue
		}
		if !mcu.IsMotion(ev) {
			log.Printf("mcu: other event: %x", ev)
			continue
		}
		if p.last.IsZero() || time.Since(p.last) >= time.Duration(s.GapS)*time.Second {
			p.last = time.Now()
			return "pir", nil
		}
	}
}
