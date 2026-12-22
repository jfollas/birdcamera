package sdkenc

import (
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// The snapshot segment holds a process-shared pthread mutex. After a motion wake, sdkencode takes a
// 640x360 snapshot of its own every second under that mutex, on the same encoder channel. The
// handler of our command does not take it, so the client must. Without it the two swap pictures,
// and sdkencode's loop can hang while holding the mutex. (Seen on the camera 2026-12-22.)
//
// uClibc's NPTL mutex starts with a futex word: 0 free, 1 held, 2 held with waiters. We never sleep
// on it, only poll, so taking it is one compare-and-swap.

const futexWake = 1

// lockMutex takes the mutex, or gives up after wait and reports false.
func lockMutex(word *uint32, wait time.Duration) bool {
	for end := time.Now().Add(wait); !atomic.CompareAndSwapUint32(word, 0, 1); {
		if time.Now().After(end) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
	return true
}

func unlockMutex(word *uint32) {
	if atomic.SwapUint32(word, 0) == 2 {
		syscall.Syscall6(syscall.SYS_FUTEX, uintptr(unsafe.Pointer(word)), futexWake, 1, 0, 0, 0)
	}
}
