// Package mic keeps the last seconds of sound from the camera's microphone.
//
// sdkencode never records: the audio in its shared buffer is silent filler, which the vendor's app
// replaced. So we read the microphone ourselves through /dev/dsp. The calls and their layouts come
// from libimp.so (__ai_dev_init, __ai_dev_read).
package mic

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	Rate = 16000 // samples per second, mono, 16 bits

	setParam     = 0x40085071 // rate uint32, bits uint16, channels uint16
	enableStream = 0x40045060
	getStream    = 0x40145062 // buffer, size, echo buffer, echo size, flag; size comes back

	block  = 640 // samples per read, 40 ms
	maxGap = Rate / 2
)

// Recorder holds recent sound. Samples are numbered from boot, so they line up with the video.
type Recorder struct {
	mu    sync.Mutex
	ring  []int16
	start int64 // number of the first sample ever stored
	next  int64 // number of the next sample
}

func New(keep time.Duration) *Recorder {
	return &Recorder{ring: make([]int16, pos(keep))}
}

func pos(t time.Duration) int64 { return int64(t) * Rate / int64(time.Second) }

const (
	pipeMagic = "BIRDMIC1"
	pipeHead  = len(pipeMagic) + 8
)

// RunPipe takes the sound that micrec (firmware/micrec) has been recording since soon after boot.
// It returns when no sound comes.
func (r *Recorder) RunPipe(path string) error {
	if st, err := os.Stat(path); err != nil {
		return err
	} else if st.Mode()&os.ModeNamedPipe == 0 {
		return fmt.Errorf("%s is not a pipe", path)
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0) // read-write, so that this never waits for micrec
	if err != nil {
		return err
	}
	defer f.Close()
	in := bufio.NewReaderSize(f, 4096)
	b := make([]byte, 2*block)
	x := make([]int16, block)
	for {
		if err := f.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
			return err
		}
		head, err := in.Peek(pipeHead)
		if err != nil {
			return fmt.Errorf("micrec: %w", err)
		}
		if string(head[:len(pipeMagic)]) != pipeMagic { // an earlier agent stopped inside a block
			in.Discard(1)
			continue
		}
		at := time.Duration(binary.LittleEndian.Uint64(head[len(pipeMagic):])) * time.Microsecond
		in.Discard(pipeHead)
		if _, err := io.ReadFull(in, b); err != nil {
			return fmt.Errorf("micrec: %w", err)
		}
		for i := range x {
			x[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
		}
		r.add(x, at)
	}
}

// Run records until the microphone fails.
func (r *Recorder) Run(uptime func() time.Duration) error {
	fd, err := syscall.Open("/dev/dsp", syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	p := make([]byte, 8)
	binary.LittleEndian.PutUint32(p, Rate)
	binary.LittleEndian.PutUint16(p[4:], 16)
	binary.LittleEndian.PutUint16(p[6:], 1)
	if err := ioctl(fd, setParam, unsafe.Pointer(&p[0])); err != nil {
		return fmt.Errorf("set format: %w", err)
	}
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), enableStream, 1); e != 0 {
		return fmt.Errorf("start: %w", e)
	}
	// The gain stays at the driver's default, 16 of 31: a change takes effect after a random delay of
	// up to a second or more, in the middle of the sound. Boost raises the level instead.
	buf := make([]byte, 2*block)
	x := make([]int16, block)
	settle := 8 * block // the microphone thumps loudly as it powers up
	for fails := 0; ; {
		// The driver takes 32-bit addresses. Heap memory does not move, and buf stays referenced.
		a := &[5]uint32{uint32(uintptr(unsafe.Pointer(&buf[0]))), uint32(len(buf))}
		if err := ioctl(fd, getStream, unsafe.Pointer(a)); err != nil {
			if fails++; fails == 50 {
				return fmt.Errorf("read: %w", err)
			}
			time.Sleep(20 * time.Millisecond)
			continue
		}
		fails = 0
		n := min(int(a[1]), len(buf)) / 2
		if settle > 0 {
			settle -= n
			continue
		}
		for i := range x[:n] {
			x[i] = int16(binary.LittleEndian.Uint16(buf[2*i:]))
		}
		r.add(x[:n], uptime())
	}
}

func ioctl(fd int, req uintptr, arg unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(arg)); e != 0 {
		return e
	}
	return nil
}

// add stores samples that ended at uptime now.
func (r *Recorder) add(x []int16, now time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := int64(len(r.ring))
	at := max(pos(now)-int64(len(x)), 0)
	switch late := at - r.next; {
	case r.next == 0:
		r.start, r.next = at, at
	case late > maxGap: // sound was lost: leave silence for it
		for i := max(r.next, at-n); i < at; i++ {
			r.ring[i%n] = 0
		}
		r.next = at
	case late < -maxGap: // cannot be right; begin again
		r.start, r.next = at, at
	}
	for _, v := range x {
		r.ring[r.next%n] = v
		r.next++
	}
}

// Between returns the sound between two uptimes, silent where nothing was recorded, or nil if
// there is none at all.
func (r *Recorder) Between(from, to time.Duration) []int16 {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, b, n := pos(from), pos(to), int64(len(r.ring))
	lo, hi := max(a, r.start, r.next-n), min(b, r.next)
	if lo >= hi {
		return nil
	}
	out := make([]int16, b-a)
	for i := lo; i < hi; i++ {
		out[i-a] = r.ring[i%n]
	}
	return out
}

// Latest returns the uptime of the newest sample, or 0 if there is none.
func (r *Recorder) Latest() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return time.Duration(r.next) * time.Second / Rate
}

// The camera does floating point in software, at half its processor for live sound, so the sound is
// worked on in whole numbers with these bits after the point.
const (
	sampleBits = 6
	gainBits   = 12
)

// highPass removes hum below about 100 Hz, in two equal steps.
type highPass struct{ last, out [2]int32 }

// next returns the filtered sample with sampleBits after the point.
func (h *highPass) next(v int16) int32 {
	const keep = 31457 // 0.96 of the last output, in 1/32768
	f := int32(v) << sampleBits
	for s := range h.out {
		h.out[s] = int32(int64(h.out[s]+f-h.last[s]) * keep >> 15)
		h.last[s] = f
		f = h.out[s]
	}
	return f
}

func amplify(v, gain int32) int16 {
	return int16(max(min(int64(v)*int64(gain)>>(sampleBits+gainBits), 32767), -32768))
}

func abs(v int32) int32 { return max(v, -v) }

const (
	maxGain = 320 // more would mostly raise the noise
	target  = 16000
)

// gainFor is the gain, with gainBits after the point, that brings a peak to the target.
func gainFor(peak int32) int32 {
	return int32(max(min((target<<gainBits)/int64(peak+1), maxGain<<gainBits), 1<<gainBits))
}

// Boost removes hum below about 100 Hz and raises quiet sound, in place. The microphone's own
// level is low: quiet music in the room peaks at about 0.05% of full scale.
func Boost(x []int16) {
	y := make([]int32, len(x))
	// The level that all but one sample in 500 stays under, so one click cannot keep it quiet.
	// (The filter stretches a click to about 100 samples.)
	// Not an array on the stack: with more than 32 KB there, Go 1.22 builds code for this processor that
	// reads its other variables from the wrong place. TestBoost fails then, but only on the camera.
	hist := make([]int, 8193)
	var h highPass
	for i, v := range x {
		y[i] = h.next(v)
		hist[min(abs(y[i])>>(sampleBits+2), 8192)]++
	}
	level, over := 8192, 0
	for ; level > 0; level-- {
		if over += hist[level]; over > len(y)/500 {
			break
		}
	}
	g := gainFor(int32(level+1)<<2 - 1)
	for i, v := range y {
		x[i] = amplify(v, g)
	}
}
