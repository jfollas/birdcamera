// wakeprobe sets up the Wi-Fi chip by hand, for experiments (../../../SLEEP.md). It never puts the camera
// to sleep, switches the PIR off or changes the system state.
//
//	wakeprobe -alarm 3600                      set the wake timer and read it back; 0 = off
//	wakeprobe -addr IP -ws ws://host:9999 -wspath /v1/chip/ID -wsport 9999 -sn ID -token T
//	wakeprobe -wsoff                           make the chip drop its server; do this when done
//	wakeprobe -addr IP -port 9999              the older plain-TCP keepalive; the chip never dialled it
package main

import (
	"flag"
	"fmt"
	"net"
	"os"

	"birdcam-agent/mcu"
)

func main() {
	addr := flag.String("addr", "", "wake-server IPv4 the chip should keep alive (required)")
	port := flag.Int("port", 9999, "wake-server TCP port")
	ka := flag.String("ka", "", "keepalive pattern (default vendor's)")
	wake := flag.String("wake", "", "wakeup pattern (default vendor's)")
	ws := flag.String("ws", "", "server URL: configure the WebSocket client instead of the keepalive")
	wsPath := flag.String("wspath", "/chip", "WebSocket path")
	wsPort := flag.Int("wsport", 9999, "WebSocket port")
	sn := flag.String("sn", "birdcam", "serial sent in AUTH")
	token := flag.String("token", "test", "token sent in AUTH")
	interval := flag.Int("interval", 30, "WebSocket keepalive seconds")
	wsOff := flag.Bool("wsoff", false, "clear the chip's WebSocket config and exit")
	alarm := flag.Int("alarm", -1, "set the wake timer to this many seconds (0 = off), read it back and exit")
	flag.Parse()
	if *alarm >= 0 {
		mcu.ClientName = "addx.mcu.probe"
		before, _ := mcu.GetAlarm()
		err := mcu.SetAlarm(uint32(*alarm))
		after, _ := mcu.GetAlarm()
		fmt.Printf("timer: before %x, after %x, err=%v\n", before, after, err)
		return
	}
	if *wsOff {
		mcu.ClientName = "addx.mcu.probe"
		if err := mcu.ClearWebsocketInfo(); err != nil {
			fmt.Fprintln(os.Stderr, "clear:", err)
			os.Exit(1)
		}
		fmt.Println("cleared set.websocket.info")
		return
	}

	ip := net.ParseIP(*addr)
	if ip == nil || ip.To4() == nil {
		fmt.Fprintln(os.Stderr, "need -addr <IPv4>")
		os.Exit(2)
	}
	mcu.ClientName = "addx.mcu.probe"

	show := func(when string) {
		info, err := mcu.Call("get.wakeup.info", nil)
		fmt.Printf("%-6s get.wakeup.info: err=%v %x\n", when, err, info)
	}
	show("before")

	if *ws != "" {
		if err := mcu.SetWebsocketInfo(mcu.WebsocketConfig{Server: *ws, Addr: ip, Path: *wsPath,
			Token: *token, Serial: *sn, KeepAliveS: uint16(*interval), Port: uint16(*wsPort)}); err != nil {
			fmt.Fprintln(os.Stderr, "set.websocket.info:", err)
			os.Exit(1)
		}
		fmt.Printf("sent set.websocket.info -> %s (%s:%d)\n", *ws, ip, *wsPort)
		show("after")
		return
	}

	err := mcu.SetWifiKeepalive(mcu.KeepaliveConfig{
		Addr: ip, Port: uint16(*port), KeepAlive: *ka, Wakeup: *wake,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "set.wifi.keepalive:", err)
		os.Exit(1)
	}
	fmt.Printf("sent set.wifi.keepalive -> %s:%d\n", ip, *port)
	show("after")
}
