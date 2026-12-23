package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"birdcam-agent/sdkenc"
)

func TestClipWindow(t *testing.T) {
	defer func(u func() time.Duration, v func(a, b time.Duration) ([]sdkenc.Frame, error)) {
		uptime, bufferedVideo = u, v
	}(uptime, bufferedVideo)
	var from, to time.Duration
	bufferedVideo = func(a, b time.Duration) ([]sdkenc.Frame, error) {
		from, to = a, b
		return nil, errors.New("none")
	}
	s := time.Second
	for _, c := range []struct{ up, now, from, to time.Duration }{
		{4 * s, 9 * s, 0, 9 * s},            // motion wake with a late photo
		{100 * s, 107 * s, 98 * s, 107 * s}, // already awake
	} {
		uptime = func() time.Duration { return c.now }
		if _, err := captureClip(t.TempDir(), c.up, 2*s, 8*s); err == nil {
			t.Fatal("no error")
		}
		if from != c.from || to != c.to {
			t.Errorf("up %v: clip %v to %v", c.up, from, to)
		}
	}
}

// A clip lost to a power cut must not stop its photo.
func TestUploadWithoutItsClip(t *testing.T) {
	cloud := newFakeCloud()
	defer cloud.Close()
	cfg, sp, _ := setup(t)
	cfg.CloudURL = cloud.URL
	id := eventIDAt(time.Now())
	dir, _ := sp.NewEventDir(id)
	os.WriteFile(filepath.Join(dir, "still.jpg"), []byte("jpg"), 0o644)
	ev := &spooledEvent{Event: Event{DeviceID: cfg.DeviceID, Keyframe: &Keyframe{}, Clip: &Clip{}}}
	ev.setStart(id, time.Now())
	if err := sp.Finalize(id, ev); err != nil {
		t.Fatal(err)
	}
	sent, err := sp.uploadOne(NewClient(cfg), id)
	if err != nil {
		t.Fatal(err)
	}
	if got := cloud.events[sent]; got.Clip != nil || got.Keyframe == nil {
		t.Errorf("sent %+v", got)
	}
}

func TestUploadFullPhoto(t *testing.T) {
	for _, size := range []int{0, 7} { // empty after a power cut, or whole
		cloud := newFakeCloud()
		cfg, sp, _ := setup(t)
		cfg.CloudURL = cloud.URL
		id := eventIDAt(time.Now())
		dir, _ := sp.NewEventDir(id)
		os.WriteFile(filepath.Join(dir, "still.jpg"), []byte("jpg"), 0o644)
		os.WriteFile(filepath.Join(dir, "full.mp4"), make([]byte, size), 0o644)
		ev := &spooledEvent{Event: Event{DeviceID: cfg.DeviceID, Keyframe: &Keyframe{Full: &MediaRef{W: fullW}}}}
		ev.setStart(id, time.Now())
		if err := sp.Finalize(id, ev); err != nil {
			t.Fatal(err)
		}
		if _, err := sp.uploadOne(NewClient(cfg), id); err != nil {
			t.Fatal(err)
		}
		if got := cloud.media[filepath.Dir(ev.Keyframe.Key)+"/full.mp4"]; got != size {
			t.Errorf("uploaded %d bytes of %d", got, size)
		}
		cloud.Close()
	}
}
