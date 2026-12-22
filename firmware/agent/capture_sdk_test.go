package main

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testJPEG(w, h int, f func(x, y int) uint8) []byte {
	im := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio420)
	for i := range im.Cb {
		im.Cb[i], im.Cr[i] = 128, 128
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.Y[im.YOffset(x, y)] = f(x, y)
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, im, &jpeg.Options{Quality: 75})
	return b.Bytes()
}

func TestCaptureSkipsStartupFrames(t *testing.T) {
	scene := func(x, y int) uint8 { return uint8((x*x/900 + y*y/700) % 200) }
	good := testJPEG(snapW, snapH, scene)
	small := testJPEG(640, 360, scene)
	stripes := testJPEG(snapW, snapH, func(x, y int) uint8 { return uint8(40 + 150*(y%2) + x/30) })
	if len(stripes) <= len(good) {
		t.Log("note: the striped frame is not the largest here")
	}
	seq := [][]byte{nil, small, stripes, good, good}
	defer func(o func(int, int, time.Duration) ([]byte, error)) { snapshot = o }(snapshot)
	snapshot = func(int, int, time.Duration) ([]byte, error) {
		f := seq[0]
		seq = seq[1:]
		if f == nil {
			return nil, errors.New("snapshot timed out")
		}
		return f, nil
	}
	dir := t.TempDir()
	kf, _, err := (&SDKCapturer{}).Capture(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "still.jpg")); !bytes.Equal(b, good) || kf.W != snapW {
		t.Error("kept a bad frame")
	}
}

func TestStriped(t *testing.T) {
	flat := testJPEG(64, 64, func(x, y int) uint8 { return 90 })
	noisy := testJPEG(256, 256, func(x, y int) uint8 { return uint8(x*7919 ^ y*104729) })
	fence := testJPEG(256, 256, func(x, y int) uint8 { return uint8(200 * (y / 3 % 2)) })
	for name, j := range map[string][]byte{"flat": flat, "noisy": noisy, "fine horizontal lines": fence} {
		if striped(j) {
			t.Errorf("%s rejected", name)
		}
	}
	if !striped([]byte("not a jpeg")) {
		t.Error("damaged frame accepted")
	}
}
