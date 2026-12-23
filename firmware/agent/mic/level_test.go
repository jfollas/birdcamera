package mic

import (
	"math"
	"testing"
)

func TestULaw(t *testing.T) {
	for in, want := range map[int16]byte{0: 0xff, 32635: 0x80, 32767: 0x80, -32768: 0x00, 1000: 0xce, -1000: 0x4e, 8: 0xfe} {
		if got := ULaw([]int16{in})[0]; got != want {
			t.Errorf("%d: %#x, want %#x", in, got, want)
		}
	}
}

func TestLeveler(t *testing.T) {
	var l Leveler
	n := 0
	tone := func(amp float64) (peak int) {
		x := make([]int16, Rate/5)
		for i := range x {
			x[i] = int16(amp*math.Sin(2*math.Pi*1000*float64(n)/Rate) + 500) // on a constant offset
			n++
		}
		l.Next(x)
		for _, v := range x[len(x)/2:] {
			peak = max(peak, int(math.Abs(float64(v))))
		}
		return peak
	}
	for i := 0; i < 40; i++ {
		tone(100)
	}
	if p := tone(100); p < 13000 || p > 17000 {
		t.Errorf("quiet tone comes out at %d", p)
	}
	if p := tone(20000); p < 13000 || p > 20000 { // turned down at once, but never below the original
		t.Errorf("loud tone comes out at %d", p)
	}
	if p := tone(100); p > 200 { // and up slowly
		t.Errorf("quiet again right after: %d", p)
	}
}
