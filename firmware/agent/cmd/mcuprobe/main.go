// mcuprobe checks whether the PIR still reports after being switched off and on again. Run it on a
// freshly powered camera. It takes no photos. Usage: mcuprobe FIRST_SECONDS SECOND_SECONDS
package main

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"birdcam-agent/mcu"
)

func listen(name string, secs int) {
	n := 0
	for end := time.Now().Add(time.Duration(secs) * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		ev, err := mcu.NextEvent()
		if err != nil {
			fmt.Println(name, "error", err)
			time.Sleep(time.Second)
		} else if len(ev) > 0 {
			n++
			fmt.Printf("%s %s motion=%v %x\n", name, time.Now().Format("15:04:05.0"), mcu.IsMotion(ev), ev)
		}
	}
	fmt.Println(name, "events:", n)
}

func main() {
	first, _ := strconv.Atoi(os.Args[1])
	second, _ := strconv.Atoi(os.Args[2])
	mcu.ClientName = "addx.mcu.probe"
	step := func(what string, err error) {
		info, _ := mcu.Call("get.pir.info", nil)
		fmt.Printf("%s %s: err=%v info=%x\n", time.Now().Format("15:04:05"), what, err, info[:8])
		time.Sleep(300 * time.Millisecond)
	}
	step("start", nil)
	step("sensitivity 100", mcu.SetPIRSensitivity(100))
	step("first on", mcu.SwitchPIR(true))
	listen("first", first)
	step("off", mcu.SwitchPIR(false))
	step("second on", mcu.SwitchPIR(true))
	listen("second", second)
}
