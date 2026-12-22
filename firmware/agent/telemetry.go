package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

var (
	batteryRE = regexp.MustCompile(`capacity:(\d+) voltage:(\d+) bUsbCharging:(\d+)`)
	wifiRE    = regexp.MustCompile(`state:1 rssi:(-\d+)`)
)

// mcuTool runs the vendor's dev_mcu_test, returning "" if it is missing or stuck.
var mcuTool = func(arg string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "dev_mcu_test", arg).Output()
	return string(out)
}

// readTelemetry gathers the device stats sent with events and heartbeats (INTERFACES section 2
// "device"). Anything that cannot be read is left out.
func readTelemetry(cfg *Config) *Telemetry {
	t := &Telemetry{FwVersion: cfg.FwVersion, UptimeS: int64(uptime().Seconds())}
	if m := batteryRE.FindStringSubmatch(mcuTool("--bat_status")); m != nil {
		pct, _ := strconv.Atoi(m[1])
		t.Battery = float64(pct) / 100
		t.BatteryMv, _ = strconv.Atoi(m[2])
		t.Charging = m[3] == "1"
	}
	if m := wifiRE.FindStringSubmatch(mcuTool("--wifi_status")); m != nil {
		t.Rssi, _ = strconv.Atoi(m[1])
	}
	return t
}

// logTelemetry keeps a history on the card, so battery drain is recorded without Wi-Fi too.
func logTelemetry(cfg *Config, every time.Duration) {
	path := filepath.Join(filepath.Dir(cfg.SpoolDir), "telemetry.csv")
	for ; ; time.Sleep(every) {
		_ = appendTelemetry(path, readTelemetry(cfg), time.Now())
	}
}

func appendTelemetry(path string, t *Telemetry, now time.Time) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() == 0 {
		fmt.Fprintln(f, "time_utc,uptime_s,battery_mv,battery,charging,rssi")
	}
	fmt.Fprintf(f, "%s,%d,%d,%.2f,%t,%d\n", now.UTC().Format(time.RFC3339), t.UptimeS, t.BatteryMv,
		t.Battery, t.Charging, t.Rssi)
	return f.Sync()
}
