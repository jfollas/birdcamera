package speaker

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSounds(t *testing.T) {
	for name := range Sounds {
		for vol, peak := range Volumes {
			x := Make(name, vol)
			top := 0
			for _, v := range x {
				top = max(top, int(v), -int(v))
			}
			if top != peak {
				t.Errorf("%s %s peaks at %d, want %d", name, vol, top, peak)
			}
			if d := time.Duration(len(x)) * time.Second / Rate; d < time.Second || d > 5*time.Second {
				t.Errorf("%s lasts %v", name, d)
			}
			if a, b := x[0], x[len(x)-1]; a != 0 || max(b, -b) > 40 {
				t.Errorf("%s would click: starts at %d, ends at %d", name, a, b)
			}
		}
	}
	if Make("siren", "quiet") != nil || Make("chirp", "11") != nil || Make("", "") != nil {
		t.Error("made an unknown sound")
	}
}

func TestCalls(t *testing.T) {
	files, _ := calls.ReadDir("calls")
	if len(files) != 3 {
		t.Errorf("%d calls", len(files))
	}
	for _, f := range files {
		b, _ := calls.ReadFile("calls/" + f.Name())
		// The format chunk and the start of the data chunk.
		want := "WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x80\x3e\x00\x00\x00\x7d\x00\x00\x02\x00\x10\x00data"
		if string(b[8:40]) != want || int(binary.LittleEndian.Uint32(b[40:])) != len(b)-wavHead {
			t.Errorf("%s is not in the form that call reads", f.Name())
		}
	}
}

type fakeOut struct {
	pin     string
	blocks  int
	on      bool // the power was on at every block
	fail    error
	entered chan struct{}
	wait    chan struct{}
	closed  bool
}

func (f *fakeOut) Write(x []int16) error {
	if f.entered != nil && f.blocks == 0 {
		close(f.entered)
		<-f.wait
	}
	f.blocks++
	b, _ := os.ReadFile(f.pin)
	f.on = (f.blocks == 1 || f.on) && string(b) == "high" && len(x) == block
	return f.fail
}
func (f *fakeOut) Close() { f.closed = true }

func fake(t *testing.T) *fakeOut {
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "gpio63"), 0o700)
	f := &fakeOut{pin: filepath.Join(dir, "gpio63", "direction")}
	os.WriteFile(f.pin, []byte("in"), 0o600)
	oldG, oldO := gpio, openDSP
	gpio, openDSP = dir, func() (output, error) {
		os.WriteFile(f.pin, nil, 0o600) // the real file has no old text to overwrite
		return f, nil
	}
	t.Cleanup(func() { gpio, openDSP = oldG, oldO })
	return f
}

func (f *fakeOut) off(t *testing.T) {
	t.Helper()
	if b, _ := os.ReadFile(f.pin); len(b) < 3 || string(b[:3]) != "low" || !f.closed {
		t.Errorf("left on: pin %q, closed %v", b, f.closed)
	}
}

func TestPlay(t *testing.T) {
	f := fake(t)
	start := time.Now()
	if err := Play(make([]int16, 3*block+1)); err != nil {
		t.Fatal(err)
	}
	if f.blocks != 4 || !f.on {
		t.Errorf("%d blocks, powered %v", f.blocks, f.on)
	}
	if d := time.Since(start); d < 160*time.Millisecond+tail {
		t.Errorf("switched off after %v, before the end", d)
	}
	f.off(t)
}

func TestPlayFailureSwitchesOff(t *testing.T) {
	f := fake(t)
	f.fail = errors.New("no")
	if err := Play(make([]int16, 10*block)); !errors.Is(err, f.fail) || f.blocks != 1 {
		t.Errorf("%v after %d blocks", err, f.blocks)
	}
	f.off(t)
}

func TestPlayOneAtATime(t *testing.T) {
	f := fake(t)
	f.entered, f.wait = make(chan struct{}), make(chan struct{})
	done := make(chan error)
	go func() { done <- Play(make([]int16, block)) }()
	<-f.entered
	if err := Play(make([]int16, block)); err != ErrBusy {
		t.Errorf("second sound: %v", err)
	}
	close(f.wait)
	if err := <-done; err != nil {
		t.Error(err)
	}
}
