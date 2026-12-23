package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sleeperFor(t *testing.T, reason string) *Sleeper {
	t.Helper()
	cfg, sp, _ := setup(t)
	cfg.SpoolDir = filepath.Join(cfg.SpoolDir, "spool")
	cfg.Sleep, cfg.PIR, cfg.PIRCooldownS, cfg.CheckinS, cfg.AwakeS = true, true, 30, 3600, 300
	d := t.TempDir()
	o1, o2, o3 := wakeReasonFile, wakeDoneFile, sleepFile
	t.Cleanup(func() { wakeReasonFile, wakeDoneFile, sleepFile = o1, o2, o3 })
	wakeReasonFile, wakeDoneFile, sleepFile = d+"/type", d+"/done", d+"/sleep"
	os.WriteFile(wakeReasonFile, []byte(reason+"\n"), 0o600)
	z := NewSleeper(cfg, sp)
	z.active = 2 * time.Second
	return z
}

func TestShouldSleep(t *testing.T) {
	for _, c := range []struct {
		name, reason string
		up           int
		checkedIn    bool
		pending      int
		want         bool
	}{
		{"motion, all sent", "0", 8, true, 0, true},
		{"motion, photo not sent yet", "0", 8, true, 1, false},
		{"motion, not checked in yet", "0", 8, false, 0, false},
		{"timer, all sent", "6", 8, true, 0, true},
		{"no Wi-Fi: keeps the photo and gives up", "0", 62, false, 1, true},
		{"no Wi-Fi: still trying", "0", 61, false, 1, false},
		{"power on: time to connect", "8", 299, true, 0, false},
		{"power on: then sleeps", "8", 300, true, 0, true},
		{"USB", "5", 299, true, 0, false},
		{"button", "2", 299, true, 0, false},
		{"remote: time for the cloud to say why", "23", 44, true, 0, false},
		{"remote: nobody watching", "23", 45, true, 0, true},
		{"remote, other number", "1", 44, true, 0, false},
		{"unknown reason", "", 299, true, 0, false},
	} {
		z := sleeperFor(t, c.reason)
		z.checkedIn = c.checkedIn
		if got := z.shouldSleep(time.Duration(c.up)*time.Second, c.pending); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestWakePhotoOncePerWakeAndCooldown(t *testing.T) {
	z := sleeperFor(t, "0")
	if !z.WantsWakePhoto() {
		t.Error("motion wake took no photo")
	}
	if NewSleeper(z.cfg, z.spool).WantsWakePhoto() {
		t.Error("an agent restart repeated the wake photo")
	}
	z.savePhotoTime(time.Now().Add(-10 * time.Second))
	if z.WantsWakePhoto() {
		t.Error("cooldown ignored after a sleep")
	}
	z.savePhotoTime(time.Now().Add(-40 * time.Second))
	if !z.WantsWakePhoto() {
		t.Error("cooldown never ends")
	}
	z.cfg.PIR = false
	if z.WantsWakePhoto() {
		t.Error("took a photo with motion photos off")
	}
	if z := sleeperFor(t, "6"); z.WantsWakePhoto() {
		t.Error("timer wake took a photo")
	}
}

func TestSleepWaitsForCaptureAndLeavesTheWakeTime(t *testing.T) {
	z := sleeperFor(t, "6")
	z.cfg.PIR = false
	fakeChip(t)
	defer func(o func(uint32) error) { setAlarm = o }(setAlarm)
	setAlarm = func(uint32) error { return nil }
	defer func(o func() time.Duration, tcp string) { uptime, procNetTCP, exit = o, tcp, os.Exit }(uptime, procNetTCP)
	procNetTCP = "/nonexistent"
	// The fake exit parks the sleeper, as the real one never returns.
	exited := make(chan int, 1)
	exit = func(code int) { exited <- code; select {} }
	z.CheckedIn()
	busy, done := make(chan bool), make(chan bool)
	go z.Capture(func() error { close(busy); <-done; return nil })
	<-busy
	go z.Run()
	select {
	case <-exited:
		t.Fatal("slept during a capture")
	case <-time.After(1200 * time.Millisecond):
	}
	close(done)
	select {
	case code := <-exited:
		if code != sleepExit {
			t.Errorf("exit code %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("never slept")
	}
	if b, _ := os.ReadFile(sleepFile); strings.TrimSpace(string(b)) != "3600" {
		t.Errorf("wake time %q", b)
	}
}

func TestRemoteShellKeepsItAwake(t *testing.T) {
	listening := "   0: 00000000:0016 00000000:0000 0A 00000000:00000000\n" // recorded on the camera
	if remoteShell(listening) {
		t.Error("a listening port counted as a connection")
	}
	if !remoteShell(listening + "   2: E9FBA8C0:0016 7DFBA8C0:B529 01 000000E0:00000000\n") {
		t.Error("an SSH session was missed")
	}
}
