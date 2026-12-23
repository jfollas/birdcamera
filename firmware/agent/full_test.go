package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"birdcam-agent/sdkenc"
)

func keyFrame(at time.Duration, n int) sdkenc.Frame {
	b := []byte{0, 0, 0, 1, 0x67, 77, 0, 40, 1, 0, 0, 0, 1, 0x68, 2, 0, 0, 0, 1, 0x65}
	return sdkenc.Frame{Key: true, At: at, Data: append(b, bytes.Repeat([]byte{0xff}, n)...)}
}

type listSource struct {
	fs     []sdkenc.Frame
	closed int
}

func (s *listSource) Next() ([]sdkenc.Frame, error) {
	fs := s.fs
	s.fs = nil
	return fs, nil
}
func (s *listSource) Close() { s.closed++ }

func fakeLarge(t *testing.T, src *listSource) *[]sdkenc.Format {
	var set []sdkenc.Format
	a, b := setLarge, followLarge
	t.Cleanup(func() { setLarge, followLarge = a, b })
	setLarge = func(f sdkenc.Format) error { set = append(set, f); return nil }
	followLarge = func() (videoSource, error) { return src, nil }
	return &set
}

func TestFullTakesTheFirstNewKeyFrame(t *testing.T) {
	src := &listSource{}
	set := fakeLarge(t, src)
	setLarge = func(f sdkenc.Format) error {
		*set = append(*set, f)
		now := uptime()
		src.fs = []sdkenc.Frame{keyFrame(now-time.Second, 9000), {At: now + 1, Data: make([]byte, 9999)},
			keyFrame(now+time.Second, 500), keyFrame(now+2*time.Second, 3000)}
		return nil
	}
	dir := t.TempDir()
	m, err := captureFull(dir)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(filepath.Join(dir, "full.mp4"))
	if m.W != 2304 || m.H != 1296 || st.Size() != m.Bytes || m.Bytes < 1000 || m.Bytes > 1500 || src.closed != 1 {
		t.Errorf("%+v, file %d, closed %d", m, st.Size(), src.closed)
	}
	if len(*set) != 1 || (*set)[0].W != 2304 {
		t.Error(*set)
	}
}

func TestFullLeavesHDAlone(t *testing.T) {
	src := &listSource{}
	set := fakeLarge(t, src)
	hd, err := openHD()
	if err != nil {
		t.Fatal(err)
	}
	src.fs = []sdkenc.Frame{keyFrame(uptime()+time.Second, 10)}
	if m, err := captureFull(t.TempDir()); err != nil || m.W != 1920 || len(*set) != 1 {
		t.Error(m, err, *set)
	}
	hd.Close()
	hd.Close()
	if large.hd != 0 {
		t.Error("HD still counted:", large.hd)
	}
}

func TestFullFailureFreesTheStream(t *testing.T) {
	fakeLarge(t, &listSource{})
	setLarge = func(sdkenc.Format) error { return errors.New("no") }
	if _, err := captureFull(t.TempDir()); err == nil {
		t.Fatal("no error")
	}
	if !large.TryLock() {
		t.Fatal("still locked")
	}
	large.Unlock()
}
