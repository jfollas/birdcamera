package main

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"birdcam-agent/mcu"
)

// fakeWakeServer answers one login with reply, or hangs up if reply is empty.
func fakeWakeServer(t *testing.T, reply, header string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		req, err := http.ReadRequest(r)
		if err != nil {
			return
		}
		sum := sha1.Sum([]byte(req.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "+
			base64.StdEncoding.EncodeToString(sum[:])+"\r\n"+header+"\r\n")
		io.ReadFull(r, make([]byte, 20)) // the start of the login
		if reply != "" {
			c.Write(append([]byte{0x81, byte(len(reply))}, reply...))
			io.Copy(io.Discard, r)
		}
	}()
	return ln.Addr().String()
}

// fakeChip records what the chip is told, in order.
func fakeChip(t *testing.T) *[]string {
	calls := &[]string{}
	s, c := setChipServer, clearChipServer
	t.Cleanup(func() { setChipServer, clearChipServer = s, c })
	setChipServer = func(w mcu.WebsocketConfig) error {
		*calls = append(*calls, "set "+w.Server+" "+w.Addr.String()+" "+w.Path+" "+w.Serial)
		return nil
	}
	clearChipServer = func() error { *calls = append(*calls, "clear"); return nil }
	return calls
}

func TestArmChip(t *testing.T) {
	ok := `{"method":"AUTH_RESPONSE","code":0}`
	for _, c := range []struct {
		name, reply, header string
		armed               bool
	}{
		{"accepted", ok, "", true},
		// The reply is 129 bytes without the extra header.
		{"longest reply that fits", ok, "X: " + strings.Repeat("x", 255-129-5) + "\r\n", true},
		{"reply too long", ok, "X: " + strings.Repeat("x", 256-129-5) + "\r\n", false},
		{"refused", `{"method":"AUTH_RESPONSE","code":1}`, "", false},
		{"no code", `{"method":"AUTH_RESPONSE"}`, "", false},
		{"hung up", "", "", false},
	} {
		calls := fakeChip(t)
		addr := fakeWakeServer(t, c.reply, c.header)
		err := armChip(&Config{DeviceID: "cam", Token: "a", WakeToken: "b", WakeURL: "ws://" + addr + "/chip"})
		want := "clear"
		if c.armed {
			want += ",set ws://" + addr + " 127.0.0.1 /chip cam"
		}
		if got := strings.Join(*calls, ","); got != want || (err == nil) != c.armed {
			t.Errorf("%s: %q err=%v, want %q", c.name, got, err, want)
		}
	}
}

func TestChipServerRejectsBadSettings(t *testing.T) {
	for _, c := range [][2]string{{"", "b"}, {"ws://h", "b"}, {"wss://h:9999", "b"}, {"ws://h:443", "b"},
		{"ws://h:0", "b"}, {"http://h:9999", "b"}, {"ws://h:9999", ""}, {"ws://h:9999", "a"}} {
		if _, _, err := chipServer(&Config{DeviceID: "cam", Token: "a", WakeURL: c[0], WakeToken: c[1]}); err == nil {
			t.Errorf("%q %q accepted", c[0], c[1])
		}
	}
}

func TestSleepSetsTheTimerAndDropsAnUnusableServer(t *testing.T) {
	for _, armed := range []bool{true, false} {
		z := sleeperFor(t, "6")
		z.cfg.PIR = false
		calls := fakeChip(t)
		oa, oe := setAlarm, exit
		t.Cleanup(func() { setAlarm, exit = oa, oe })
		var alarm uint32
		setAlarm = func(s uint32) error { alarm = s; return nil }
		code := 0
		exit = func(c int) { code = c }
		z.SetArmed(armed)
		z.sleep(8 * time.Second)
		want := uint32(3600)
		if armed {
			want = 8640 // the timer runs fast
		}
		if b, _ := os.ReadFile(sleepFile); strings.TrimSpace(string(b)) != fmt.Sprint(want) {
			t.Errorf("armed=%v: boot.sh is told %q", armed, b)
		}
		if alarm != want || code != sleepExit {
			t.Errorf("alarm %d exit %d", alarm, code)
		}
		if cleared := len(*calls) == 1; cleared == armed {
			t.Errorf("armed=%v: chip calls %v", armed, *calls)
		}
	}
}
