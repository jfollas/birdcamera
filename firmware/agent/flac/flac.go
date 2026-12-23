// Package flac encodes 16-bit mono sound as FLAC, which browsers play inside MP4 files.
package flac

import (
	"encoding/binary"
	"math/bits"
	"unicode/utf8"
)

// BlockSize is the number of samples in each frame but the last.
const BlockSize = 4096

const partitions = 4 // each block is split into 2^4 parts with their own coding parameter

// Info returns the stream's STREAMINFO block, without its header.
func Info(rate, samples int) []byte {
	b := binary.BigEndian.AppendUint16(nil, BlockSize)
	b = binary.BigEndian.AppendUint16(b, BlockSize)
	b = append(b, 0, 0, 0, 0, 0, 0) // frame sizes: unknown
	b = binary.BigEndian.AppendUint64(b, uint64(rate)<<44|0<<41|15<<36|uint64(samples))
	return append(b, make([]byte, 16)...) // no checksum
}

// Encode returns one FLAC frame per block. The rate must be 16000.
func Encode(x []int16) [][]byte {
	var out [][]byte
	for n := 0; len(x) > 0; n++ {
		k := min(len(x), BlockSize)
		out = append(out, frame(x[:k], n))
		x = x[k:]
	}
	return out
}

func frame(x []int16, number int) []byte {
	b := []byte{0xff, 0xf8, 7<<4 | 5, 4 << 1} // 16-bit block size follows, 16 kHz, mono, 16 bits
	b = utf8.AppendRune(b, rune(number))
	b = binary.BigEndian.AppendUint16(b, uint16(len(x)-1))
	b = append(b, crc8(b))
	w := &writer{b: b}
	subframe(w, x)
	w.flush()
	return binary.BigEndian.AppendUint16(w.b, crc16(w.b))
}

func subframe(w *writer, x []int16) {
	constant := true
	for _, v := range x {
		if v != x[0] {
			constant = false
			break
		}
	}
	if constant {
		w.put(0, 8)
		w.put(uint32(uint16(x[0])), 16)
		return
	}
	// Predict each sample from the ones before it, with whichever fixed predictor fits best.
	var r [5][]int32
	r[0] = make([]int32, len(x))
	for i, v := range x {
		r[0][i] = int32(v)
	}
	order, best := 0, uint64(1<<63)
	for o := 0; o < 5 && o < len(x); o++ {
		if o > 0 {
			r[o] = make([]int32, len(x))
			for i := o; i < len(x); i++ {
				r[o][i] = r[o-1][i] - r[o-1][i-1]
			}
		}
		var sum uint64
		for _, v := range r[o][o:] {
			sum += uint64(zigzag(v))
		}
		if sum < best {
			order, best = o, sum
		}
	}
	w.put(uint32(8|order)<<1, 8)
	for _, v := range x[:order] {
		w.put(uint32(uint16(v)), 16)
	}
	po := partitions
	if len(x)%(1<<po) != 0 || len(x)>>po <= order {
		po = 0
	}
	w.put(uint32(po), 6)
	size := len(x) >> po
	for p := 0; p < 1<<po; p++ {
		part := r[order][max(p*size, order) : (p+1)*size]
		var sum uint64
		for _, v := range part {
			sum += uint64(zigzag(v))
		}
		k := 0
		if len(part) > 0 {
			k = min(max(bits.Len64(sum/uint64(len(part)))-1, 0), 14)
		}
		w.put(uint32(k), 4)
		for _, v := range part {
			z := zigzag(v)
			for q := z >> k; q > 0; {
				c := min(q, 24)
				w.put(0, int(c))
				q -= c
			}
			w.put(1, 1)
			w.put(z&(1<<k-1), k)
		}
	}
}

func zigzag(v int32) uint32 { return uint32(v<<1) ^ uint32(v>>31) }

type writer struct {
	b   []byte
	acc uint64
	n   int
}

// put appends the low n bits of v, at most 24.
func (w *writer) put(v uint32, n int) {
	w.acc = w.acc<<n | uint64(v)
	w.n += n
	for w.n >= 8 {
		w.n -= 8
		w.b = append(w.b, byte(w.acc>>w.n))
	}
}

func (w *writer) flush() {
	if w.n > 0 {
		w.put(0, 8-w.n)
	}
}

func crc8(b []byte) (c byte) {
	for _, v := range b {
		c ^= v
		for i := 0; i < 8; i++ {
			c = c<<1 ^ 0x07*(c>>7)
		}
	}
	return c
}

func crc16(b []byte) (c uint16) {
	for _, v := range b {
		c ^= uint16(v) << 8
		for i := 0; i < 8; i++ {
			c = c<<1 ^ 0x8005*(c>>15)
		}
	}
	return c
}
