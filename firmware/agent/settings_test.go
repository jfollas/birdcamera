package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func settingsConfig(t *testing.T) *Config {
	c := &Config{SpoolDir: filepath.Join(t.TempDir(), "spool"), TriggerFile: filepath.Join(t.TempDir(), "trigger"),
		PIRSensitivity: 100, PIRCooldownS: 30, ClipS: 8, ClipSound: true}
	c.app = loadAppSettings(settingsPath(c))
	return c
}

var chosen = Settings{Rev: 3, Motion: true, Sensitivity: "low", GapS: 60, ClipS: 0, Sound: false}

func TestSettingsReplaceTheFileAndLast(t *testing.T) {
	c := settingsConfig(t)
	if got := c.Settings(); got != (Settings{Sensitivity: "high", GapS: 30, ClipS: 8, Sound: true}) {
		t.Errorf("from the file: %+v", got)
	}
	copied := *c
	if !c.app.Take(chosen) || c.app.Take(chosen) {
		t.Error("not taken exactly once")
	}
	if copied.Settings() != chosen || copied.pirNumber() != pirLevels["low"] {
		t.Error("a copy of the config does not follow")
	}
	c.app = loadAppSettings(settingsPath(c)) // after a sleep
	if c.Settings() != chosen {
		t.Errorf("after a restart: %+v", c.Settings())
	}
}

func TestSettingsRefusesNonsense(t *testing.T) {
	c := settingsConfig(t)
	for _, f := range []func(*Settings){
		func(s *Settings) { s.Rev = 0 }, func(s *Settings) { s.Sensitivity = "max" }, func(s *Settings) { s.GapS = 0 },
		func(s *Settings) { s.ClipS = 21 }, func(s *Settings) { s.ClipS = -1 }, func(s *Settings) { s.GapS = 1e6 },
	} {
		s := chosen
		f(&s)
		if c.app.Take(s) {
			t.Errorf("took %+v", s)
		}
	}
	os.WriteFile(settingsPath(c), []byte(`{"rev":3,"mot`), 0o600) // a power cut
	c.app = loadAppSettings(settingsPath(c))
	if c.Settings().Rev != 0 || c.Settings().GapS != 30 {
		t.Error("used a damaged file")
	}
}

func TestCheckInBringsAndConfirmsSettings(t *testing.T) {
	c := settingsConfig(t)
	var seen []int64
	answer := `{"ok":true,"settings":{"rev":3,"motion":true,"sensitivity":"low","gapS":60,"clipS":0,"sound":false}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			BatteryMv *int
			Settings  Settings
		}
		json.NewDecoder(r.Body).Decode(&in)
		seen = append(seen, in.Settings.Rev)
		io.WriteString(w, answer)
	}))
	defer srv.Close()
	c.CloudURL = srv.URL
	cl := NewClient(c)
	if err := checkIn(cl, c); err != nil || len(seen) != 2 || seen[0] != 0 || seen[1] != 3 || c.Settings() != chosen {
		t.Error(err, seen, c.Settings())
	}
	if checkIn(cl, c); len(seen) != 3 {
		t.Error("asked again without a change:", seen)
	}
	// An older cloud, or one with odd settings, must not stop the check-in.
	for _, answer = range []string{`{"ok":true}`, `{"ok":true,"settings":{"rev":4,"gapS":"x"}}`, `{"ok":true,"settings":{"rev":4}}`} {
		if err := checkIn(cl, c); err != nil || c.Settings() != chosen {
			t.Error(answer, err)
		}
	}
}

func TestMotionCanBeSwitchedWhileRunning(t *testing.T) {
	c := settingsConfig(t)
	a, b, d := ensurePIR, drainEvents, nextEvent
	defer func() { ensurePIR, drainEvents, nextEvent = a, b, d }()
	set := make(chan int, 9)
	ensurePIR = func(n int) error { set <- n; return nil }
	drainEvents = func() error { return nil }
	nextEvent = func() ([]byte, error) { return nil, nil }
	p := NewPIRTrigger(c)
	got := make(chan string, 1)
	go func() { s, _ := p.Wait(); got <- s }()
	time.Sleep(50 * time.Millisecond)
	if len(set) != 0 {
		t.Error("touched the sensor while motion photos are off")
	}
	on := chosen
	c.app.Take(on)
	if n := <-set; n != pirLevels["low"] {
		t.Error("sensitivity", n)
	}
	on.Rev, on.Sensitivity = 4, "high"
	c.app.Take(on)
	if n := <-set; n != pirLevels["high"] {
		t.Error("sensitivity", n)
	}
	os.WriteFile(c.TriggerFile, nil, 0o600)
	if s := <-got; s != "manual" {
		t.Error(s)
	}
}
