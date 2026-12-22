package sdkenc

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

// sdkencode starts H.264 by itself at boot and writes it, with audio, to a ring in shared memory.
// Layout (from its write path, checked against a live copy): two stream headers, then the data of
// each. We read only the video of the second, 640x360 stream; the first carries no video unless
// something asks for it. Reading needs no lock: we attach read-only and check afterwards that
// nothing we copied was reclaimed meanwhile.
const (
	VideoW, VideoH = 640, 360

	videoShmSize = 4294416
	subHdr       = 0x4c388
	subData      = 0x98710 + 0x280000
	subDataSize  = 0x100000

	offDataSize = 0x18
	offOldest   = 0x30  // index of the oldest valid entry
	offWrite    = 0x1c4 // index of the next entry to be written
	offEntries  = 0x2f0
	entrySize   = 38 // kind, key, length, offset uint32; time in us uint64; the rest unused here
	numEntries  = 8196
	kindVideo   = 0
)

// Frame is one H.264 picture in Annex B form. Key frames include the stream's parameter sets.
type Frame struct {
	Key  bool
	At   time.Duration // since boot
	Data []byte
}

// Video returns the buffered video between two uptimes, starting with the last key frame at or
// before from, or the oldest one still held.
func Video(from, to time.Duration) ([]Frame, error) {
	id, err := findShm(videoShmSize)
	if err != nil {
		return nil, err
	}
	mem, detach, err := attach(id, videoShmSize, true)
	if err != nil {
		return nil, err
	}
	defer detach()
	return readRing(mem, from, to)
}

type entry struct {
	i, off, n int
	key       bool
	at        time.Duration
}

func readRing(mem []byte, from, to time.Duration) ([]Frame, error) {
	h := mem[subHdr:]
	u32 := func(o int) int { return int(binary.LittleEndian.Uint32(h[o:])) }
	// Guards against a different sdkencode build with another layout.
	if n := u32(offDataSize); n != subDataSize {
		return nil, fmt.Errorf("unexpected video buffer size %#x", n)
	}
	oldest, write := u32(offOldest), u32(offWrite)
	if uint(oldest) >= numEntries || uint(write) >= numEntries {
		return nil, errors.New("bad video index")
	}
	var pick []entry
	for i := oldest; i != write; i = (i + 1) % numEntries {
		o := offEntries + i*entrySize
		if u32(o) != kindVideo {
			continue
		}
		e := entry{i: i, key: u32(o+4) == 1, n: u32(o + 8), off: u32(o + 12),
			at: time.Duration(binary.LittleEndian.Uint64(h[o+16:])) * time.Microsecond}
		if e.n < 5 || e.n > subDataSize || e.off < 0 || e.off > subDataSize-e.n {
			return nil, fmt.Errorf("bad video entry %d", i)
		}
		if e.at > to {
			break
		}
		if e.key && e.at <= from {
			pick = pick[:0]
		}
		if len(pick) > 0 || e.key {
			pick = append(pick, e)
		}
	}
	if len(pick) == 0 {
		return nil, errors.New("no video buffered")
	}
	frames := make([]Frame, len(pick))
	for k, e := range pick {
		frames[k] = Frame{e.key, e.at, append([]byte(nil), mem[subData+e.off:subData+e.off+e.n]...)}
	}
	// Space is reclaimed from the oldest entry on, so if our first one is still valid, all are.
	oldest, write = u32(offOldest), u32(offWrite)
	age := func(i int) int { return (i - oldest + numEntries) % numEntries }
	if age(pick[0].i) >= age(write) {
		return nil, errors.New("video was overwritten while being read")
	}
	return frames, nil
}
