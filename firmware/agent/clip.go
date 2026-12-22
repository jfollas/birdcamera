package main

import (
	"errors"
	"path/filepath"
	"time"

	"birdcam-agent/mp4"
	"birdcam-agent/sdkenc"
)

const (
	maxClipS = 20 // the encoder's buffer holds about 30 s

	// A capture this soon after boot is for the visitor that woke the camera, so its clip starts
	// with the first frame, seconds before the photo.
	justBooted = 15 * time.Second
)

var bufferedVideo = sdkenc.Video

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
	b, err := mp4.Mux(frames, sdkenc.VideoW, sdkenc.VideoH)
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
