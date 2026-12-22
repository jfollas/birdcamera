// Package sdkenc talks to the vendor's running sdkencode process, which owns the sensor.
//
// Protocol (recovered from sdk_sync_server.c in the stock sdkencode, build 260423):
//   - unix stream socket; each request is {int32 cmd, int32 payloadLen} + payload, little-endian
//   - the server handles one client per socket, so connections are kept short
//   - cmd 12 {int32 width, int32 height}: encode one JPEG (quality 75, max 1280x720) from
//     framesource 1. No reply; the result appears in a SysV shared memory segment.
package sdkenc

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	Socket = "/tmp/local_socket"

	cmdSnapJPEG = 12

	// Snapshot segment: JPEG bytes, a pthread mutex, then three int32 fields.
	snapShmSize = 0x28024
	snapBufSize = 0x28000
	offMutex    = 0x28000
	offBufSize  = 0x28018
	offPicLen   = 0x2801c
	offStatus   = 0x28020
	statusReady = 2

	sysIPC   = 4117 // MIPS o32 ipc(2); this kernel has no direct shmat syscall
	ipcSHMAT = 21
	ipcSHMDT = 22
)

// MinTimeout outlasts sdkencode's own 2 s wait for a frame. Giving up sooner would release the lock
// while it is still working on the request.
const MinTimeout = 3 * time.Second

// ErrBusy means sdkencode kept the snapshot buffer locked.
var ErrBusy = errors.New("snapshot buffer stayed locked")

// Snapshot requests one JPEG and returns a copy of it.
func Snapshot(w, h int, timeout time.Duration) ([]byte, error) {
	id, err := findSnapShm()
	if err != nil {
		return nil, err
	}
	var base uintptr
	if _, _, e := syscall.Syscall6(sysIPC, ipcSHMAT, uintptr(id), 0, uintptr(unsafe.Pointer(&base)), 0, 0); e != 0 {
		return nil, fmt.Errorf("shmat: %w", e)
	}
	defer syscall.Syscall6(sysIPC, ipcSHMDT, 0, 0, 0, base, 0)
	mem := unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&base))), snapShmSize)

	// Guards against a different sdkencode build with another layout.
	if n := binary.LittleEndian.Uint32(mem[offBufSize:]); n != snapBufSize {
		return nil, fmt.Errorf("unexpected snapshot buffer size %#x", n)
	}
	if timeout < MinTimeout {
		timeout = MinTimeout
	}
	lock := (*uint32)(unsafe.Pointer(&mem[offMutex]))
	if !lockMutex(lock, timeout) {
		return nil, ErrBusy
	}
	defer unlockMutex(lock)
	status := (*int32)(unsafe.Pointer(&mem[offStatus]))
	atomic.StoreInt32(status, 0) // drop any earlier result

	c, err := net.DialTimeout("unix", Socket, 2*time.Second)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(timeout))
	var req [16]byte
	for i, v := range []uint32{cmdSnapJPEG, 8, uint32(w), uint32(h)} {
		binary.LittleEndian.PutUint32(req[4*i:], v)
	}
	if _, err := c.Write(req[:]); err != nil {
		return nil, err
	}

	for end := time.Now().Add(timeout); atomic.LoadInt32(status) != statusReady; {
		if time.Now().After(end) {
			return nil, errors.New("snapshot timed out")
		}
		time.Sleep(10 * time.Millisecond)
	}
	n := int(binary.LittleEndian.Uint32(mem[offPicLen:]))
	if n < 4 || n > snapBufSize {
		return nil, fmt.Errorf("bad snapshot length %d", n)
	}
	jpg := append([]byte(nil), mem[:n]...)
	if jpg[0] != 0xFF || jpg[1] != 0xD8 {
		return nil, errors.New("snapshot is not a JPEG")
	}
	return jpg, nil
}

// findSnapShm locates the segment by its size: the ftok key depends on rootfs inode numbers.
func findSnapShm() (int, error) {
	b, err := os.ReadFile("/proc/sysvipc/shm")
	if err != nil {
		return 0, err
	}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) > 3 && f[3] == strconv.Itoa(snapShmSize) {
			return strconv.Atoi(f[1])
		}
	}
	return 0, errors.New("sdkencode snapshot segment not found")
}
