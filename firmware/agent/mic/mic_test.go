package mic

import (
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestSoundLinesUpWithUptime(t *testing.T) {
	r := New(2 * time.Second)
	if r.Between(0, time.Second) != nil {
		t.Error("sound before any was recorded")
	}
	ms := time.Millisecond
	feed := func(from, to time.Duration) { // each sample holds the number of its millisecond
		for at := from; at < to; at += 40 * ms {
			x := make([]int16, block)
			for i := range x {
				x[i] = int16(int(at/ms) + i/16)
			}
			r.add(x, at+40*ms+3*ms*time.Duration(at/(40*ms)%3)) // reads return a little late, unevenly
		}
	}
	feed(5000*ms, 6000*ms)
	x := r.Between(4900*ms, 5500*ms)
	if len(x) != 9600 || x[0] != 0 || x[1599] != 0 {
		t.Fatalf("start: %d samples", len(x))
	}
	near := func(what string, got int16, want int) {
		if d := int(got) - want; d < -7 || d > 7 {
			t.Errorf("%s: got %d, want %d", what, got, want)
		}
	}
	near("after the start", x[1600+800], 5050)
	feed(8000*ms, 9000*ms) // two seconds were lost
	x = r.Between(7500*ms, 8500*ms)
	near("in the gap", x[4000], 0)
	near("after the gap", x[12000], 8250)
	if x = r.Between(5000*ms, 6900*ms); x != nil {
		t.Error("kept sound longer than asked")
	}
}

func TestBoost(t *testing.T) {
	x := make([]int16, 5*Rate)
	for i := range x {
		s := float64(i) / Rate * 2 * math.Pi
		x[i] = int16(25*math.Sin(1000*s) + 25*math.Sin(20*s) + 6)
	}
	x[8000] = 4000 // a click
	Boost(x)
	peak := 0
	for _, v := range x[9000:] {
		peak = max(peak, int(v), -int(v))
	}
	if peak < 7000 || peak > 9000 { // 320 times 25, the hum and offset nearly gone
		t.Errorf("peak %d", peak)
	}
	loud := make([]int16, 1000)
	for i := range loud {
		loud[i] = int16(30000 * (i % 2 * 2) / 2)
	}
	Boost(loud)
	Boost(nil)
}

func TestSoundFromThePipe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mic")
	r := New(5 * time.Second)
	if r.RunPipe(path) == nil {
		t.Fatal("no error without a pipe")
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	w.Write(make([]byte, 777)) // the rest of a block that an earlier agent had begun
	for i := 0; i < 10; i++ {  // queued before the reader starts, and recorded from 1.3 s on
		b := binary.LittleEndian.AppendUint64([]byte(pipeMagic), uint64(1340000+40000*i))
		for j := 0; j < block; j++ {
			b = binary.LittleEndian.AppendUint16(b, uint16(i+1))
		}
		w.Write(b)
	}
	if err := r.RunPipe(path); !errors.Is(err, os.ErrDeadlineExceeded) { // ends when micrec falls silent
		t.Fatalf("ended with %v", err)
	}
	x := r.Between(1300*time.Millisecond, 1700*time.Millisecond)
	if len(x) != 6400 || x[0] != 1 || x[6399] != 10 {
		t.Fatalf("got %d samples", len(x))
	}
}
