# Sleep mode: how the vendor does it

From reading `dev_app`, `dev_mcu_test`, `dev_mcu_daemon` and the saved serial log (2026-12-22).
First test on the camera, 2026-12-22 13:21: **sleep and timer wake work** (results below).

## Model
Sleep is a power-off of the main processor. The small MCU/Wi-Fi chip (Hi3861L) stays on, watches the
PIR, button, USB and a timer, and powers the processor back up. Every wake is a full boot: RAM and
anything unsynced on the SD card are lost.

## Vendor sequence (`standby_force_enter` -> `standby_power_off` -> `product_system_power_off`)
1. Finish uploads, stop webrtc.
2. Set the wake timer if one is wanted: `signal.addx.mcu.set.alarm`.
3. Optional cloud keep-alive ("Standby with netpattern"). It has a path without it
   ("Standby directly"), which is the one we want.
4. Send system state **0** (standby): `signal.addx.mcu.set.system.state`, one byte.

Other states seen: 3 restart; 7 "ultra deep sleep"; 8, 9, 0xb, 0xc factory test/other; 4 and 10 are
alternatives to 0 in special cases. **Do not use 7:** what wakes it is unknown. In the test tool it
is sent together with charger-off/bypass, which looks like a shipping mode.

## Wake timer message (7 bytes)
| Byte | Meaning |
|---|---|
| 0 | 1 = on |
| 1-4 | seconds, little-endian. A delay from now: 120 woke it after about 117 s |
| 5 | unknown |
| 6 | kind: 0, 1 or 3 in the vendor app |

`--alarm_info` reads it back. **`dev_mcu_test --alarm_set 1 <s>` only works up to 255 s:** it keeps the
low byte, so 300 becomes 44 and 3600 becomes 16. The chip itself takes the full number (300, 3600 and
86400 read back correctly, 2026-12-23), so the agent sends the message directly (`agent/mcu/alarm.go`).

## Wake reason
`/tmp/wakeup_type`, written by the MCU daemon at boot. Numbers follow the vendor's name list:
0 PIR, 1 remote, 2 button (network setup), 5 USB, 6 timer, 7 low battery, 8 power on, 9 watchdog,
16 auto power-on after charging, 18 processor restart. 8 and 9 fit the log; 6 was confirmed by our test.

## Evidence that it works on this unit
In the serial log, under the vendor app: 212 boots with reason 0 (PIR). Before 23 of them the log was
quiet for over 60 s (longest 527 s). The vendor's first video frame is stamped about 0.39 s.

## Test 1 (USB plugged in, `dev_app` not running)
`dev_mcu_test --alarm_set 1 120`, `sync`, `dev_mcu_test --system_state 0`.
- SSH died at once; the camera booted about 117 s later with reason 6.
- Agent started 2 s after boot, online about 7 s after boot.
- The timer is one-shot: it reads back as off after the wake, so set it before every sleep.
- The Wi-Fi chip still answered some pings during sleep, so it stays on the network. That costs power.
- The clock restarted at 1970-01-01 00:16, which matches the MCU clock running since its own last
  start, sleep included. Setting the MCU clock (`ADDX_MCU_SetRtcTime`) may keep time across sleep.
- The SD card reported "not properly unmounted": unmount it before sleeping.

## Test 2: motion wake (13:30, USB plugged in, motion photos off)
Same commands. A person walked past; the camera was back about 44 s after going to sleep with
reason 0 (PIR), well before the 120 s backup timer.

## Our implementation (`agent/sleep.go`, `sleep_now` in `device/boot.sh`)
Installed on the camera 2026-12-22. Off unless `sleep = on`.

- Motion wake: photo first, then upload, check in, sleep. No photo if `pir` is off or the last photo
  was under `pir_cooldown_s` ago (kept on the card, so it works across sleeps).
- Timer wake every `checkin_s` (3600; minimum 60): check in, send leftovers, sleep.
- Power-on, button, USB or unknown wake: stays up `awake_s` (300) so someone can connect.
- Stays up during an SSH/telnet session or while `/tmp/birdcam.stay-awake` exists.
- Without Wi-Fi it sleeps 60 s after it last got something done; photos wait on the card.
- The agent sets the timer and exits with code 42; `boot.sh` unmounts the card, **reads the timer
  back**, and only then sleeps. If it is wrong, `boot.sh` sets one of at most 240 s with the vendor's
  tool; if that fails too, the camera stays awake.
- Remote wake: with `wake_url` and `wake_token` set, see below.
- The MCU clock is set before each sleep (`signal.addx.mcu.set.time`: year-2000, month, day, h, m, s,
  4 zero bytes, UTC). The system clock should start from it at boot.
- With `pir = off`, motion still wakes the camera (the sensor must never be switched off). It just
  checks in and sleeps again, which wastes battery.
- `birdcam/wakes.csv` on the card has one line per wake, with time to first photo and time awake.
- Not handled yet: a low battery, and a sensor that keeps triggering (sun, wind).

## Test 3: the whole cycle (13:39, USB plugged in)
- Two motion wakes, both photographed, uploaded and (the first) back asleep 11 s after boot.
- The clock kept its time across sleep, so `set.time` works.
- The first photo came 8.9 s after boot and the second was striped. Test 4 found the cause.
- "Volume was not properly unmounted" still shows. Linux never clears that mark once set, so it says
  nothing about our unmount; it needs one repair on a computer (`fsck.vfat -a`).

## Test 4 (13:44): woke on motion twice, no photos
Cause: after a motion wake (and, as far as seen, only then) `sdkencode` takes its own 640x360
snapshot every second on the same encoder channel. A process-shared mutex in the snapshot segment
(offset 0x28000) protects it, but the handler of our command does not take it: the client must.
Without it the two swapped pictures, and the vendor's loop hung holding the mutex.
Shortening our timeout after test 3 made this worse. Now `agent/sdkenc/lock.go` takes the mutex for
each snapshot. Test 5 proved it.

## Test 5 (13:58): everything works (USB plugged in)
- Motion wake: clean 1280x720 photo, taken within 4 to 5 s of boot, saved at 6.5 s, uploaded, asleep
  again at 10.3 s.
- Two timer check-ins followed on schedule, each awake about 7.4 s.
- The bottom 20 or so rows of the photo are smeared. Cosmetic, cause unknown.

## Remote wake: proven 2026-12-23
The Wi-Fi chip has its own WebSocket client. Given a server, it connects by itself, stays connected
while the processor is off, and powers it on when the server sends `{"method":"WAKE_UP"}`. In one test
(USB plugged in) SSH was back 10.7 s after the wake was sent. This overrides the research notes below
where they differ.

- Config: `signal.addx.mcu.set.websocket.info`, a 552-byte struct (`agent/mcu/wow.go`), not JSON.
- The chip dials the port in the URL. The struct's port only sets its traffic filter; it must match.
- While configured, the chip takes over all traffic with that server; the agent cannot reach it.
- After repeated failures the chip wakes the processor. So clear the config when the server is gone.
- TLS only for `wss` or port 443, and untested. Plain `ws` sends the token unencrypted.
- The chip sends `KEEP_ALIVE` about every 13 s during sleep. Its battery cost is **not measured**.
- The wake reason in `/tmp/wakeup_type` should be 23 (from the firmware); `--get_wakeup` said 1.

- The chip reads the server's handshake reply into **256 bytes**; anything longer makes it hang up.
  Cloudflare sends about 600, 360 of them `Report-To` and `Nel`, which a Worker cannot remove. So the
  chip cannot connect straight to the Worker (tried 2026-12-23) and goes through a relay.

How the agent uses it (`agent/chipwake.go`), when `sleep = on` and `wake_url`, `wake_token` are set:
1. When online after each boot: clear the chip, log in to the server as a check, then configure the chip.
2. If the check fails, the next sleep has no remote wake, only motion and the timer.
3. After a remote wake: stay up at least 45 s for the cloud link to deliver the "watch live" request.

The path is chip -> `wake-relay/` (a small service with a public port) -> Worker `/v1/chip/:id` -> `DeviceHub`.
Pressing Watch queues the request and sends `WAKE_UP`; the camera boots, connects its normal link and
collects the request. Tested 2026-12-23 from the live-view app: SSH back after about 11 s, first live
frame about 20 s after pressing. The home address does not matter, as the chip dials out and is known by
its token. With the relay restarted during sleep, the chip redialled in 3.3 s and the camera slept on. A
real address change, where the old connection just goes silent, is not tested.

Earlier the same day, with a stand-alone test server instead of the Worker (USB plugged in): the agent
set up the chip, slept, and was woken remotely twice, with SSH back after 10.3 s and 9.2 s and reason 23.
The first time it went back to sleep by itself after 45 s, as nobody was watching.

**The timer runs fast on USB power while the chip is connected.** Set to 360 s it woke the camera after about
148 s, twice, with reason 6 (an earlier 180 s became about 75 s). The keep-alive, set to 30 s, went out every
12.6 s. Both are about 2.4 times too fast. Without the connection 120 s took about 117 s.

**On battery it runs at normal speed**, connected or not (2026-12-23/24): a timer of 8640 s took about 8580 s,
seven times, and a keep-alive of 72 s went out every 71-72 s. So the agent does not correct for it: hourly
check-ins are hourly on battery and about every 25 minutes on USB power. Solar power is not tested.

## Battery use (bench test, 2026-12-23/24)
Unplugged, indoors, motion photos off, remote wake on. The voltage moves in steps of about 4 mV and can shift
by 20 mV for reasons other than charge, so these are rough.
- Asleep in a dark box, 16 h 45 min, 7 check-ins, no other wakes: 4151 to 4099 mV, about 3 mV an hour.
- Facing a busy room, 2 h, 236 motion wakes of 7-8 s: 4118 to 4086 mV, about 16 mV an hour. So 25-30 wakes
  cost as much as an hour of sleep.
- Not measured: wakes with photos and clips, cold, solar charging, sleep without remote wake.

## Research notes on remote wake (2026-12-22, partly superseded)

The goal: wake a sleeping camera on demand (someone taps "watch live") without waiting for the next
timer check-in. The Wi-Fi chip stays powered during sleep and can power the main processor back up,
so the hardware supports it. Findings are from the vendor binaries (`dev_app`, `dev_mcu_test`,
`dev_mcu_daemon`) and the Wi-Fi chip's own firmware.

### The Wi-Fi chip
- It is an `aiw4211l`, a Hi3861L-type chip (RISC-V, LiteOS). Its firmware is in the OTA bundle at
  `dec/upgrade/batcam_mcu.bin`: a plain LZMA stream (no encryption), header size matches the unpacked
  908,800 bytes. The vendor built it from the chip maker's reference design
  (`sdk/hi3861l/reference/battery_ipcam`), so it is a customised stock app, not something bespoke.
- During sleep the chip can wake the processor two ways, both already in its firmware:
  1. **Long-term link:** the chip keeps a TLS WebSocket open to the cloud, signs in, and waits for a
     `WAKE_UP` message (which can carry a WebRTC request). This is a live-view wake.
  2. **Keep-alive filter:** a lighter plain-TCP connection; the chip sends a small keep-alive every so
     often and wakes the processor on a packet matching a stored pattern. `dev_mcu_test
     --set_keepalive [ip]` configures it.

### The chip's own power tiers (it sleeps without waking the processor)
The Wi-Fi chip light-sleeps on its own, independently of the main processor:
- `go to light sleep` / `hal_lpc_set light sleep type`: the chip halts its own CPU between tasks while
  the radio stays associated to the access point.
- DTIM-based Wi-Fi power save (`HI_PDT_STANDBY_SetDtim`, `set wifi dtim %dms`): it wakes briefly on the
  AP's beacon every DTIM period to check for buffered traffic, then sleeps again.
- A keep-alive timer (`ka_interval` / `intervalS`, floored at 10 s): on its own schedule it wakes just
  long enough to send a small packet to the server ("call home"), then sleeps. None of this powers on
  the processor.

It powers the processor on **only** when: it receives a packet matching a stored wake pattern
(`KEEPALIVE_CheckMatchWakeupPacket`, `WakeupFilter`); the keep-alive or WebSocket fails too many times
(`keepalive failed cnt more %d, need to wakeup soc`); or a hardware event fires (PIR, USB, button, RTC
timer). There is an explicit do-nothing path too: `wakeupReason:%d, no need to power on soc` — the chip
services the radio and goes back to sleep without touching the processor. The vendor pushes the whole
policy in one struct: `mInterval, retryCount, retryInterval, dtim, mPort, mAddr, mWakeupPattern,
mKeepAlivePattern` — server address/port, DTIM, keep-alive interval, the packet it sends to call home,
and the packet that wakes the processor.

So there are two sleep regimes, and they differ a lot in power:
- **Associated + keep-alive:** radio stays on the network, chip light-sleeps and periodically calls
  home, processor off. Supports remote wake. Costs more than radio-off.
- **Deep / ultra-deep sleep:** radio off entirely; only PIR, USB, button or the RTC timer can wake it.
  Lowest power, but no network presence, so no remote wake.

Our current sleep (`system_state 0`) uses the deeper mode: processor fully off, radio idling until our
timer or PIR fires (it still answered some pings early in a sleep, so it stays associated a while, but
we run no keep-alive loop, so it is not actively calling home or watching for a wake pattern). Remote
wake via the keep-alive regime is therefore a middle power tier — above radio-off, far below
processor-up. How much it actually draws is unmeasured; the battery trial decides whether keeping the
radio associated all day is affordable on solar. (All from firmware strings, not measured current.)

### The destination is configurable (no DNS trick or cert forgery needed)
`dev_app` pushes the chip a config (`mcuctrl_set_websocket_info` -> `signal.addx.mcu.set.websocket.info`
-> the chip), saved at `/config/websocket_info.json`. Its fields: `signalServer` (hostname, for the
TLS name check), **`signalServerIpAddress`** (a raw IP), `websocketPath`, **`cACertificate`** (the CA
the chip trusts for this link), `accessToken`, and `verify_peer`. Because the chip takes a raw IP and
a config-supplied CA, we would point it at our own server with our own CA and token — no need to
override DNS or impersonate `ap.addx.live`. (The chip does verify the hostname against the cert's
subjectAltName and uses that CA, so a bare DNS redirect to a server without a valid cert would fail
unless `verify_peer` were off — but that path only matters if we kept the vendor stack, which we do
not.)

### The protocol is JSON over WebSocket, not MQTT
`dev_app` has a full Paho MQTT client (`paho.mqtt.c-1.3.8`), and even a `Sec-WebSocket-Protocol: mqtt`
header, so MQTT-over-WebSocket was available to them. But the live sleep/wake channel on the chip is a
custom JSON-over-WebSocket protocol that **replaces** MQTT — the sign-in message carries
`"isWsReplaceMqtt":true`. Its messages: `AUTH` (with accessToken, clientType "camera"), `KEEP_ALIVE`,
`KEEP_NORMAL`, `STATUS_CHANGE`, `REPORT_EVENT`, `WAKE_UP`, `TRANSMIT`, `SDP_OFFER`. An older design
sent wake-up setup over MQTT (leftover `mqtt_wow_request`/`mqtt_wow_sleep` modules); the current path
does not. So if we drove this link ourselves we would implement a handful of JSON messages on the
Worker, not an MQTT broker. (Inferred from strings, not from captured traffic.)

### What still blocks it, and the real cost
- **We do not run `dev_app`.** Something has to write that config into the chip and start the link.
  The vendor does it through the MCU daemon over its local socket (`/tmp/ws_socket`,
  `signal.addx.mcu.set.websocket.info`); that message format is only partly mapped.
- **An open link defeats the battery saving** sleep exists for. The keep-alive filter is lighter but
  still keeps the radio associated and polling. For a solar feeder, a self-scheduled check-in (wake,
  look for a "watch" request, sleep) is probably the better design than an always-open socket; decide
  after the battery-drain trial.

### Our own chip firmware?
Technically plausible — the Hi3861L SDK and toolchain are public, and this is a stock reference app.
Advised against: the chip firmware is in flash (unlike the processor's RAM rootfs), so a bad flash can
brick the chip and the whole camera, perhaps unrecoverably without hardware tools; and we would be
rebuilding working radio/power firmware for no gain. Everything we want is already in the chip and
reachable via the MCU daemon. Revisit only if we hit a wall that only new chip firmware can solve.

## Open questions, in test order
1. Do small birds trigger the PIR wake?
2. Does all this work on battery, without USB?
3. Sleep current (from battery voltage over hours).
4. Time from motion to our first photo; our agent starts much later than the vendor's early capture.
5. Is the PIR still armed after many cycles? Never switch it off (see device/README.md).
