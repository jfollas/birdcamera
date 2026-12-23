package main

import (
	"errors"
	"log"
	"path/filepath"
	"sync"
	"time"

	"birdcam-agent/mp4"
	"birdcam-agent/sdkenc"
)

// sdkencode's snapshots are enlarged from 640x360, so for a visit's photo we also take a key frame of
// its large stream, which can have the sensor's full 2304x1296. The camera has no tool to turn it into
// a JPEG; it is sent as a one-picture MP4 and the cloud converts it (INTERFACES §4).
const (
	fullW, fullH = 2304, 1296
	fullKbps     = 4000
	fullFps      = 15
	fullGop      = 30
	fullWait     = 5 * time.Second
)

// large is the encoder's large stream. Live view in HD and visit photos want it in different sizes, and
// live view goes first: a photo taken meanwhile gets the HD size.
var large struct {
	sync.Mutex
	hd int // live streams that use it
}

var (
	setLarge    = func(f sdkenc.Format) error { return sdkenc.SetFormat(sdkenc.Main, f) }
	followLarge = func() (videoSource, error) { return sdkenc.Follow(sdkenc.Main) }
)

type hdSource struct {
	videoSource
	once sync.Once
}

func (s *hdSource) Close() {
	s.once.Do(func() {
		s.videoSource.Close()
		large.Lock()
		large.hd--
		large.Unlock()
	})
}

// openHD starts the large stream for live view. It then runs until the camera sleeps.
func openHD() (videoSource, error) {
	large.Lock()
	defer large.Unlock()
	if err := setLarge(sdkenc.Format{W: hdW, H: hdH, Kbps: hdKbps, Fps: 15, Gop: 30}); err != nil {
		return nil, err
	}
	v, err := followLarge()
	if err != nil {
		return nil, err
	}
	large.hd++
	return &hdSource{videoSource: v}, nil
}

// captureFull writes full.mp4. Setting the format makes a key frame at once, so the picture is from about
// 0.1 s after the call.
func captureFull(dir string) (*MediaRef, error) {
	large.Lock() // until the picture is there, so that its size stays
	defer large.Unlock()
	since := uptime()
	w, h := hdW, hdH
	if large.hd == 0 {
		w, h = fullW, fullH
		if err := setLarge(sdkenc.Format{W: w, H: h, Kbps: fullKbps, Fps: fullFps, Gop: fullGop}); err != nil {
			return nil, err
		}
	}
	v, err := followLarge()
	if err != nil {
		return nil, err
	}
	defer v.Close()
	f, err := keyFrameAfter(v, since)
	if err != nil {
		return nil, err
	}
	b, err := mp4.Mux([]sdkenc.Frame{f}, w, h, nil)
	if err != nil {
		return nil, err
	}
	if err := writeFileSync(filepath.Join(dir, "full.mp4"), b); err != nil {
		return nil, err
	}
	log.Printf("photo: %dx%d from %d ms after the request, %d bytes", w, h, (f.At - since).Milliseconds(), len(b))
	return &MediaRef{W: w, H: h, Bytes: int64(len(b))}, nil
}

func keyFrameAfter(v videoSource, since time.Duration) (sdkenc.Frame, error) {
	for end := time.Now().Add(fullWait); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		fs, err := v.Next()
		if err != nil {
			return sdkenc.Frame{}, err
		}
		for _, f := range fs {
			if f.Key && f.At > since {
				return f, nil
			}
		}
	}
	return sdkenc.Frame{}, errors.New("no large pictures came")
}
