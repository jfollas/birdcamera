// clipdump writes buffered video to stdout as MP4, for checking the camera by hand:
//
//	clipdump <from> <to>    in seconds since boot; negative counts back from now
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"birdcam-agent/mp4"
	"birdcam-agent/sdkenc"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: clipdump <from> <to>")
		os.Exit(2)
	}
	b, _ := os.ReadFile("/proc/uptime")
	up, _ := strconv.ParseFloat(strings.Fields(string(b))[0], 64)
	at := func(s string) time.Duration {
		v, _ := strconv.ParseFloat(s, 64)
		if strings.HasPrefix(s, "-") {
			v += up
		}
		return time.Duration(v * float64(time.Second))
	}
	f, err := sdkenc.Video(at(os.Args[1]), at(os.Args[2]))
	var out []byte
	if err == nil {
		out, err = mp4.Mux(f, sdkenc.VideoW, sdkenc.VideoH, nil)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "uptime %.2f: %d frames, %v to %v, %d bytes\n", up, len(f), f[0].At, f[len(f)-1].At, len(out))
	os.Stdout.Write(out)
}
