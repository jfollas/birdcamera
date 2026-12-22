// snaptime measures sdkencode's snapshot latency. It prints timings and sizes; no picture is kept.
package main

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"os"
	"strconv"
	"time"

	"birdcam-agent/sdkenc"
)

func main() {
	n, _ := strconv.Atoi(os.Args[1])
	timeout, _ := time.ParseDuration(os.Args[2])
	for i := 0; i < n; i++ {
		t := time.Now()
		j, err := sdkenc.Snapshot(1280, 720, timeout)
		d := time.Since(t)
		up, _ := os.ReadFile("/proc/uptime")
		c, _ := jpeg.DecodeConfig(bytes.NewReader(j))
		fmt.Printf("up=%.5s took=%4dms %dx%d %d bytes err=%v\n", up, d.Milliseconds(), c.Width, c.Height, len(j), err)
		time.Sleep(200 * time.Millisecond)
	}
}
