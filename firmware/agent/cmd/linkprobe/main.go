// linkprobe dials the cloud link like the agent does, sends hello, and prints every frame it
// receives (wakes, pongs). A manual test tool for the WebSocket link — not run on the camera.
//
//	linkprobe <ws-or-wss-url> <device-token>
//
// e.g. linkprobe ws://127.0.0.1:8787/v1/link testtoken
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"birdcam-agent/ws"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: linkprobe <url> <token>")
		os.Exit(2)
	}
	url, token := os.Args[1], os.Args[2]
	conn, err := ws.Dial(url, map[string]string{"Authorization": "Bearer " + token}, nil, 15*time.Second)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dial:", err)
		os.Exit(1)
	}
	defer conn.Close()
	hello, _ := json.Marshal(map[string]any{"t": "hello", "fw": "linkprobe", "uptimeS": 0})
	if err := conn.WriteText(hello); err != nil {
		fmt.Fprintln(os.Stderr, "hello:", err)
		os.Exit(1)
	}
	fmt.Println("connected; sent hello, waiting for frames (Ctrl-C to stop)")
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for range t.C {
			_ = conn.WriteText([]byte(`{"t":"ping"}`))
		}
	}()
	for {
		conn.SetReadDeadline(time.Now().Add(5 * time.Minute))
		data, err := conn.Read()
		if err != nil {
			fmt.Fprintln(os.Stderr, "read:", err)
			return
		}
		fmt.Printf("%s  %s\n", time.Now().Format("15:04:05"), data)
	}
}
