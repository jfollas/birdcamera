package main

import (
	"log"
	"sync"
	"time"

	"birdcam-agent/sdkenc"
)

// Live view: while a cloud wake window is open (see link.go), grab a small JPEG about once a second
// and push it to the cloud as the latest frame (INTERFACES §6a). It is a near-live snapshot feed,
// not a video stream. The frames come from the same vendor encoder the stills do; sdkenc's shared
// mutex serialises us against event captures, so at worst a frame here is skipped while a photo is
// taken.

const liveW, liveH = 640, 360

// liveSnap returns one live-size JPEG, and liveIntervalForTest is the gap between frames (~1 fps).
// Both are vars so tests can replace them.
var (
	liveSnap            = func() ([]byte, error) { return sdkenc.Snapshot(liveW, liveH, sdkenc.MinTimeout) }
	liveIntervalForTest = 1 * time.Second
)

type liveUploader interface {
	PutLiveFrame([]byte) error
}

// Live streams snapshots for as long as its window (extended by Wake) is open.
type Live struct {
	up      liveUploader
	enabled bool

	mu      sync.Mutex
	until   time.Duration // uptime deadline
	running bool
}

func NewLive(up liveUploader, enabled bool) *Live {
	return &Live{up: up, enabled: enabled}
}

// Wake opens or extends the live window by d and starts the loop if it is not already running.
func (lv *Live) Wake(d time.Duration) {
	if lv == nil || !lv.enabled || lv.up == nil {
		return
	}
	lv.mu.Lock()
	if end := uptime() + d; end > lv.until {
		lv.until = end
	}
	start := !lv.running
	if start {
		lv.running = true
	}
	lv.mu.Unlock()
	if start {
		go lv.run()
	}
}

func (lv *Live) run() {
	log.Printf("live: streaming snapshots")
	sent, failed := 0, 0
	for {
		lv.mu.Lock()
		if uptime() >= lv.until { // window closed; flip running under the same lock as the stop test
			lv.running = false
			lv.mu.Unlock()
			break
		}
		lv.mu.Unlock()

		if jpg, err := liveSnap(); err != nil {
			if failed++; failed <= 3 {
				log.Printf("live: snapshot: %v", err)
			}
		} else if err := lv.up.PutLiveFrame(jpg); err != nil {
			if failed++; failed <= 3 {
				log.Printf("live: upload: %v", err)
			}
		} else {
			sent++
		}
		time.Sleep(liveIntervalForTest)
	}
	log.Printf("live: stopped after %d frames", sent)
}
