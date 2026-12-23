package main

import (
	"errors"
	"log"
	"path/filepath"
	"time"

	"birdcam-agent/mic"
	"birdcam-agent/mp4"
	"birdcam-agent/sdkenc"
)

const (
	maxClipS = 20 // the encoder's buffer holds about 30 s

	// A capture this soon after boot is for the visitor that woke the camera, so its clip starts
	// with the first frame, seconds before the photo.
	justBooted = 15 * time.Second
)

var (
	bufferedVideo = sdkenc.Video
	bufferedSound = func(from, to time.Duration) []int16 { return nil } // set by startSound
	latestSound   = func() time.Duration { return 0 }                   // same
)

const micPipe = "/tmp/birdcam.mic" // also in device/app.sh

// startSound keeps the microphone's latest sound for clips and live view. Without it they are silent.
func startSound(cfg *Config) {
	if cfg.Capture == "stub" {
		return
	}
	r := mic.New((maxClipS + 8) * time.Second)
	bufferedSound = func(from, to time.Duration) []int16 {
		if !cfg.Settings().Sound {
			return nil
		}
		return r.Between(from, to)
	}
	latestSound = r.Latest
	go func() {
		for !cfg.Settings().Sound { // do not even listen until it is switched on
			time.Sleep(time.Second)
		}
		// micrec has been recording since before the SD card was up. Without it, start now.
		log.Printf("sound: %v; recording from now", r.RunPipe(micPipe))
		log.Printf("no sound: %v", r.Run(uptime))
	}()
}

// captureClip saves the video around a photo requested at uptime up. It waits until the clip's
// last frame has been recorded.
func captureClip(dir string, up, preRoll, length time.Duration) (*Clip, error) {
	from := up - preRoll
	if from < 0 || up < justBooted {
		from = 0
	}
	to := from + length
	if now := uptime(); to < now {
		to = now // the photo took a while; include it
	} else {
		time.Sleep(to - now + 200*time.Millisecond)
	}
	frames, err := bufferedVideo(from, to)
	if err != nil {
		return nil, err
	}
	if len(frames) < 2 {
		return nil, errors.New("not enough video")
	}
	var sound *mp4.Sound
	if x := bufferedSound(frames[0].At, frames[len(frames)-1].At+time.Second/15); x != nil {
		mic.Boost(x)
		sound = &mp4.Sound{Rate: mic.Rate, Samples: x}
	}
	b, err := mp4.Mux(frames, sdkenc.VideoW, sdkenc.VideoH, sound)
	if err != nil {
		return nil, err
	}
	if err := writeFileSync(filepath.Join(dir, "clip.mp4"), b); err != nil {
		return nil, err
	}
	first, last := frames[0].At, frames[len(frames)-1].At
	c := &Clip{MediaRef: MediaRef{W: sdkenc.VideoW, H: sdkenc.VideoH, Bytes: int64(len(b))}, Codec: "h264"}
	if d := last - first; d > 0 {
		c.Fps = int((time.Duration(len(frames)-1)*time.Second + d/2) / d)
	}
	if first < up {
		c.PreRollMs = int((up - first).Milliseconds())
	}
	return c, nil
}
