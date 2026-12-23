// streamprobe finds out by hand what the encoder can do:
//
//	streamprobe [-ch 0] [-w W -h H -kbps N -fps N -gop N] [-start] [-snap FILE] [-s 10] [-o FILE]
//
// It changes or starts a stream if asked to, then reads it for a while and reports what came. A changed
// stream stays that way until the camera restarts.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"birdcam-agent/sdkenc"
)

func main() {
	ch := flag.Int("ch", sdkenc.Main, "stream: 0 large, 1 small")
	var f sdkenc.Format
	flag.IntVar(&f.W, "w", 0, "width")
	flag.IntVar(&f.H, "h", 0, "height")
	flag.IntVar(&f.Kbps, "kbps", 0, "bitrate")
	flag.IntVar(&f.Fps, "fps", 0, "frames per second")
	flag.IntVar(&f.Gop, "gop", 0, "frames from one key frame to the next")
	start := flag.Bool("start", false, "start the stream as it is")
	snap := flag.String("snap", "", "also save a 1280x720 snapshot here")
	secs := flag.Int("s", 10, "how long to read")
	out := flag.String("o", "", "save the video here, as raw H.264")
	flag.Parse()
	if *ch != sdkenc.Main && *ch != sdkenc.Sub {
		fail(fmt.Errorf("no stream %d", *ch))
	}

	report("before")
	if f != (sdkenc.Format{}) {
		fail(sdkenc.SetFormat(*ch, f))
	} else if *start {
		fail(sdkenc.StartStream(*ch))
	}
	v, err := sdkenc.Follow(*ch)
	fail(err)
	defer v.Close()
	var w *os.File
	if *out != "" {
		w, err = os.Create(*out)
		fail(err)
		defer w.Close()
	}
	var n, keys, bytes, keyBytes int
	var first, last, gap time.Duration
	for end := time.Now().Add(time.Duration(*secs) * time.Second); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
		fs, err := v.Next()
		fail(err)
		for _, f := range fs {
			if n == 0 {
				first = f.At
			} else {
				gap = max(gap, f.At-last)
			}
			last = f.At
			n++
			bytes += len(f.Data)
			if f.Key {
				keys++
				keyBytes += len(f.Data)
			}
			if w != nil {
				w.Write(f.Data)
			}
		}
	}
	report("after")
	if n < 2 {
		fmt.Println("no video came")
	} else {
		d := (last - first).Seconds()
		fmt.Printf("%d frames in %.1f s: %.1f fps, %.0f kbps, longest gap %v, %d key frames of %d bytes on average\n",
			n, d, float64(n-1)/d, float64(bytes)*8/d/1000, gap, keys, keyBytes/max(keys, 1))
	}
	if *snap != "" {
		b, err := sdkenc.Snapshot(1280, 720, sdkenc.MinTimeout)
		fail(err)
		fail(os.WriteFile(*snap, b, 0o600))
		fmt.Printf("snapshot: %d bytes\n", len(b))
	}
}

// report shows free memory and the load.
func report(when string) {
	b, _ := os.ReadFile("/proc/meminfo")
	l, _ := os.ReadFile("/proc/loadavg")
	fmt.Print(when, ": load ", strings.TrimSpace(string(l)))
	for _, s := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(s, "MemFree") || strings.HasPrefix(s, "Cached") {
			fmt.Print("; ", strings.Join(strings.Fields(s), " "))
		}
	}
	fmt.Println()
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
