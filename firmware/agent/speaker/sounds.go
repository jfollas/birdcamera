package speaker

import (
	"embed"
	"encoding/binary"
	"math"
)

// Volumes: the highest sample. Quiet was tried indoors and is right for a room; full scale is 32767.
var Volumes = map[string]int{"quiet": 2500, "medium": 8000, "loud": 20000}

// Sounds are recorded bird calls, or made here. Those are worked out in whole numbers, like the
// microphone's, because the camera has no floating point.
var Sounds = map[string]func() []int32{
	"chirp": chirp, "chime": chime, "scare": scare,
	"hawk": call("hawk"), "whinny": call("whinny"), "trill": call("trill"),
}

//go:embed calls/*.wav
var calls embed.FS

const wavHead = 44 // the files are all 16 kHz mono 16-bit with the shortest header; TestCalls checks

func call(name string) func() []int32 {
	return func() []int32 {
		b, err := calls.ReadFile("calls/" + name + ".wav")
		if err != nil {
			panic(err) // built in, so the tests would have found it
		}
		x := make([]int32, (len(b)-wavHead)/2)
		for i := range x {
			x[i] = int32(int16(binary.LittleEndian.Uint16(b[wavHead+2*i:])))
		}
		return x
	}
}

// Make returns a sound at a volume, or nil if there is no such sound or volume.
func Make(sound, volume string) []int16 {
	f, peak := Sounds[sound], Volumes[volume]
	if f == nil || peak == 0 {
		return nil
	}
	x := f()
	top := int32(1)
	for _, v := range x {
		top = max(top, v, -v)
	}
	out := make([]int16, len(x))
	for i, v := range x {
		out[i] = int16(int64(v) * int64(peak) / int64(top))
	}
	return out
}

const ms = Rate / 1000

var sine = func() (t [1024]int32) {
	for i := range t {
		t[i] = int32(math.Round(32767 * math.Sin(2*math.Pi*float64(i)/1024)))
	}
	return
}()

// osc is a sine wave whose pitch may change at every sample.
type osc uint32

func (o *osc) next(hz int) int32 {
	*o += osc(uint64(hz) << 32 / Rate)
	return sine[*o>>22]
}

// fade is v, faded in over the first and out over the last samples of n.
func fade(v int32, i, n, in, out int) int32 {
	if i < in {
		v = int32(int64(v) * int64(i) / int64(in))
	}
	if n-i < out {
		v = int32(int64(v) * int64(n-i) / int64(out))
	}
	return v
}

// chirp is like a small bird: quick falling whistles, twice.
func chirp() []int32 {
	x := make([]int32, 1300*ms)
	for _, at := range []int{50, 190, 330, 750, 890, 1030} {
		var o osc
		n := 90 * ms
		for i := 0; i < n; i++ {
			x[at*ms+i] = fade(o.next(4800-1800*i/n), i, n, 8*ms, 45*ms)
		}
	}
	return x
}

// chime is a doorbell's two notes, each ringing out.
func chime() []int32 {
	x := make([]int32, 1800*ms)
	for k, hz := range []int{784, 622} {
		var o, over osc
		level := int64(1 << 30)
		start := (50 + 550*k) * ms
		n := len(x) - start
		for i := 0; i < n; i++ {
			v := (o.next(hz)*3 + over.next(3*hz)) / 4
			x[start+i] += fade(int32(int64(v)*level>>31), i, n, 4*ms, 200*ms)
			level -= level >> 13 // to a third in about half a second
		}
	}
	return x
}

// scare is six harsh bursts: noise over a fast two-tone alarm.
func scare() []int32 {
	x := make([]int32, 1500*ms)
	noise := uint32(2463534242)
	for k := 0; k < 6; k++ {
		var o osc
		start, n := (50+230*k)*ms, 150*ms
		for i := 0; i < n; i++ {
			noise ^= noise << 13
			noise ^= noise >> 17
			noise ^= noise << 5
			hz := 2200
			if i/(25*ms)%2 == 1 {
				hz = 3100
			}
			v := o.next(hz)/2 + int32(noise)>>17
			x[start+i] = fade(v, i, n, 2*ms, 20*ms)
		}
	}
	return x
}
