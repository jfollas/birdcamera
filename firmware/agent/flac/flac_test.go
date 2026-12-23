package flac

import (
	"math/rand"
	"slices"
	"testing"
)

type reader struct {
	b []byte
	n int
}

func (r *reader) get(k int) (v uint32) {
	for ; k > 0; k-- {
		v = v<<1 | uint32(r.b[r.n/8]>>(7-r.n%8)&1)
		r.n++
	}
	return v
}

// decode follows the format's specification for the subset Encode writes.
func decode(t *testing.T, f []byte, number int) []int16 {
	if crc16(f) != 0 {
		t.Fatal("frame checksum")
	}
	r := &reader{b: f}
	if r.get(32) != 0xfff87508 {
		t.Fatalf("header % x", f[:4])
	}
	if c := int(r.get(8)); c != number { // the test stays below 128 frames
		t.Fatalf("frame %d is numbered %d", number, c)
	}
	n := int(r.get(16)) + 1
	if crc8(f[:8]) != 0 {
		t.Fatal("header checksum")
	}
	r.get(8)
	kind := int(r.get(8) >> 1)
	x := make([]int64, n)
	if kind == 0 {
		v := int16(r.get(16))
		for i := range x {
			x[i] = int64(v)
		}
	} else {
		o := kind - 8
		for i := range x[:o] {
			x[i] = int64(int16(r.get(16)))
		}
		po := int(r.get(6))
		i := o
		for p := 1; p <= 1<<po; p++ {
			k := int(r.get(4))
			for ; i < p*(n>>po); i++ {
				z := uint32(0)
				for r.get(1) == 0 {
					z++
				}
				z = z<<k | r.get(k)
				v := int64(int32(z>>1) ^ -int32(z&1))
				at := func(j int) int64 { return x[i-j] }
				switch o {
				case 1:
					v += at(1)
				case 2:
					v += 2*at(1) - at(2)
				case 3:
					v += 3*at(1) - 3*at(2) + at(3)
				case 4:
					v += 4*at(1) - 6*at(2) + 4*at(3) - at(4)
				}
				x[i] = v
			}
		}
	}
	if (r.n+7)/8 != len(f)-2 {
		t.Fatalf("read %d of %d bytes", (r.n+7)/8, len(f)-2)
	}
	out := make([]int16, n)
	for i, v := range x {
		out[i] = int16(v)
	}
	return out
}

func TestRoundTrip(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	noise := func(n, amp int) []int16 {
		x := make([]int16, n)
		for i := range x {
			x[i] = int16(rnd.Intn(2*amp) - amp)
		}
		return x
	}
	smooth := make([]int16, 10000)
	v, d := 0, 0
	for i := range smooth {
		d += rnd.Intn(21) - 10 - d/8 - v/500
		v += d
		smooth[i] = int16(v)
	}
	extremes := make([]int16, 5000)
	for i := range extremes {
		extremes[i] = []int16{32767, -32768}[i%2]
	}
	extremes[4999] = 0
	for name, x := range map[string][]int16{
		"silence": make([]int16, 9000), "one": {5}, "two": {5, -9}, "short": noise(37, 100), "quiet": noise(8192, 3),
		"loud": noise(9001, 32768), "smooth": smooth, "extremes": extremes,
		"half silent": append(make([]int16, 6000), noise(6000, 500)...),
	} {
		var got []int16
		size := 0
		for i, f := range Encode(x) {
			got = append(got, decode(t, f, i)...)
			size += len(f)
		}
		if !slices.Equal(got, x) {
			t.Errorf("%s: came back different", name)
		}
		t.Logf("%s: %d samples, %d bytes", name, len(x), size)
	}
}
