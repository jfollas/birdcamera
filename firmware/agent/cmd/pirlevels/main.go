// pirlevels finds out which way the motion sensor's sensitivity runs. It tries each number for a while,
// twice, and counts motion events: wave at the camera, always the same way, until it ends. It never
// switches the sensor off, and ends on the last number. Stop the agent's motion photos first.
//
//	pirlevels SECONDS NUMBER...
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"birdcam-agent/mcu"
)

func main() {
	mcu.ClientName = "addx.mcu.probe"
	secs, _ := strconv.Atoi(os.Args[1])
	info, err := mcu.Call("get.pir.info", nil)
	if err != nil || len(info) < 2 {
		fmt.Println("sensor:", err)
		os.Exit(1)
	}
	was := int(info[1])
	fmt.Println("sensitivity was", was)
	list := append([]string(nil), os.Args[2:]...)
	for i := len(os.Args) - 1; i >= 2; i-- { // the second time in reverse, in case the waving changes
		list = append(list, os.Args[i])
	}
	for _, a := range list {
		v, _ := strconv.Atoi(a)
		if err := mcu.EnsurePIR(v); err != nil {
			fmt.Println(v, err)
			continue
		}
		time.Sleep(time.Second)
		mcu.DrainEvents()
		n := 0
		for end := time.Now().Add(time.Duration(secs) * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if ev, _ := mcu.NextEvent(); mcu.IsMotion(ev) {
				n++
			}
		}
		fmt.Printf("%s sensitivity %3d: %d events\n", time.Now().Format("15:04:05"), v, n)
	}
}
