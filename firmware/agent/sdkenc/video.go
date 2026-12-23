package sdkenc

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"time"
)

// sdkencode starts H.264 by itself at boot and writes it, with audio, to a ring in shared memory.
// Layout (from its write path, checked against a live copy): two stream headers, then the data of
// each. The second stream is 640x360 and always runs; clips and live view read it. The first, up to
// 2304x1296, carries no video until SetFormat or StartStream asks for it. Reading needs no lock: we attach read-only and check afterwards that
// nothing we copied was reclaimed meanwhile.
const (
	VideoW, VideoH = 640, 360

	videoShmSize = 4294416

	offDataSize = 0x18
	offOldest   = 0x30  // index of the oldest valid entry
	offWrite    = 0x1c4 // index of the next entry to be written
	offEntries  = 0x2f0
	entrySize   = 38 // kind, key, length, offset uint32; time in us uint64; the rest unused here
	numEntries  = 8196
	kindVideo   = 0
)

// Channel numbers, as sdkencode counts them.
const (
	Main = 0
	Sub  = 1
)

// ringAt says where a stream's header and data are, and how much data it holds.
type ringAt struct{ hdr, data, size int }

var rings = [2]ringAt{
	Main: {0, 0x98710, 0x280000},
	Sub:  {0x4c388, 0x98710 + 0x280000, 0x100000},
}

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
	r := rings[Sub]
	oldest, write, err := r.index(mem)
	if err != nil {
		return nil, err
	}
	var pick []entry
	for i := oldest; i != write; i = (i + 1) % numEntries {
		e, video, err := r.entry(mem, i)
		if err != nil {
			return nil, err
		}
		if !video {
			continue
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
	return r.copy(mem, pick)
}

func (r ringAt) index(mem []byte) (oldest, write int, err error) {
	h := mem[r.hdr:]
	u32 := func(o int) int { return int(binary.LittleEndian.Uint32(h[o:])) }
	// Guards against a different sdkencode build with another layout.
	if n := u32(offDataSize); n != r.size {
		return 0, 0, fmt.Errorf("unexpected video buffer size %#x", n)
	}
	oldest, write = u32(offOldest), u32(offWrite)
	if uint(oldest) >= numEntries || uint(write) >= numEntries {
		return 0, 0, errors.New("bad video index")
	}
	return oldest, write, nil
}

func (r ringAt) entry(mem []byte, i int) (e entry, video bool, err error) {
	h := mem[r.hdr+offEntries+i*entrySize:]
	u32 := func(o int) int { return int(binary.LittleEndian.Uint32(h[o:])) }
	if u32(0) != kindVideo {
		return e, false, nil
	}
	e = entry{i: i, key: u32(4) == 1, n: u32(8), off: u32(12),
		at: time.Duration(binary.LittleEndian.Uint64(h[16:])) * time.Microsecond}
	if e.n < 5 || e.n > r.size || e.off < 0 || e.off > r.size-e.n {
		return e, false, fmt.Errorf("bad video entry %d", i)
	}
	return e, true, nil
}

func (r ringAt) copy(mem []byte, pick []entry) ([]Frame, error) {
	frames := make([]Frame, len(pick))
	for k, e := range pick {
		frames[k] = Frame{e.key, e.at, append([]byte(nil), mem[r.data+e.off:r.data+e.off+e.n]...)}
	}
	// Space is reclaimed from the oldest entry on, so if our first one is still valid, all are.
	oldest, write, err := r.index(mem)
	if err != nil {
		return nil, err
	}
	age := func(i int) int { return (i - oldest + numEntries) % numEntries }
	if age(pick[0].i) >= age(write) {
		return nil, errors.New("video was overwritten while being read")
	}
	return frames, nil
}

// maxBehind is how late a follower may get before it skips to the newest key frame.
const maxBehind = 1500 * time.Millisecond

// Follower returns a stream's frames as they are recorded.
type Follower struct {
	mem    []byte
	detach func()
	ring   ringAt
	last   time.Duration // of the last frame returned, or -1
}

// Follow starts at the newest key frame of a stream (Main or Sub).
func Follow(ch int) (*Follower, error) {
	id, err := findShm(videoShmSize)
	if err != nil {
		return nil, err
	}
	mem, detach, err := attach(id, videoShmSize, true)
	if err != nil {
		return nil, err
	}
	return &Follower{mem: mem, detach: detach, ring: rings[ch], last: -1}, nil
}

func (f *Follower) Close() { f.detach() }

// Next returns the frames recorded since the last call, perhaps none. When it had to skip some, the
// first one is a key frame.
func (f *Follower) Next() ([]Frame, error) {
	oldest, write, err := f.ring.index(f.mem)
	if err != nil {
		return nil, err
	}
	var back []entry // newest first
	key := -1        // the newest key frame in it
	caughtUp := false
	for i := write; i != oldest; {
		i = (i - 1 + numEntries) % numEntries
		e, video, err := f.ring.entry(f.mem, i)
		if err != nil {
			return nil, err
		}
		if !video {
			continue
		}
		if f.last >= 0 && e.at <= f.last {
			caughtUp = true
			break
		}
		back = append(back, e)
		if e.key && key < 0 {
			key = len(back) - 1
			if f.last < 0 {
				break
			}
		}
	}
	if len(back) == 0 {
		return nil, nil
	}
	if !caughtUp || back[0].at-back[len(back)-1].at > maxBehind {
		if key < 0 {
			if caughtUp {
				key = len(back) - 1 // no newer key frame: go on from where we were
			} else {
				return nil, nil // wait for one
			}
		}
		back = back[:key+1]
	}
	slices.Reverse(back)
	frames, err := f.ring.copy(f.mem, back)
	if err != nil {
		f.last = -1 // overwritten meanwhile: start again at a key frame
		return nil, nil
	}
	f.last = back[len(back)-1].at
	return frames, nil
}
