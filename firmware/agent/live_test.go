package main

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type recUploader struct {
	mu     sync.Mutex
	frames [][]byte
}

func (r *recUploader) PutLiveFrame(b []byte) error {
	r.mu.Lock()
	r.frames = append(r.frames, b)
	r.mu.Unlock()
	return nil
}
func (r *recUploader) count() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.frames) }

// stopAndWait forces the window closed and waits for the loop goroutine to exit, so a test never
// leaks a goroutine that would race the next test's shared liveSnap.
func stopAndWait(t *testing.T, lv *Live) {
	t.Helper()
	lv.mu.Lock()
	lv.until = 0
	lv.mu.Unlock()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		lv.mu.Lock()
		running := lv.running
		lv.mu.Unlock()
		if !running {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("live loop did not stop")
}

// withFastLive swaps in a quick snapshot source and a short interval for tests, and restores them.
func withFastLive(t *testing.T, snap func() ([]byte, error)) {
	t.Helper()
	origSnap, origInterval := liveSnap, liveIntervalForTest
	liveSnap = snap
	liveIntervalForTest = 5 * time.Millisecond
	t.Cleanup(func() { liveSnap = origSnap; liveIntervalForTest = origInterval })
}

func TestLiveStreamsWhileAwakeThenStops(t *testing.T) {
	withFastLive(t, func() ([]byte, error) { return []byte{0xFF, 0xD8, 0x00}, nil })
	up := &recUploader{}
	lv := NewLive(up, true)

	lv.Wake(60 * time.Millisecond)
	// let it run a bit while the window is open
	time.Sleep(40 * time.Millisecond)
	if up.count() == 0 {
		t.Fatal("no frames uploaded while awake")
	}
	// after the window closes, uploading must stop
	time.Sleep(80 * time.Millisecond)
	n := up.count()
	time.Sleep(60 * time.Millisecond)
	if up.count() != n {
		t.Errorf("kept uploading after the window closed: %d then %d", n, up.count())
	}
	stopAndWait(t, lv)
}

func TestLiveWakeExtendsWindow(t *testing.T) {
	withFastLive(t, func() ([]byte, error) { return []byte{0xFF, 0xD8}, nil })
	up := &recUploader{}
	lv := NewLive(up, true)
	lv.Wake(30 * time.Millisecond)
	time.Sleep(10 * time.Millisecond)
	lv.Wake(60 * time.Millisecond) // extend before the first window lapses
	time.Sleep(50 * time.Millisecond)
	// still within the extended window -> should still be running (not stopped at 30ms)
	lv.mu.Lock()
	running := lv.running
	lv.mu.Unlock()
	if !running {
		t.Error("extend did not keep the stream running")
	}
	stopAndWait(t, lv)
}

func TestLiveDisabledIsNoop(t *testing.T) {
	var snapped atomic.Int32
	withFastLive(t, func() ([]byte, error) { snapped.Add(1); return nil, errors.New("x") })
	lv := NewLive(&recUploader{}, false) // capture=="stub" -> disabled
	lv.Wake(50 * time.Millisecond)
	time.Sleep(30 * time.Millisecond)
	if snapped.Load() != 0 {
		t.Error("disabled Live still took snapshots")
	}
}
