package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTelemetry(t *testing.T) {
	old := mcuTool
	defer func() { mcuTool = old }()
	mcuTool = func(arg string) string { // recorded on the camera
		if arg == "--bat_status" {
			return "capacity:80 voltage:3986 bUsbCharging:1\n"
		}
		return "ssid:Some Net state:1 rssi:-39\n"
	}
	got := readTelemetry(&Config{})
	if got.BatteryMv != 3986 || got.Battery != 0.80 || !got.Charging || got.Rssi != -39 || got.UptimeS == 0 {
		t.Errorf("%+v", got)
	}
	p := filepath.Join(t.TempDir(), "t.csv")
	at := time.Date(2026, 12, 22, 18, 0, 0, 0, time.UTC)
	appendTelemetry(p, got, at)
	appendTelemetry(p, got, at)
	b, _ := os.ReadFile(p)
	if l := strings.Split(strings.TrimSpace(string(b)), "\n"); len(l) != 3 || !strings.HasSuffix(l[2], ",3986,0.80,true,-39") {
		t.Errorf("%q", l)
	}
	mcuTool = func(string) string { return "" }
	if got := readTelemetry(&Config{}); got.BatteryMv != 0 || got.Rssi != 0 {
		t.Errorf("unreadable values reported: %+v", got)
	}
}

func TestEventIDMatchesFolder(t *testing.T) {
	cfg, sp, cap := setup(t)
	captureEvent(cfg, sp, cap, "pir", 0)
	id := sp.pending()[0]
	if ev, err := sp.load(id); err != nil || ev.EventID != id {
		t.Errorf("folder %s, event %+v, %v", id, ev, err)
	}
}
