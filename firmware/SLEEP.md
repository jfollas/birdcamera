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

`dev_mcu_test --alarm_set 1 <s>` sets it, `--alarm_info` reads it back.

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
- The agent exits with code 42; `boot.sh` unmounts the card, sets the timer, **reads it back**, and
  only then sleeps. If the timer is not set, the camera stays awake.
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

## Open questions, in test order
1. Do small birds trigger the PIR wake?
2. Does all this work on battery, without USB?
3. Sleep current (from battery voltage over hours).
4. Time from motion to our first photo; our agent starts much later than the vendor's early capture.
5. Is the PIR still armed after many cycles? Never switch it off (see device/README.md).
