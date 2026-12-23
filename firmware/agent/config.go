package main

import (
	"bufio"
	"os"
	"strconv"
	"strings"

	"birdcam-agent/mcu"
)

// Config is loaded from a key=value file (default /config/birdcam.conf) with env overrides.
// Example file:
//
//	device_id   = feeder-01
//	token       = <device bearer token from the cloud TOKENS KV>
//	cloud_url   = https://birdcam-cloud.<subdomain>.workers.dev
//	spool_dir   = /mnt/sd/birdcam/spool
//	fw_version  = bc-fw-0.3.1
//	heartbeat_s = 300
//	preroll_ms  = 2000
type Config struct {
	DeviceID       string
	Token          string
	CloudURL       string
	SpoolDir       string
	FwVersion      string
	HeartbeatS     int
	PreRollMs      int
	ConfThresh     float64
	Capture        string // "sdk" (real stills via sdkencode) or "stub"
	PIR            bool   // motion sensor takes photos
	PIRSensitivity int
	PIRCooldownS   int
	ClipS          int    // seconds of video to keep with each photo; 0 = none
	ClipSound      bool   // record the microphone in clips
	Link           bool   // hold a cloud WebSocket while awake, for live-view wake (link.go)
	Sleep          bool   // sleep between visits; see sleep.go
	CheckinS       int    // longest sleep: wake this often to check in
	WakeURL        string // wake server for the Wi-Fi chip while asleep; "" = no remote wake (chipwake.go)
	WakeToken      string // its login; not the cloud token, as it is sent unencrypted
	AwakeS         int    // stay up this long after a power-on, button or USB wake
	TriggerFile    string // stub capture: touch this to fire an event
	SampleStill    string // stub capture: still source
	SampleClip     string // stub capture: clip source

	app *appSettings // from the web app; these replace some of the above (settings.go)
}

func MustLoadConfig() *Config {
	path := envOr("BIRDCAM_CONF", "/config/birdcam.conf")
	c := &Config{
		SpoolDir:       "/mnt/sd/birdcam/spool",
		FwVersion:      "bc-fw-0.3.1",
		HeartbeatS:     300,
		PreRollMs:      2000,
		ConfThresh:     0.60,
		Capture:        "sdk",
		PIRSensitivity: 100, // the vendor's value for this camera
		PIRCooldownS:   30,
		ClipS:          8,
		ClipSound:      true,
		Link:           true,
		CheckinS:       3600,
		AwakeS:         300,
		TriggerFile:    "/tmp/birdcam.trigger",
	}
	if f, err := os.Open(path); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			v = strings.TrimSpace(v)
			if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
				v = v[1 : len(v)-1]
			}
			c.set(strings.TrimSpace(k), v)
		}
	}
	// env overrides (handy for dev on a workstation)
	for _, k := range []string{"device_id", "token", "cloud_url", "spool_dir", "fw_version",
		"heartbeat_s", "preroll_ms", "capture", "pir", "pir_sensitivity", "pir_cooldown_s", "clip_s", "clip_sound", "link", "sleep", "checkin_s", "awake_s", "wake_url", "wake_token", "trigger_file", "sample_still", "sample_clip"} {
		if v, ok := os.LookupEnv("BIRDCAM_" + strings.ToUpper(k)); ok {
			c.set(k, v)
		}
	}
	c.app = loadAppSettings(settingsPath(c))
	return c
}

func (c *Config) set(k, v string) {
	switch k {
	case "device_id":
		c.DeviceID = v
	case "token":
		c.Token = v
	case "cloud_url":
		c.CloudURL = strings.TrimRight(v, "/")
	case "spool_dir":
		c.SpoolDir = v
	case "fw_version":
		c.FwVersion = v
	case "heartbeat_s":
		c.HeartbeatS = atoiOr(v, c.HeartbeatS)
	case "preroll_ms":
		c.PreRollMs = atoiOr(v, c.PreRollMs)
	case "capture":
		c.Capture = v
	case "pir":
		c.PIR = v == "on"
	case "pir_sensitivity":
		if n := atoiOr(v, 0); n >= 1 && n <= mcu.MaxPIRSensitivity {
			c.PIRSensitivity = n
		}
	case "pir_cooldown_s":
		c.PIRCooldownS = atoiOr(v, c.PIRCooldownS)
	case "clip_s":
		if n := atoiOr(v, -1); n >= 0 && n <= maxClipS {
			c.ClipS = n
		}
	case "clip_sound":
		c.ClipSound = v != "off"
	case "link":
		c.Link = v != "off"
	case "sleep":
		c.Sleep = v == "on"
	case "checkin_s":
		if n := atoiOr(v, 0); n >= 60 && n <= maxCheckinS { // a typo must not make it wake constantly
			c.CheckinS = n
		}
	case "awake_s":
		c.AwakeS = atoiOr(v, c.AwakeS)
	case "wake_url":
		c.WakeURL = v
	case "wake_token":
		c.WakeToken = v
	case "trigger_file":
		c.TriggerFile = v
	case "sample_still":
		c.SampleStill = v
	case "sample_clip":
		c.SampleClip = v
	}
}

func (c *Config) ApplyRemote(rc *RemoteConfig) {
	if rc.HeartbeatSeconds > 0 {
		c.HeartbeatS = rc.HeartbeatSeconds
	}
	if rc.PreRollMs > 0 {
		c.PreRollMs = rc.PreRollMs
	}
	if rc.ConfidenceThreshold > 0 {
		c.ConfThresh = rc.ConfidenceThreshold
	}
}

func envOr(k, def string) string {
	if v, ok := os.LookupEnv(k); ok {
		return v
	}
	return def
}
func atoiOr(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return def
}
