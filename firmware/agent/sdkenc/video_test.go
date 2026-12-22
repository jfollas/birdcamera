package sdkenc

import (
	"encoding/binary"
	"testing"
	"time"
)

// ring builds a buffer whose index wraps: audio and video alternate, 15 frames/s, a key frame
// every 30, starting at entry first.
func ring(first, frames int) []byte {
	mem := make([]byte, videoShmSize)
	h := mem[subHdr:]
	put := func(o, v int) { binary.LittleEndian.PutUint32(h[o:], uint32(v)) }
	put(offDataSize, subDataSize)
	put(offOldest, first)
	i, off := first, 0
	add := func(kind, key, n int, at time.Duration) {
		o := offEntries + i*entrySize
		put(o, kind)
		put(o+4, key)
		put(o+8, n)
		put(o+12, off)
		binary.LittleEndian.PutUint64(h[o+16:], uint64(at/time.Microsecond))
		mem[subData+off] = byte(n)
		off += n
		i = (i + 1) % numEntries
	}
	for f := 0; f < frames; f++ {
		at := time.Duration(f) * time.Second / 15
		key := 0
		if f%30 == 0 {
			key = 1
		}
		add(kindVideo, key, 10+f%100, at)
		add(2, 1, 160, at)
	}
	put(offWrite, i)
	return mem
}

func TestReadRing(t *testing.T) {
	mem := ring(numEntries-20, 150) // 10 s of video
	f, err := readRing(mem, 0, 3*time.Second)
	if err != nil || !f[0].Key || f[0].At != 0 || len(f) != 46 {
		t.Fatalf("from boot: %d frames, %v", len(f), err)
	}
	for i, x := range f {
		if len(x.Data) != 10+i || x.Data[0] != byte(10+i) {
			t.Fatalf("frame %d has the wrong data", i)
		}
	}
	// A later clip starts with the key frame before the requested time.
	f, err = readRing(mem, 5*time.Second, 7*time.Second)
	if err != nil || !f[0].Key || f[0].At != 4*time.Second || f[len(f)-1].At > 7*time.Second {
		t.Fatalf("later: %v", err)
	}
}

func TestReadRingRejectsDamage(t *testing.T) {
	for name, spoil := range map[string]func(h []byte){
		"other layout": func(h []byte) { h[offDataSize] = 1 },
		"index":        func(h []byte) { binary.LittleEndian.PutUint32(h[offWrite:], 1<<31) },
		"length":       func(h []byte) { binary.LittleEndian.PutUint32(h[offEntries+8:], 1<<30) },
		"offset":       func(h []byte) { binary.LittleEndian.PutUint32(h[offEntries+12:], subDataSize-1) },
		"empty":        func(h []byte) { copy(h[offWrite:offWrite+4], h[offOldest:offOldest+4]) },
	} {
		mem := ring(0, 40)
		spoil(mem[subHdr:])
		if _, err := readRing(mem, 0, time.Minute); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
