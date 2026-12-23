package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeCloud records what the agent sends and can be switched off.
type fakeCloud struct {
	sync.Mutex
	down   bool
	events map[string]Event
	media  map[string]int
	done   []string
	*httptest.Server
}

func newFakeCloud() *fakeCloud {
	f := &fakeCloud{events: map[string]Event{}, media: map[string]int{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.Lock()
		defer f.Unlock()
		if f.down {
			http.Error(w, "down", 503)
			return
		}
		switch {
		case r.URL.Path == "/v1/events":
			var ev Event
			json.NewDecoder(r.Body).Decode(&ev)
			f.events[ev.EventID] = ev
			ups := map[string]UploadTarget{"keyframe": {Method: "PUT", URL: f.URL + "/up/" + ev.Keyframe.Key}}
			if ev.Keyframe.Full != nil {
				ups["full"] = UploadTarget{Method: "PUT", URL: f.URL + "/up/" + ev.Keyframe.Full.Key}
			}
			json.NewEncoder(w).Encode(EventResponse{EventID: ev.EventID, Uploads: ups})
		case strings.HasPrefix(r.URL.Path, "/up/"):
			f.media[strings.TrimPrefix(r.URL.Path, "/up/")] = int(r.ContentLength)
		case strings.HasSuffix(r.URL.Path, "/complete"):
			f.done = append(f.done, strings.Split(r.URL.Path, "/")[3])
		}
	}))
	return f
}

func setup(t *testing.T) (*Config, *Spool, Capturer) {
	cfg := &Config{DeviceID: "feeder-01", SpoolDir: t.TempDir(), Capture: "stub"}
	sp, err := NewSpool(cfg.SpoolDir)
	if err != nil {
		t.Fatal(err)
	}
	return cfg, sp, NewStubCapturer(cfg)
}

// clockUnset makes the clock count as unset until the returned function is called.
func clockUnset(t *testing.T) func() {
	old := buildFloor
	buildFloor = time.Now().Add(time.Hour)
	t.Cleanup(func() { buildFloor = old })
	return func() { buildFloor = old }
}

func startedAt(t *testing.T, ev *Event) time.Time {
	at, err := time.Parse(isoMillis, ev.StartedAt)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func TestPhotoBeforeClockIsSetGetsItsRealTime(t *testing.T) {
	cfg, sp, cap := setup(t)
	set := clockUnset(t)
	took := time.Now()
	if err := captureEvent(cfg, sp, cap, "pir", 0); err != nil {
		t.Fatal(err)
	}
	id := sp.pending()[0]
	time.Sleep(1200 * time.Millisecond)
	set()
	ev, err := sp.load(id)
	if err != nil {
		t.Fatal(err)
	}
	if d := startedAt(t, ev).Sub(took); d < -100*time.Millisecond || d > 100*time.Millisecond {
		t.Errorf("time is off by %v", d)
	}
	if !strings.Contains(ev.Keyframe.Key, ev.EventID) {
		t.Errorf("key %s does not match event %s", ev.Keyframe.Key, ev.EventID)
	}
	again, _ := sp.load(id)
	if again.EventID != ev.EventID {
		t.Error("a retry would send a different event ID")
	}
	// A power cut while saving the correction must not cost us the photo.
	os.WriteFile(filepath.Join(sp.EventDir(id), fixedName), nil, 0o644)
	if redo, err := sp.load(id); err != nil || startedAt(t, redo).Sub(took).Abs() > 100*time.Millisecond {
		t.Errorf("did not recover from an incomplete correction: %v", err)
	}
}

func TestPhotoFromAnEarlierBootPredatesThisOne(t *testing.T) {
	cfg, sp, cap := setup(t)
	set := clockUnset(t)
	if err := captureEvent(cfg, sp, cap, "pir", 0); err != nil {
		t.Fatal(err)
	}
	set()
	old := bootID
	bootID = func() string { return "another-boot" }
	defer func() { bootID = old }()
	ev, err := sp.load(sp.pending()[0])
	if err != nil {
		t.Fatal(err)
	}
	if d := startedAt(t, ev).Sub(time.Now().Add(-uptime())); d < -time.Second || d > time.Second {
		t.Errorf("want this boot's start, off by %v", d)
	}
}

func TestOfflinePhotosUploadLaterAndDamagedOneDoesNotBlock(t *testing.T) {
	f := newFakeCloud()
	defer f.Close()
	f.down = true
	cfg, sp, cap := setup(t)
	cfg.CloudURL = f.URL

	bad := "evt_00000000000000000000000000" // sorts first
	os.MkdirAll(sp.EventDir(bad), 0o755)
	os.WriteFile(filepath.Join(sp.EventDir(bad), "event.json"), []byte(`{"eventId":`), 0o644)
	for i := 0; i < 3; i++ {
		if err := captureEvent(cfg, sp, cap, "pir", 0); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	go sp.RunUploader(NewClient(cfg), t.Logf)
	time.Sleep(200 * time.Millisecond)
	if n := len(sp.pending()); n != 3 {
		t.Fatalf("%d photos kept while offline, want 3", n)
	}
	f.Lock()
	f.down = false
	f.Unlock()
	sp.Kick()
	for i := 0; i < 50 && len(sp.pending()) > 0; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	f.Lock()
	defer f.Unlock()
	if len(f.done) != 3 || len(f.media) != 3 || len(sp.pending()) != 0 {
		t.Errorf("done=%d media=%d left=%d, want 3 3 0", len(f.done), len(f.media), len(sp.pending()))
	}
	if _, err := os.Stat(filepath.Join(cfg.SpoolDir, "bad_"+bad)); err != nil {
		t.Error("damaged event was not set aside:", err)
	}
}

func TestCleanRemovesOnlyUnfinishedCaptures(t *testing.T) {
	cfg, sp, cap := setup(t)
	if err := captureEvent(cfg, sp, cap, "pir", 0); err != nil {
		t.Fatal(err)
	}
	dir, _ := sp.NewEventDir("evt_unfinished")
	os.WriteFile(filepath.Join(dir, "still.jpg"), []byte("half"), 0o644)
	os.MkdirAll(filepath.Join(cfg.SpoolDir, "not-ours"), 0o755)
	sp.Clean(t.Logf)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("unfinished capture kept")
	}
	if _, err := os.Stat(filepath.Join(cfg.SpoolDir, "not-ours")); err != nil || len(sp.pending()) != 1 {
		t.Error("removed something it should keep")
	}
}

func TestMissingStillIsUnreadable(t *testing.T) {
	cfg, sp, cap := setup(t)
	captureEvent(cfg, sp, cap, "pir", 0)
	id := sp.pending()[0]
	os.Remove(filepath.Join(sp.EventDir(id), "still.jpg"))
	if _, err := sp.load(id); !errors.Is(err, errUnreadable) {
		t.Errorf("got %v", err)
	}
}
