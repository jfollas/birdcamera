// Package sdkenc talks to the vendor's running sdkencode process, which owns the sensor.
//
// Protocol (recovered from sdk_sync_server.c in the stock sdkencode, build 260423):
//   - unix stream socket; each request is {int32 cmd, int32 payloadLen} + payload, little-endian
//   - the server handles one client per socket, so connections are kept short
//   - cmd 12 {int32 width, int32 height}: encode one JPEG (quality 75, max 1280x720) from
//     framesource 1. No reply; the result appears in a SysV shared memory segment.
//   - cmd 11 {uint8 channel}: start a stream with the settings it has. No reply.
//   - cmd 10 {int32 channel, 9 x int32}: change a stream's settings and (re)start it. No reply.
//     There is no command to stop a stream.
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

	cmdSetFormat = 10
	cmdStart     = 11
	cmdSnapJPEG  = 12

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

	shmRDONLY = 0o10000
)

// MinTimeout outlasts sdkencode's own 2 s wait for a frame. Giving up sooner would release the lock
// while it is still working on the request.
const MinTimeout = 3 * time.Second

// ErrBusy means sdkencode kept the snapshot buffer locked.
var ErrBusy = errors.New("snapshot buffer stayed locked")

// Snapshot requests one JPEG and returns a copy of it.
func Snapshot(w, h int, timeout time.Duration) ([]byte, error) {
	id, err := findShm(snapShmSize)
	if err != nil {
		return nil, err
	}
	mem, detach, err := attach(id, snapShmSize, false)
	if err != nil {
		return nil, err
	}
	defer detach()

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

	c, err := request(timeout, cmdSnapJPEG, w, h)
	if err != nil {
		return nil, err
	}
	defer c.Close()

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

// request sends a command. The caller closes the connection, once the command has been carried out.
func request(timeout time.Duration, cmd int, args ...int) (net.Conn, error) {
	c, err := net.DialTimeout("unix", Socket, 2*time.Second)
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(timeout))
	b := binary.LittleEndian.AppendUint32(nil, uint32(cmd))
	b = binary.LittleEndian.AppendUint32(b, uint32(4*len(args)))
	for _, v := range args {
		b = binary.LittleEndian.AppendUint32(b, uint32(v))
	}
	if _, err := c.Write(b); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// Format is a stream's settings. Zero leaves a value as it is.
type Format struct{ W, H, Kbps, Fps, Gop int }

// SetFormat changes a stream and starts it if it is not running. A change of size, rate or key frame
// distance restarts it.
func SetFormat(ch int, f Format) error {
	const sameCodec, sameRateControl = 4, 3
	return tell(cmdSetFormat, ch, f.W, f.H, f.Kbps, f.Fps, f.Gop, 0, 0, sameCodec, sameRateControl)
}

// StartStream starts a stream with the settings that sdkencode has for it.
func StartStream(ch int) error { return tell(cmdStart, ch) }

func tell(cmd int, args ...int) error {
	c, err := request(MinTimeout, cmd, args...)
	if err != nil {
		return err
	}
	time.Sleep(500 * time.Millisecond) // it does not answer
	return c.Close()
}

// attach maps a shared memory segment.
func attach(id, size int, readOnly bool) (mem []byte, detach func(), err error) {
	flags := uintptr(0)
	if readOnly {
		flags = shmRDONLY
	}
	var base uintptr
	if _, _, e := syscall.Syscall6(sysIPC, ipcSHMAT, uintptr(id), flags, uintptr(unsafe.Pointer(&base)), 0, 0); e != 0 {
		return nil, nil, fmt.Errorf("shmat: %w", e)
	}
	mem = unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&base))), size)
	return mem, func() { syscall.Syscall6(sysIPC, ipcSHMDT, 0, 0, 0, base, 0) }, nil
}

// findShm locates a segment by its size: the ftok keys depend on rootfs inode numbers.
func findShm(size int) (int, error) {
	b, err := os.ReadFile("/proc/sysvipc/shm")
	if err != nil {
		return 0, err
	}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) > 3 && f[3] == strconv.Itoa(size) {
			return strconv.Atoi(f[1])
		}
	}
	return 0, fmt.Errorf("sdkencode segment of %d bytes not found", size)
}
