package mp4

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"birdcam-agent/sdkenc"
)

func TestMux(t *testing.T) {
	sc := []byte{0, 0, 0, 1}
	key := bytes.Join([][]byte{nil, {0x67, 0x64, 0, 0x16, 9}, {0x68, 1, 2}, {0x65, 7, 7, 7}}, sc)
	p := append(append([]byte{}, sc...), 0x41, 5, 5)
	b, err := Mux([]sdkenc.Frame{{Key: true, At: time.Second, Data: key}, {At: 1100 * time.Millisecond, Data: p}}, 640, 360, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The chunk offset must point at the first picture, stored with its length.
	i := bytes.Index(b, []byte("stco"))
	off := binary.BigEndian.Uint32(b[i+12:])
	if want := []byte{0, 0, 0, 4, 0x65, 7, 7, 7, 0, 0, 0, 3, 0x41, 5, 5}; !bytes.Equal(b[off:], want) {
		t.Errorf("media data is %x", b[off:])
	}
	i = bytes.Index(b, []byte("stts"))
	if d := binary.BigEndian.Uint32(b[i+16:]); d != 9000 {
		t.Errorf("first frame lasts %d ticks", d)
	}
	if _, err := Mux([]sdkenc.Frame{{Data: p}}, 640, 360, nil); err == nil {
		t.Error("accepted video without a key frame")
	}
}
