package main

import (
	"log"
	"os"
	"time"

	"birdcam-agent/mcu"
)

// PIRTrigger waits for motion from the PIR sensor, or for the manual trigger file.
// Motion within the cooldown after a capture is dropped, so one visit is not many photos.
type PIRTrigger struct {
	file     string
	cooldown time.Duration
	last     time.Time
	sens     int
	armed    bool
}

func NewPIRTrigger(cfg *Config) *PIRTrigger {
	return &PIRTrigger{file: cfg.TriggerFile, sens: cfg.PIRSensitivity, cooldown: time.Duration(cfg.PIRCooldownS) * time.Second}
}

func (p *PIRTrigger) Wait() (string, error) {
	if !p.armed { // retried by the caller, as the vendor's daemon may still be starting
		if err := mcu.EnsurePIR(p.sens); err != nil {
			return "", err
		}
		p.armed = true
	}
	// Motion queued during startup or the last capture and upload is old news.
	if err := mcu.DrainEvents(); err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(p.file); err == nil {
			_ = os.Remove(p.file)
			return "manual", nil
		}
		ev, err := mcu.NextEvent()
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
		if p.last.IsZero() || time.Since(p.last) >= p.cooldown {
			p.last = time.Now()
			return "pir", nil
		}
	}
}
