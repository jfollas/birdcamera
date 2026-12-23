package main

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"log"
	"path/filepath"
	"sort"
	"time"

	"birdcam-agent/sdkenc"
)

const (
	snapW, snapH = 1280, 720 // sdkencode's maximum
	burstFrames  = 3
	snapTimeout  = sdkenc.MinTimeout
	burstTimeout = 10 * time.Second
)

var snapshot = sdkenc.Snapshot

// SDKCapturer takes stills and clips from the vendor's running sdkencode (see sdkenc).
type SDKCapturer struct {
	*StubCapturer
}

func (s *SDKCapturer) Capture(dir string, preRollMs int) (*Keyframe, *Clip, error) {
	up := uptime()
	full, fullErr := captureFull(dir)
	if fullErr != nil {
		log.Printf("photo: no full size: %v", fullErr)
	}
	kf, err := captureStill(dir) // in case the cloud cannot use the other
	if kf != nil {
		kf.Full = full
	}
	clipS := s.cfg.Settings().ClipS
	if err != nil || clipS == 0 {
		return kf, nil, err
	}
	clip, err := captureClip(dir, up, time.Duration(preRollMs)*time.Millisecond, time.Duration(clipS)*time.Second)
	if err != nil {
		log.Printf("clip: %v (keeping the photo)", err)
	}
	return kf, clip, nil
}

func captureStill(dir string) (*Keyframe, error) {
	start := time.Now()
	var frames [][]byte
	var first time.Duration
	var lastErr error
	failed := 0
	for len(frames) < burstFrames && time.Since(start) < burstTimeout {
		jpg, err := snapshot(snapW, snapH, snapTimeout)
		if err == nil {
			err = checkSize(jpg)
		}
		if err != nil {
			lastErr = err
			if failed++; failed <= 3 {
				log.Printf("photo: attempt failed after %d ms: %v", time.Since(start).Milliseconds(), err)
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if len(frames) == 0 {
			first = time.Since(start)
		}
		if frames = append(frames, jpg); len(frames) < burstFrames {
			time.Sleep(200 * time.Millisecond)
		}
	}
	// At fixed JPEG quality, the largest frame of a burst has the most detail.
	sort.SliceStable(frames, func(i, j int) bool { return len(frames[i]) > len(frames[j]) })
	for _, jpg := range frames {
		if striped(jpg) {
			failed++
			lastErr = errors.New("snapshot is striped")
			continue
		}
		if err := writeFileSync(filepath.Join(dir, "still.jpg"), jpg); err != nil {
			return nil, err
		}
		log.Printf("photo: first good frame after %d ms, %d bad", first.Milliseconds(), failed)
		return &Keyframe{MediaRef: MediaRef{W: snapW, H: snapH, Bytes: int64(len(jpg))}}, nil
	}
	return nil, lastErr
}

// After a motion wake sdkencode also takes 640x360 snapshots of its own. The lock in sdkenc keeps
// them apart from ours. If that ever fails, one can come back in place of ours or as a frame read at
// the wrong width, so check.

func checkSize(jpg []byte) error {
	c, err := jpeg.DecodeConfig(bytes.NewReader(jpg))
	if err != nil {
		return err
	}
	if c.Width != snapW || c.Height != snapH {
		return errors.New("snapshot has the wrong size")
	}
	return nil
}

// striped reports whether a frame was read at the wrong width, or cannot be decoded. Such a frame
// has unrelated neighbouring rows but similar rows two apart; in a real picture, nearer is closer.
func striped(jpg []byte) bool {
	img, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		return true
	}
	im, ok := img.(*image.YCbCr)
	if !ok {
		return false
	}
	var next, second int
	b := im.Bounds()
	for y := b.Min.Y; y+2 < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x += 16 {
			v := int(im.Y[im.YOffset(x, y)])
			next += abs(v - int(im.Y[im.YOffset(x, y+1)]))
			second += abs(v - int(im.Y[im.YOffset(x, y+2)]))
		}
	}
	return next > 2*second && next > 0
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
