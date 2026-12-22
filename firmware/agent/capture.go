package main

import (
	"io"
	"os"
	"path/filepath"
	"time"
)

// Capturer abstracts how an event is detected and how media is produced. The real
// implementation must hook the camera pipeline; the stub lets the whole upload path be
// tested end-to-end before that exists.
type Capturer interface {
	// Wait blocks until an event should be captured, returning the trigger kind
	// (motion_zone|pir|manual|schedule — INTERFACES §2).
	Wait() (trigger string, err error)
	// Capture writes still.jpg and clip.mp4 into dir and returns their media refs.
	Capture(dir string, preRollMs int) (*Keyframe, *Clip, error)
}

// StubCapturer: Wait() fires when TriggerFile is touched (e.g. `touch /tmp/birdcam.trigger`
// over SSH), and Capture() copies configured sample files (or writes tiny placeholders).
//
// TODO(real-capture): replace with a capturer that taps the Ingenic IMP pipeline. Options to
// evaluate on the bench:
//   - consume the stock encoder's RTSP/stream if sdkencode exposes one locally;
//   - or run our own IMP H.264/JPEG encode (needs the device's proprietary libimp — use the
//     on-device libs, link at runtime) with a pre-roll ring buffer per firmware/SPEC.md;
//   - keyframe = sharpest JPEG in the window; clip = muxed H.264 with preRollMs of lead-in.
type StubCapturer struct {
	cfg *Config
}

func NewStubCapturer(cfg *Config) *StubCapturer { return &StubCapturer{cfg: cfg} }

func (s *StubCapturer) Wait() (string, error) {
	for {
		if _, err := os.Stat(s.cfg.TriggerFile); err == nil {
			_ = os.Remove(s.cfg.TriggerFile)
			return "manual", nil
		}
		time.Sleep(1 * time.Second)
	}
}

func (s *StubCapturer) Capture(dir string, preRollMs int) (*Keyframe, *Clip, error) {
	stillPath := filepath.Join(dir, "still.jpg")
	clipPath := filepath.Join(dir, "clip.mp4")

	if err := materialize(s.cfg.SampleStill, stillPath, placeholderJPEG); err != nil {
		return nil, nil, err
	}
	if err := materialize(s.cfg.SampleClip, clipPath, []byte("PLACEHOLDER-MP4\n")); err != nil {
		return nil, nil, err
	}

	sSt, _ := os.Stat(stillPath)
	cSt, _ := os.Stat(clipPath)
	kf := &Keyframe{MediaRef: MediaRef{W: 1536, H: 1536, Bytes: sSt.Size()}, Sharpness: 0.5}
	cl := &Clip{MediaRef: MediaRef{W: 2304, H: 1296, Bytes: cSt.Size()},
		Codec: "h264", Fps: 15, PreRollMs: preRollMs}
	return kf, cl, nil
}

// materialize copies src->dst, or writes fallback bytes if src is empty/missing.
func materialize(src, dst string, fallback []byte) error {
	if src != "" {
		in, err := os.Open(src)
		if err == nil {
			defer in.Close()
			out, err := os.Create(dst)
			if err != nil {
				return err
			}
			defer out.Close()
			_, err = io.Copy(out, in)
			return err
		}
	}
	return os.WriteFile(dst, fallback, 0644)
}

// a minimal valid-ish 1x1 JPEG so the still key is a real image during stub testing
var placeholderJPEG = func() []byte {
	// 1x1 white JPEG
	return []byte{
		0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00, 0x01,
		0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0xFF, 0xDB, 0x00, 0x43,
		0x00, 0x08, 0x06, 0x06, 0x07, 0x06, 0x05, 0x08, 0x07, 0x07, 0x07, 0x09,
		0x09, 0x08, 0x0A, 0x0C, 0x14, 0x0D, 0x0C, 0x0B, 0x0B, 0x0C, 0x19, 0x12,
		0x13, 0x0F, 0x14, 0x1D, 0x1A, 0x1F, 0x1E, 0x1D, 0x1A, 0x1C, 0x1C, 0x20,
		0x24, 0x2E, 0x27, 0x20, 0x22, 0x2C, 0x23, 0x1C, 0x1C, 0x28, 0x37, 0x29,
		0x2C, 0x30, 0x31, 0x34, 0x34, 0x34, 0x1F, 0x27, 0x39, 0x3D, 0x38, 0x32,
		0x3C, 0x2E, 0x33, 0x34, 0x32, 0xFF, 0xC0, 0x00, 0x0B, 0x08, 0x00, 0x01,
		0x00, 0x01, 0x01, 0x01, 0x11, 0x00, 0xFF, 0xC4, 0x00, 0x14, 0x00, 0x01,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x09, 0xFF, 0xC4, 0x00, 0x14, 0x10, 0x01, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0xFF, 0xDA, 0x00, 0x08, 0x01, 0x01, 0x00, 0x00, 0x3F, 0x00,
		0xD2, 0xCF, 0x20, 0xFF, 0xD9,
	}
}()
