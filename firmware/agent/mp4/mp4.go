// Package mp4 wraps H.264 frames in a minimal MP4 file: one video track, no audio.
package mp4

import (
	"bytes"
	"encoding/binary"
	"errors"
	"time"

	"birdcam-agent/sdkenc"
)

const timescale = 90000

// Mux builds the file. The first frame must be a key frame with its parameter sets.
func Mux(frames []sdkenc.Frame, w, h int) ([]byte, error) {
	var sps, pps, mdat []byte
	var sizes, syncs, stts [][]byte
	var total uint32
	ticks := func(d time.Duration) int64 { return int64(d) * 9 / 100000 }
	for i, f := range frames {
		start := len(mdat)
		for _, n := range nals(f.Data) {
			switch n[0] & 0x1f {
			case 7:
				if sps == nil {
					sps = n
				}
			case 8:
				if pps == nil {
					pps = n
				}
			case 1, 5:
				mdat = append(append(mdat, u32(uint32(len(n)))...), n...)
			}
		}
		if len(mdat) == start {
			return nil, errors.New("frame without a picture")
		}
		sizes = append(sizes, u32(uint32(len(mdat)-start)))
		if f.Key {
			syncs = append(syncs, u32(uint32(i+1)))
		}
		// Each frame lasts until the next; the last is given the usual 1/15 s.
		d := int64(timescale / 15)
		if i+1 < len(frames) {
			if d = ticks(frames[i+1].At) - ticks(f.At); d < 1 {
				d = 1
			}
		}
		stts = append(stts, u32(1, uint32(d)))
		total += uint32(d)
	}
	if len(sps) < 4 || pps == nil || !frames[0].Key {
		return nil, errors.New("video does not start with a key frame")
	}

	matrix := u32(0x10000, 0, 0, 0, 0x10000, 0, 0, 0, 0x40000000)
	count := func(l [][]byte) []byte { return u32(uint32(len(l))) }
	all := func(l [][]byte) []byte { return bytes.Join(l, nil) }

	avcC := box("avcC", []byte{1, sps[1], sps[2], sps[3], 0xff, 0xe1}, u16(len(sps)), sps, []byte{1}, u16(len(pps)), pps)
	avc1 := box("avc1", u32(0), u16(0), u16(1), make([]byte, 16), u16(w), u16(h),
		u32(72<<16, 72<<16, 0), u16(1), make([]byte, 32), u16(24), u16(0xffff), avcC)

	ftyp := box("ftyp", []byte("isom"), u32(0x200), []byte("isomiso2avc1mp41"))
	moov := func(offset int) []byte {
		stbl := box("stbl",
			box("stsd", u32(0, 1), avc1),
			box("stts", u32(0), count(stts), all(stts)),
			box("stss", u32(0), count(syncs), all(syncs)),
			box("stsc", u32(0, 1, 1, uint32(len(frames)), 1)),
			box("stsz", u32(0, 0), count(sizes), all(sizes)),
			box("stco", u32(0, 1, uint32(offset))))
		minf := box("minf", box("vmhd", u32(1, 0, 0)),
			box("dinf", box("dref", u32(0, 1), box("url ", u32(1)))), stbl)
		mdia := box("mdia", box("mdhd", u32(0, 0, 0, timescale, total), u16(0x55c4), u16(0)),
			box("hdlr", u32(0, 0), []byte("vide"), u32(0, 0, 0), []byte{0}), minf)
		trak := box("trak", box("tkhd", u32(3, 0, 0, 1, 0, total, 0, 0, 0, 0), matrix,
			u32(uint32(w)<<16, uint32(h)<<16)), mdia)
		return box("moov", box("mvhd", u32(0, 0, 0, timescale, total, 0x10000, 0x1000000, 0, 0), matrix,
			make([]byte, 24), u32(2)), trak)
	}
	offset := len(ftyp) + len(moov(0)) + 8
	return bytes.Join([][]byte{ftyp, moov(offset), box("mdat", mdat)}, nil), nil
}

// nals splits Annex B data at its start codes.
func nals(b []byte) [][]byte {
	var out [][]byte
	sep := []byte{0, 0, 1}
	i := bytes.Index(b, sep)
	for i >= 0 {
		b = b[i+3:]
		i = bytes.Index(b, sep)
		n := b
		if i >= 0 {
			n = b[:i]
		}
		if n = bytes.TrimRight(n, "\x00"); len(n) > 0 {
			out = append(out, n)
		}
	}
	return out
}

func box(kind string, parts ...[]byte) []byte {
	body := bytes.Join(parts, nil)
	return append(append(u32(uint32(len(body)+8)), kind...), body...)
}

func u16(v int) []byte { return []byte{byte(v >> 8), byte(v)} }

func u32(vs ...uint32) []byte {
	b := make([]byte, 0, 4*len(vs))
	for _, v := range vs {
		b = binary.BigEndian.AppendUint32(b, v)
	}
	return b
}
