package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"birdcam-agent/mic"
	"birdcam-agent/sdkenc"
	"birdcam-agent/ws"
)

// Live view: while a cloud wake window is open (see link.go), the camera holds a second WebSocket to
// the cloud (INTERFACES §6a) and is told there how many people watch. While somebody does, it sends
// the encoder's H.264 and the microphone's sound. Otherwise it pushes a small JPEG about once a
// second, which older clients show and which is there before the first viewer's stream is up. Never
// both: every JPEG makes the video skip for up to half a second.

const (
	liveW, liveH = 640, 360
	hdW, hdH     = 1920, 1080
	hdKbps       = 2500

	msgVideo = 1 // H.264 Annex B
	msgSound = 2 // G.711 u-law, 16 kHz mono

	soundChunk    = 200 * time.Millisecond
	pushBuffer    = 64 << 10 // about a second of video
	pushPing      = 30 * time.Second
	pushReadLimit = 90 * time.Second
)

// Vars so that tests can replace them.
var (
	liveSnap            = func() ([]byte, error) { return sdkenc.Snapshot(liveW, liveH, sdkenc.MinTimeout) }
	liveIntervalForTest = 1 * time.Second // between JPEGs
	pushRetry           = 5 * time.Second
	followVideo         = func() (videoSource, error) { return sdkenc.Follow(sdkenc.Sub) }
	followHD            = openHD
	hdSilence           = 3 * time.Second // without a frame: go back to the small stream
)

type liveUploader interface {
	PutLiveFrame([]byte) error
}

type videoSource interface {
	Next() ([]sdkenc.Frame, error)
	Close()
}

type pushConn interface {
	WriteBinary([]byte) error
	WriteText([]byte) error
	SetReadDeadline(time.Time) error
	Read() ([]byte, error)
	Close() error
}

func dialPush(cfg *Config) func() (pushConn, error) {
	return func() (pushConn, error) {
		c, err := ws.Dial(wsURL(cfg.CloudURL)+"/v1/live/push",
			map[string]string{"Authorization": "Bearer " + cfg.Token}, clientTLS(), linkDialTimeout)
		if err != nil {
			return nil, err
		}
		return c, c.SetWriteBuffer(pushBuffer)
	}
}

// Live runs for as long as its window (extended by Wake) is open.
type Live struct {
	up      liveUploader
	enabled bool
	dial    func() (pushConn, error) // nil: JPEGs only

	streaming atomic.Bool

	mu      sync.Mutex
	until   time.Duration // uptime deadline
	running bool
}

func NewLive(up liveUploader, enabled bool) *Live {
	return &Live{up: up, enabled: enabled}
}

// Wake opens or extends the live window by d and starts the loop if it is not already running.
func (lv *Live) Wake(d time.Duration) {
	if lv == nil || !lv.enabled || lv.up == nil {
		return
	}
	lv.mu.Lock()
	if end := uptime() + d; end > lv.until {
		lv.until = end
	}
	start := !lv.running
	if start {
		lv.running = true
	}
	lv.mu.Unlock()
	if start {
		go lv.run()
	}
}

func (lv *Live) run() {
	log.Printf("live: started")
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		if lv.dial != nil {
			lv.push(stop)
		}
	}()
	sent, failed := 0, 0
	for {
		lv.mu.Lock()
		if uptime() >= lv.until { // window closed; flip running under the same lock as the stop test
			lv.mu.Unlock()
			close(stop)
			<-stopped
			lv.mu.Lock()
			again := uptime() < lv.until // woken while stopping
			lv.running = again
			lv.mu.Unlock()
			if again {
				go lv.run()
			}
			break
		}
		lv.mu.Unlock()

		if lv.streaming.Load() {
			// no JPEGs
		} else if jpg, err := liveSnap(); err != nil {
			if failed++; failed <= 3 {
				log.Printf("live: snapshot: %v", err)
			}
		} else if err := lv.up.PutLiveFrame(jpg); err != nil {
			if failed++; failed <= 3 {
				log.Printf("live: upload: %v", err)
			}
		} else {
			sent++
		}
		time.Sleep(liveIntervalForTest)
	}
	log.Printf("live: stopped after %d pictures", sent)
}

// push keeps the stream's connection up until stop closes.
func (lv *Live) push(stop <-chan struct{}) {
	for fails := 0; ; {
		c, err := lv.dial()
		if err == nil {
			err = lv.stream(c, stop)
			c.Close()
			lv.streaming.Store(false)
			fails = 0
		}
		if err != nil {
			if fails++; fails <= 3 {
				log.Printf("live: stream: %v", err)
			}
		}
		select {
		case <-stop:
			return
		case <-time.After(pushRetry):
		}
	}
}

// stream sends video and sound whenever somebody watches. It returns nil when stop closes.
func (lv *Live) stream(c pushConn, stop <-chan struct{}) error {
	var viewers atomic.Int32
	var wantHD atomic.Bool
	lost := make(chan error, 1)
	go func() {
		for {
			c.SetReadDeadline(time.Now().Add(pushReadLimit))
			b, err := c.Read()
			if err != nil {
				lost <- err
				return
			}
			var m struct {
				T  string `json:"t"`
				N  int32  `json:"n"`
				HD bool   `json:"hd"`
			}
			if json.Unmarshal(b, &m) == nil && m.T == "viewers" {
				wantHD.Store(m.HD)
				viewers.Store(m.N)
			}
		}
	}()

	var (
		video    videoSource
		level    *mic.Leveler
		heard    time.Duration // sound has been sent up to here
		retryAt  time.Time
		lastPing = time.Now()
		frames   int
		tick     = time.NewTicker(25 * time.Millisecond)

		isHD    bool          // video is the large stream
		lastAt  time.Duration // of the last frame sent
		lastNew time.Time     // when it was sent
		other   videoSource   // the stream to change to at its next key frame
		opening bool
		opened  = make(chan videoSource, 1)
		hdAt    time.Time // not before this
	)
	defer tick.Stop()
	defer func() {
		if opening {
			go func() {
				if v := <-opened; v != nil {
					v.Close()
				}
			}()
		}
	}()
	closeOther := func() {
		if other != nil {
			other.Close()
			other = nil
		}
	}
	end := func() {
		closeOther()
		isHD = false
		if video != nil {
			video.Close()
			video = nil
			log.Printf("live: sent %d video frames", frames)
		}
		lv.streaming.Store(false)
	}
	defer end()
	send := func(fs []sdkenc.Frame) error {
		for _, f := range fs {
			if f.Key {
				f.Data = sdkenc.LowDelay(f.Data)
			}
			if err := c.WriteBinary(liveMsg(msgVideo, f.Key, f.At, f.Data)); err != nil {
				return err
			}
			frames++
			lastAt, lastNew = f.At, time.Now()
			lv.streaming.Store(true)
		}
		return nil
	}
	for {
		select {
		case <-stop:
			return nil
		case err := <-lost:
			return err
		case <-tick.C:
		}
		if time.Since(lastPing) > pushPing {
			lastPing = time.Now()
			if err := c.WriteText([]byte(`{"t":"ping"}`)); err != nil {
				return err
			}
		}
		if viewers.Load() == 0 {
			end()
			continue
		}
		if video == nil {
			if time.Now().Before(retryAt) {
				continue
			}
			v, err := followVideo()
			if err != nil {
				log.Printf("live: video: %v", err)
				retryAt = time.Now().Add(5 * time.Second)
				continue
			}
			video, level, heard, frames, lastNew = v, &mic.Leveler{}, 0, 0, time.Now()
		}
		next, err := video.Next()
		if err == nil && isHD && time.Since(lastNew) > hdSilence {
			err = errors.New("no large pictures")
		}
		if err != nil {
			log.Printf("live: video: %v", err)
			if isHD { // the small stream may still work
				hdAt = time.Now().Add(30 * time.Second)
			} else {
				retryAt = time.Now().Add(5 * time.Second)
			}
			end()
			continue
		}
		if err := send(next); err != nil {
			return err
		}

		// Change between the small and the large stream without a gap: open the other one, then go over
		// at a key frame.
		select {
		case other = <-opened:
			opening = false
			if other == nil {
				hdAt = time.Now().Add(30 * time.Second)
			}
		default:
		}
		if want := wantHD.Load(); want == isHD {
			closeOther()
		} else if other == nil && !opening && (!want || time.Now().After(hdAt)) {
			opening = true
			go func() {
				open := followVideo
				if want {
					open = followHD
				}
				v, err := open()
				if err != nil {
					log.Printf("live: video: %v", err)
					v = nil
				}
				opened <- v
			}()
		} else if other != nil {
			fs, err := other.Next()
			if err != nil {
				log.Printf("live: video: %v", err)
				closeOther()
				hdAt = time.Now().Add(30 * time.Second)
			}
			for i, f := range fs {
				if f.Key && f.At > lastAt-500*time.Millisecond { // not an old one from before
					video.Close()
					video, other, isHD, lastNew = other, nil, want, time.Now()
					log.Printf("live: large pictures: %v at %.1f", isHD, uptime().Seconds())
					if err := send(fs[i:]); err != nil {
						return err
					}
					break
				}
			}
		}
		if heard == 0 {
			if len(next) == 0 {
				continue
			}
			heard = next[0].At // the sound starts with the video
		}
		now := latestSound()
		if now-heard > 3*time.Second { // the connection was too slow, or there was no sound
			heard = now - soundChunk
		}
		for ; now-heard >= soundChunk; heard += soundChunk {
			x := bufferedSound(heard, heard+soundChunk)
			if x == nil {
				continue
			}
			level.Next(x)
			if err := c.WriteBinary(liveMsg(msgSound, true, heard, mic.ULaw(x))); err != nil {
				return err
			}
		}
	}
}

// liveMsg is a message as INTERFACES §6a describes it: kind, flags (1 = key frame), milliseconds since
// boot as a big-endian uint32, then the data.
func liveMsg(kind byte, key bool, at time.Duration, data []byte) []byte {
	b := make([]byte, 6, 6+len(data))
	b[0] = kind
	if key {
		b[1] = 1
	}
	binary.BigEndian.PutUint32(b[2:], uint32(at.Milliseconds()))
	return append(b, data...)
}
