package sdkenc

import (
	"sync"
	"testing"
	"time"
)

func TestMutex(t *testing.T) {
	var word uint32
	n := 0
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if !lockMutex(&word, 10*time.Second) {
					t.Error("never got the lock")
					return
				}
				n++ // the race detector checks this
				unlockMutex(&word)
			}
		}()
	}
	wg.Wait()
	if n != 160 || word != 0 {
		t.Errorf("n=%d word=%d", n, word)
	}
	word = 2 // held by sdkencode, with a waiter
	if lockMutex(&word, 20*time.Millisecond) || word != 2 {
		t.Error("took a lock that was held")
	}
	unlockMutex(&word)
	if word != 0 {
		t.Error("not released")
	}
}
