# birdcam-agent

On-device capture → clip → upload agent (firmware side of `../../INTERFACES.md`). A single
static Go binary that watches for a trigger, captures a keyframe + clip, and reliably uploads
them to the cloud with store-and-forward (survives offline periods and reboots).

Written in Go so TLS/HTTP/retry come for free and it cross-compiles to a **static soft-float
MIPS** binary (same ABI class as the dropbear we built). No CGO, so no libc dependency.

## Files
```
main.go        supervisor: trigger -> capture -> spool; heartbeat loop
config.go      /config/birdcam.conf (key=value) + env overrides
protocol.go    REST client: POST /v1/events, PUT upload, POST complete, heartbeat, GET config
capture.go     Capturer interface + StubCapturer (REAL capture is the big TODO — see below)
store.go       on-SD store-and-forward spool (oldest-first, backoff retry; damaged events -> bad_*)
durable.go     writes that survive a power cut
clock.go       real times for photos taken before the clock is set
trigger_pir.go motion trigger; mcu/ talks to the power chip
ulid.go        eventId = "evt_" + ULID (time-sortable, doubles as API cursor)
sleep.go       sleep between visits (../SLEEP.md)
telemetry.go   battery/charging/rssi via dev_mcu_test; history in telemetry.csv on the card
types.go       payload structs (INTERFACES §2)
build.sh       cross-compile for the camera
```

## Build
```bash
cd firmware/agent
./build.sh                      # needs Go 1.21+; -> out/birdcam-agent (static mipsel softfloat)
file out/birdcam-agent          # ELF 32-bit LSB ... MIPS ... statically linked
```

## Configure (`/config/birdcam.conf` on the camera, persists in jffs2)
```
device_id = feeder-01
token     = <device bearer token from the cloud TOKENS KV>
cloud_url = https://birdcam-cloud.<subdomain>.workers.dev
spool_dir = /mnt/sd/birdcam/spool
# stub-capture testing:
sample_still = /mnt/sd/samples/bird.jpg      # optional; else a 1x1 placeholder is sent
sample_clip  = /mnt/sd/samples/bird.mp4      # optional; else a placeholder is sent
```

## Deploy to the camera (over SSH now — no SD swap)
```bash
# push the binary onto the SD (agent + spool live there)
ssh -i ../admin-key/birdcam_ed25519 root@<camera-ip> 'mkdir -p /mnt/sd/birdcam/bin'
ssh -i ../admin-key/birdcam_ed25519 root@<camera-ip> 'cat > /mnt/sd/birdcam/bin/birdcam-agent && chmod +x /mnt/sd/birdcam/bin/birdcam-agent' < out/birdcam-agent
# run it (foreground test)
ssh -i ../admin-key/birdcam_ed25519 root@<camera-ip> '/mnt/sd/birdcam/bin/birdcam-agent'
# in another shell: fire a stub event
ssh -i ../admin-key/birdcam_ed25519 root@<camera-ip> 'touch /tmp/birdcam.trigger'
```
The launcher (`/system/bin/dev_app`) mounts the SD at `/mnt/sd` and supervises
`/mnt/sd/birdcam/bin/birdcam-agent` automatically after the next image flash.

## THE big TODO — real capture (`capture.go`)
The stub sends placeholder media so the whole events→R2→D1→ID path can be exercised today.
Real capture must tap the Ingenic **IMP** pipeline. To evaluate on the bench:
- Does the stock `sdkencode` expose a local RTSP/stream we can pull? (cheapest path.)
- Else run our own IMP H.264 + JPEG encode using the device's proprietary `libimp` (link at
  runtime against the on-device libs), with a **pre-roll ring buffer** (firmware/SPEC.md):
  keyframe = sharpest JPEG in the window; clip = H.264 with `preRollMs` of lead-in.
Until then the upload/ID/visit-log pipeline is fully testable with the stub.
