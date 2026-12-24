// Package speaker plays short sounds on the camera's speaker.
//
// Sound goes to /dev/dsp, beside the microphone's. The calls and their layouts come from the vendor's
// libimp.so (__ao_dev_init and what plays its frames). The driver does not switch the speaker's
// amplifier on; that is pin 63, SPEAK_POWER_GPIO_PIN in the vendor's sdkencode.
package speaker

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	Rate = 16000 // samples per second, mono, 16 bits

	setParam      = 0x4008506f // rate uint32, bits uint16, channels uint16
	enableStream  = 0x4004505e
	disableStream = 0x4004505f
	sendStream    = 0x40085063 // buffer, size

	block = 640                    // samples per write, 40 ms
	tail  = 300 * time.Millisecond // before the power goes off, so the end is not cut

	pin = "63"
)

// ErrBusy means that a sound is still playing.
var ErrBusy = errors.New("busy")

var playing sync.Mutex

// Vars so that tests can replace them.
var (
	gpio    = "/sys/class/gpio"
	openDSP = func() (output, error) { return openDevice("/dev/dsp") }
)

type output interface {
	Write([]int16) error // exactly one block
	Close()
}

// Play plays x and returns when it is over.
func Play(x []int16) error {
	if !playing.TryLock() {
		return ErrBusy
	}
	defer playing.Unlock()
	out, err := openDSP()
	if err != nil {
		return err
	}
	defer out.Close()
	defer power(false)
	if err := power(true); err != nil {
		return err
	}
	start, n := time.Now(), 0
	for ; n < len(x); n += block {
		b := make([]int16, block)
		copy(b, x[n:])
		if err := out.Write(b); err != nil {
			return fmt.Errorf("speaker: %w", err)
		}
	}
	// The driver takes blocks before it plays them.
	time.Sleep(time.Until(start.Add(time.Duration(n)*time.Second/Rate + tail)))
	return nil
}

// power switches the amplifier.
func power(on bool) error {
	dir := gpio + "/gpio" + pin
	if _, err := os.Stat(dir); err != nil {
		if !on {
			return nil
		}
		if err := put(gpio+"/export", pin); err != nil {
			return fmt.Errorf("speaker power: %w", err)
		}
	}
	v := "low" // sets the direction and the level in one step
	if on {
		v = "high"
	}
	if err := put(dir+"/direction", v); err != nil {
		return fmt.Errorf("speaker power: %w", err)
	}
	return nil
}

func put(path, s string) error {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(s)
	return errors.Join(err, f.Close())
}

type device int

func openDevice(path string) (output, error) {
	fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("speaker: %w", err)
	}
	format := struct {
		rate           uint32
		bits, channels uint16
	}{Rate, 16, 1}
	if err = ioctlPtr(fd, setParam, unsafe.Pointer(&format)); err == nil {
		err = ioctl(fd, enableStream, 1)
	}
	if err != nil {
		syscall.Close(fd)
		return nil, fmt.Errorf("speaker: %w", err)
	}
	return device(fd), nil
}

func (d device) Write(x []int16) error {
	// x is on the heap, as it came through an interface, so it does not move.
	a := [2]uint32{uint32(uintptr(unsafe.Pointer(&x[0]))), uint32(2 * len(x))} // the camera is 32-bit
	err := ioctlPtr(int(d), sendStream, unsafe.Pointer(&a))
	runtime.KeepAlive(x)
	return err
}

func (d device) Close() {
	ioctl(int(d), disableStream, 1)
	syscall.Close(int(d))
}

// ioctlPtr converts the pointer inside the call: only there does Go keep it valid.
func ioctlPtr(fd int, req uintptr, arg unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(arg)); e != 0 {
		return e
	}
	return nil
}

func ioctl(fd int, req, arg uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, arg); e != 0 {
		return e
	}
	return nil
}
