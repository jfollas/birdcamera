package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync/atomic"
)

// Settings can be changed in the web app. They come with the answer to a check-in and are kept on the
// card, so they also hold without a network. Once there are any, they replace the same values in
// birdcam.txt (pir, pir_sensitivity, pir_cooldown_s, clip_s, clip_sound).
type Settings struct {
	Rev         int64  `json:"rev"` // the cloud's version of them; 0 = from birdcam.txt
	Motion      bool   `json:"motion"`
	Sensitivity string `json:"sensitivity"` // a key of pirLevels, or "" for some other number
	GapS        int    `json:"gapS"`        // least time between motion photos
	ClipS       int    `json:"clipS"`       // 0 = no clip
	Sound       bool   `json:"sound"`       // in clips and live view
}

// pirLevels are the sensor's numbers. Whether a larger one is more sensitive differs between the vendor's
// models, and this one is not in its list. The web app hides the choice, because the number made no
// difference (cmd/pirlevels, 2026-12-23, a person stepping from side to side a few feet away): 12 events
// in 20 s at 10, 11 at 40, 9 at 70 and 13 at 100. A small bird may be another matter.
var pirLevels = map[string]int{"low": 40, "medium": 70, "high": 100}

func (s *Settings) check() error {
	switch {
	case s.Rev < 1:
		return errors.New("no version")
	case pirLevels[s.Sensitivity] == 0:
		return fmt.Errorf("sensitivity %q", s.Sensitivity)
	case s.GapS < 5 || s.GapS > 3600:
		return fmt.Errorf("gapS %d", s.GapS)
	case s.ClipS < 0 || s.ClipS > maxClipS:
		return fmt.Errorf("clipS %d", s.ClipS)
	}
	return nil
}

// appSettings holds what the web app last sent. Copies of a Config share it.
type appSettings struct {
	path string
	cur  atomic.Pointer[Settings]
	kick chan struct{} // the cloud says there are new ones
}

func loadAppSettings(path string) *appSettings {
	a := &appSettings{path: path, kick: make(chan struct{}, 1)}
	b, err := os.ReadFile(path)
	if err != nil {
		return a
	}
	var s Settings
	if err = json.Unmarshal(b, &s); err == nil {
		err = s.check()
	}
	if err != nil {
		log.Printf("settings: %v; using birdcam.txt until the next check-in", err)
		return a
	}
	a.cur.Store(&s)
	return a
}

// Take uses and stores settings from the cloud. It reports whether anything changed.
func (a *appSettings) Take(s Settings) bool {
	if a == nil {
		return false
	}
	if old := a.cur.Load(); old != nil && *old == s {
		return false
	}
	if err := s.check(); err != nil {
		log.Printf("settings: refused: %v", err)
		return false
	}
	b, _ := json.Marshal(s)
	if err := writeFileSync(a.path, b); err != nil {
		log.Printf("settings: not stored: %v", err) // they hold until the camera sleeps, then come again
	}
	a.cur.Store(&s)
	log.Printf("settings: %s", b)
	return true
}

func (a *appSettings) Kick() {
	if a == nil {
		return
	}
	select {
	case a.kick <- struct{}{}:
	default:
	}
}

func settingsPath(c *Config) string { return filepath.Join(filepath.Dir(c.SpoolDir), "settings.json") }

// Settings are the ones in force now.
func (c *Config) Settings() Settings {
	if c.app != nil {
		if s := c.app.cur.Load(); s != nil {
			return *s
		}
	}
	s := Settings{Motion: c.PIR, GapS: c.PIRCooldownS, ClipS: c.ClipS, Sound: c.ClipSound}
	for k, v := range pirLevels {
		if v == c.PIRSensitivity {
			s.Sensitivity = k
		}
	}
	return s
}

// pirNumber is the sensitivity in the sensor's own numbers.
func (c *Config) pirNumber() int {
	if v := pirLevels[c.Settings().Sensitivity]; v != 0 {
		return v
	}
	return c.PIRSensitivity
}
