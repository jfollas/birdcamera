// snapprobe writes one camera snapshot to stdout: snapprobe [width height]
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"birdcam-agent/sdkenc"
)

func main() {
	w, h := 640, 360
	if len(os.Args) == 3 {
		w, _ = strconv.Atoi(os.Args[1])
		h, _ = strconv.Atoi(os.Args[2])
	}
	t := time.Now()
	jpg, err := sdkenc.Snapshot(w, h, 5*time.Second)
	if err != nil {
		fmt.Fprintln(os.Stderr, "snapshot:", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "%d bytes in %v\n", len(jpg), time.Since(t))
	os.Stdout.Write(jpg)
}
