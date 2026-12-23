package sdkenc

import (
	"bytes"
	"errors"
)

// LowDelay returns a key frame whose parameter set also says that pictures are shown in the order they
// are sent, which is so but which the encoder leaves out. Without it, hardware decoders hold back
// several pictures after every key frame. A frame it does not understand is returned as it is.
func LowDelay(frame []byte) []byte {
	const start = "\x00\x00\x00\x01"
	if !bytes.HasPrefix(frame, []byte(start)) {
		return frame
	}
	n := bytes.Index(frame[4:], []byte(start))
	if n < 1 || frame[4]&0x1f != 7 {
		return frame
	}
	sps, err := orderedSPS(frame[4 : 4+n])
	if err != nil {
		return frame
	}
	out := make([]byte, 0, len(frame)+8)
	out = append(out, start...)
	out = append(out, sps...)
	return append(out, frame[4+n:]...)
}

var errSPS = errors.New("unsupported parameter set")

// orderedSPS adds the bitstream restrictions of H.264 annex E to a sequence parameter set.
func orderedSPS(nal []byte) ([]byte, error) {
	r := &bitReader{}
	zeros := 0
	for _, b := range nal[1:] { // without the emulation prevention bytes
		if zeros >= 2 && b == 3 {
			zeros = 0
			continue
		}
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
		for i := 7; i >= 0; i-- {
			r.bits = append(r.bits, b>>i&1)
		}
	}
	profile := r.u(8)
	r.u(16)
	r.ue()
	if profile == 100 {
		if r.ue() != 1 { // chroma format 4:2:0
			return nil, errSPS
		}
		r.ue()
		r.ue()
		r.u(1)
		if r.u(1) != 0 { // scaling lists
			return nil, errSPS
		}
	} else if profile != 66 && profile != 77 {
		return nil, errSPS
	}
	r.ue()
	if r.ue() != 2 { // only this order type rules out reordering
		return nil, errSPS
	}
	refs := r.ue()
	r.u(1)
	r.ue()
	r.ue()
	if r.u(1) == 0 { // interlaced
		return nil, errSPS
	}
	r.u(1)
	if r.u(1) == 1 { // cropping
		for i := 0; i < 4; i++ {
			r.ue()
		}
	}
	w := &bitWriter{}
	if r.u(1) == 1 {
		if r.u(1) == 1 && r.u(8) == 255 { // aspect ratio
			r.u(32)
		}
		if r.u(1) == 1 { // overscan
			r.u(1)
		}
		if r.u(1) == 1 { // signal type
			r.u(4)
			if r.u(1) == 1 {
				r.u(24)
			}
		}
		if r.u(1) == 1 { // chroma location
			r.ue()
			r.ue()
		}
		if r.u(1) == 1 { // timing
			r.u(32)
			r.u(33)
		}
		if r.u(2) != 0 { // buffering models
			return nil, errSPS
		}
		r.u(1)
		if r.at >= len(r.bits) || r.u(1) != 0 { // there are restrictions already
			return nil, errSPS
		}
		w.bits = append(w.bits, r.bits[:r.at-1]...)
	} else if r.at <= len(r.bits) && r.at > 0 {
		w.bits = append(w.bits, r.bits[:r.at-1]...)
		w.bits = append(w.bits, 1, 0, 0, 0, 0, 0, 0, 0, 0)
	}
	if r.at > len(r.bits) {
		return nil, errSPS
	}
	w.bits = append(w.bits, 1, 1)                            // restrictions follow; motion may cross the edges
	for _, v := range []int{0, 0, 15, 15, 0, max(refs, 1)} { // limits (0: none), then reordered and stored pictures
		w.ue(v)
	}
	w.bits = append(w.bits, 1)
	for len(w.bits)%8 != 0 {
		w.bits = append(w.bits, 0)
	}
	out := []byte{nal[0]}
	zeros = 0
	for i := 0; i < len(w.bits); i += 8 {
		var b byte
		for _, x := range w.bits[i : i+8] {
			b = b<<1 | x
		}
		if zeros >= 2 && b <= 3 {
			out = append(out, 3)
			zeros = 0
		}
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
		out = append(out, b)
	}
	return out, nil
}

// bitReader reads zeros past the end; at then exceeds the length.
type bitReader struct {
	bits []byte
	at   int
}

func (r *bitReader) u(n int) int {
	v := 0
	for ; n > 0; n-- {
		v <<= 1
		if r.at < len(r.bits) {
			v |= int(r.bits[r.at])
		}
		r.at++
	}
	return v
}

func (r *bitReader) ue() int {
	n := 0
	for r.u(1) == 0 {
		if n++; n > 24 {
			r.at = len(r.bits) + 1
			return 0
		}
	}
	return 1<<n - 1 + r.u(n)
}

type bitWriter struct{ bits []byte }

func (w *bitWriter) ue(v int) {
	v++
	n := 0
	for v>>n > 1 {
		n++
	}
	for i := 0; i < n; i++ {
		w.bits = append(w.bits, 0)
	}
	for ; n >= 0; n-- {
		w.bits = append(w.bits, byte(v>>n&1))
	}
}
