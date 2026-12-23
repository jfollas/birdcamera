package main

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"birdcam-agent/mic"
	"birdcam-agent/sdkenc"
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

type fakePush struct {
	in     chan string
	closed chan struct{}
	once   sync.Once
	mu     sync.Mutex
	out    [][]byte
}

func (p *fakePush) WriteBinary(b []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.out = append(p.out, b)
	return nil
}
func (p *fakePush) WriteText([]byte) error          { return nil }
func (p *fakePush) SetReadDeadline(time.Time) error { return nil }
func (p *fakePush) Close() error                    { p.once.Do(func() { close(p.closed) }); return nil }
func (p *fakePush) Read() ([]byte, error) {
	select {
	case s := <-p.in:
		return []byte(s), nil
	case <-p.closed:
		return nil, errors.New("closed")
	}
}
func (p *fakePush) kinds() (video, sound int, first []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, b := range p.out {
		if b[0] == msgVideo {
			video++
		} else {
			sound++
		}
	}
	if len(p.out) > 0 {
		first = p.out[0]
	}
	return
}

type fakeVideo struct {
	at     time.Duration
	closed *atomic.Int32
}

func (v *fakeVideo) Close() { v.closed.Add(1) }
func (v *fakeVideo) Next() ([]sdkenc.Frame, error) {
	v.at += 25 * time.Millisecond
	return []sdkenc.Frame{{Key: true, At: v.at, Data: []byte{0, 0, 0, 1, 0x67}}}, nil
}

func TestLiveSendsVideoOnlyWhileWatched(t *testing.T) {
	withFastLive(t, func() ([]byte, error) { return []byte{0xFF, 0xD8}, nil })
	var closed atomic.Int32
	v := &fakeVideo{at: 0x01020304 * time.Millisecond, closed: &closed}
	f0, l0, s0 := followVideo, latestSound, bufferedSound
	followVideo = func() (videoSource, error) { return v, nil }
	latestSound = func() time.Duration { return v.at }
	bufferedSound = func(a, b time.Duration) []int16 { return make([]int16, int((b-a)*mic.Rate/time.Second)) }
	defer func() { followVideo, latestSound, bufferedSound = f0, l0, s0 }()

	up, p := &recUploader{}, &fakePush{in: make(chan string, 4), closed: make(chan struct{})}
	lv := NewLive(up, true)
	lv.dial = func() (pushConn, error) { return p, nil }
	lv.Wake(time.Minute)
	time.Sleep(100 * time.Millisecond)
	if n, _, _ := p.kinds(); n != 0 || up.count() == 0 {
		t.Fatalf("nobody watches: %d video frames, %d pictures", n, up.count())
	}
	p.in <- `{"t":"viewers","n":1}`
	time.Sleep(150 * time.Millisecond)
	pictures := up.count()
	time.Sleep(500 * time.Millisecond)
	video, sound, first := p.kinds()
	if video < 10 || sound < 1 || up.count() != pictures {
		t.Fatalf("watched: %d video, %d sound, %d more pictures", video, sound, up.count()-pictures)
	}
	if want := []byte{1, 1, 1, 2, 3, 4 + 25, 0, 0, 0, 1, 0x67}; string(first) != string(want) {
		t.Fatalf("message %v, want %v", first, want)
	}
	p.in <- `{"t":"viewers","n":0}`
	time.Sleep(100 * time.Millisecond)
	video, _, _ = p.kinds()
	time.Sleep(100 * time.Millisecond)
	if n, _, _ := p.kinds(); n != video || closed.Load() != 1 || up.count() == pictures {
		t.Fatalf("after the last viewer left: %d more video frames", n-video)
	}
	stopAndWait(t, lv)
}

// tickVideo gives a frame every 25 ms, with a key frame every 200 ms, until it is told to stop.
type tickVideo struct {
	at     time.Duration
	mark   byte
	silent *atomic.Bool
	closed *atomic.Int32
}

func (v *tickVideo) Close() { v.closed.Add(1) }
func (v *tickVideo) Next() ([]sdkenc.Frame, error) {
	if v.silent.Load() {
		return nil, nil
	}
	if v.at == 0 { // the real one starts at a key frame, too
		v.at = uptime().Truncate(200*time.Millisecond) - 25*time.Millisecond
	}
	v.at += 25 * time.Millisecond
	return []sdkenc.Frame{{Key: v.at%(200*time.Millisecond) == 0, At: v.at, Data: []byte{v.mark}}}, nil
}

func TestLiveChangesToLargePicturesAndBack(t *testing.T) {
	withFastLive(t, func() ([]byte, error) { return []byte{0xFF, 0xD8}, nil })
	var closed atomic.Int32
	var ok, silent atomic.Bool
	f0, h0, l0, s0 := followVideo, followHD, latestSound, hdSilence
	followVideo = func() (videoSource, error) { return &tickVideo{mark: 1, silent: &ok, closed: &closed}, nil }
	followHD = func() (videoSource, error) {
		time.Sleep(50 * time.Millisecond)
		return &tickVideo{mark: 2, silent: &silent, closed: &closed}, nil
	}
	latestSound = func() time.Duration { return 0 }
	hdSilence = 200 * time.Millisecond
	defer func() { followVideo, followHD, latestSound, hdSilence = f0, h0, l0, s0 }()

	p := &fakePush{in: make(chan string, 4), closed: make(chan struct{})}
	lv := NewLive(&recUploader{}, true)
	lv.dial = func() (pushConn, error) { return p, nil }
	lv.Wake(time.Minute)
	defer stopAndWait(t, lv)
	// last says which stream the newest frame is from, after checking that each change was at a key frame.
	last := func() byte {
		p.mu.Lock()
		defer p.mu.Unlock()
		for i := 1; i < len(p.out); i++ {
			if p.out[i][6] != p.out[i-1][6] && p.out[i][1] != 1 {
				t.Error("changed to a frame that is not a key frame")
			}
		}
		if len(p.out) == 0 {
			return 0
		}
		return p.out[len(p.out)-1][6]
	}
	for _, x := range []struct {
		say  string
		want byte
	}{{`{"t":"viewers","n":1}`, 1}, {`{"t":"viewers","n":1,"hd":true}`, 2}, {`{"t":"viewers","n":1,"hd":false}`, 1}, {`{"t":"viewers","n":1,"hd":true}`, 2}} {
		p.in <- x.say
		time.Sleep(700 * time.Millisecond)
		if got := last(); got != x.want {
			t.Fatalf("after %s: stream %d", x.say, got)
		}
	}
	silent.Store(true) // the large stream dies
	time.Sleep(600 * time.Millisecond)
	if got := last(); got != 1 {
		t.Fatalf("large stream silent: stream %d", got)
	}
}
