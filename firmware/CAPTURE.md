# Real capture: recon and session plan

Goal: replace `StubCapturer` (`agent/capture.go`) with real JPEG stills, then H.264 clips.
First acceptance test: a phone showing a bird photo in front of the lens is identified by the cloud Worker.

Recon done 2026-12-22 on the live camera plus the local dumps.

## What we have

| Item | Value | Evidence |
|---|---|---|
| Sensor | **GalaxyCore GC3003**, 2304x1296 | dmesg `gc3003 stream off`; tag partition `ver=CAMERA_SOC_T23ZN_gc3003__V1`, `init_vw=2304;init_vh=1296` |
| Sensor driver | **built into the kernel** (with gc2083, gc20c3) | `/proc/kallsyms`; no sensor or tx-isp module in `/proc/modules` |
| SoC | T23ZN, 64 MB: 42 MB Linux + 22 MB `rmem` | `/proc/cmdline` |
| rmem use | 8.2 MB used, 14.9 MB free (pipeline stopped) | `/tmp/continuous_mem_info` |
| SDK | **IMP 1.1.2 "Zeratul"** (fast-boot variant), git `98e9e79`, built Mar 14 2024 | strings in `libimp.so` |
| Compiler | Ingenic r3.3.0, gcc 5.4.0, 2023.05-22 | `.comment` in `libimp.so`, `/proc/version` |
| libc | uClibc 0.9.33.2, o32, mips32r2, **hard-float ABI** | `readelf -A` |

The hard-float ABI matters: anything linked to `libimp.so` must match it. The `-msoft-float`
advice in `THINGINO.md` applies only to our standalone static binaries.

## Sources (only needed if we ever build our own IMP program)

- **Headers:** `gtxaspec/ingenic-headers`, `T23/1.1.2/en/`. These are for plain 1.1.2; our lib is
  the Zeratul build, so check struct layouts against `sdkencode` before trusting them.
- **Libraries:** link against our own `fw_analysis/rootfs/usr/lib/*.so`. None of the T23 uClibc
  copies in `gtxaspec/ingenic-lib` has the same hash as ours.
- **Samples:** `gtxaspec/libimp-samples-musl`, `T23/libimp/sample-Encoder-jpeg.c`, `sample-Snap-YUV.c`.
- **Toolchain:** first choice is `gtxaspec/ingenic-toolchain`, `xburst1/r3.3.7-uclibc`: gcc 5.4.0
  and uClibc 0.9.33.2, the same versions as the device (vendor used r3.3.0, which the mirror lacks).
  The host binaries appear to be 32-bit x86, so WSL may need i386 libraries. Sparse-checkout only
  that directory, as the repo is large. Fallback is thingino release `toolchain-x86_64`,
  `thingino-toolchain-x86_64_xburst1_uclibc_gcc16-linux-mipsel.tar.gz` (187 MB). Its uClibc
  version and float ABI are unchecked and may not match the device.

## Route A works (2026-12-22)

The running `sdkencode` takes snapshots on request, so our own IMP program and the uClibc
toolchain are **not needed for stills**. Code: `agent/sdkenc/`; probe: `agent/cmd/snapprobe`.

- Connect to `/tmp/local_socket` (unix stream, one client at a time).
- Send four little-endian int32s: `12, 8, width, height` (command, payload length, payload).
- No reply. The result lands in the SysV shared-memory segment of 163876 bytes: JPEG at 0,
  length at `0x2801c`, status at `0x28020` (2 = ready).
- Limits: 1280x720, quality 75, 160 KB. Source is framesource 1, which runs at **640x360**, so
  1280x720 output is most likely upscaled and adds no real detail.
- Measured: 640x360 in about 60 ms (28 KB), 1280x720 in 145 ms (63 KB). Stream unaffected.

`SDKCapturer` (`agent/capture_sdk.go`) takes a burst of 3 and keeps the largest. `netprep.go` sets
the 1970 clock over SNTP and embeds CA roots, both required for HTTPS.

## Next

1. Phone-bird test: push the agent and config, trigger, check the ID in the cloud.
2. Full-resolution stills and video: use the large stream (section below).
3. Clips: read H.264 from the 4.29 MB segment, pre-roll, mux to MP4.
4. Real triggers (PIR or motion) in place of the trigger file.

To rebuild the disassembly environment: `firmware/.venv-re` (capstone, pyelftools).

## Do not run a second `sdkencode`

On 2026-12-22 `sdkencode --help` started a second full instance, because it ignores arguments.
When that instance was killed, the sensor stream stopped (`gc3003 stream off`) and all three
framesource channels went to `stop`. The original process stayed alive but got no frames.
The second instance also recreated the `/tmp/*.socket` files, so they no longer led to it.
A reboot restored both. To inspect the binary, use the copy in `fw_analysis/rootfs/usr/bin/`.

## The vendor's video path, and an early clip for us (2026-12-22)
From the vendor binaries, the old serial log and a live copy of the buffer's index:
- `sdkencode` starts H.264 by itself at boot; its first frame is stamped 0.39 s. It writes to a shared
  memory buffer of 4,294,416 bytes that several readers can use.
- `dev_app` reads it and uploads `.ts` slices while recording, or writes `.mp4` plus
  `.thumbnail.jpg` to the SD card.
- Cloud stills are not cut from the video. `sdkencode`'s JPEG encoder makes 640x360 pictures, about one
  a second after a motion wake; `dev_app` uploads them separately ("aws put snap", "aws put ai snap").
- Measured 11.7 s after a normal boot, without `dev_app`: the buffer held 640x360 H.264 with 6 key
  frames about 2 s apart, so apparently everything since the start. No 2304x1296 stream was found;
  it starts only when asked (see the next section).

### The large stream, up to 2304x1296 (works, 2026-12-23)

- Channel 0 is set up for H.264, 2304x1296, but nothing starts it.
- **Command 11**, payload one byte (channel): starts a stream as configured.
- **Command 10**, payload int32s: channel, width, height, kbps, fps, key frame distance, two we leave at 0,
  codec (0 H.264, 1 H.265, 4 unchanged), rate control (3 unchanged). 0 means unchanged. A new size or
  rate restarts the stream.
- **There is no command to stop it.** It runs until the camera restarts or sleeps.
- Its data is in the same shared memory as the small stream: header at 0, data at 0x98710, 2.5 MB.
- **JPEGs cannot come from it.** The snapshot encoder is tied to the small stream, so 1280x720 snapshots are
  enlarged 640x360. A real high-resolution still has to be a key frame of the large stream.

Measured with `agent/cmd/streamprobe` in a still room, 15 fps asked, small stream running alongside:

| Size | fps | kbps (limit asked) | key frame | video memory free |
|---|---|---|---|---|
| off | | | | 14.9 MB |
| 1280x720 | 14.9 | 203 (1500) | 40 KB | 11.0 MB |
| 1920x1080 | 14.8 | 424 (2500) | 70 KB | 7.8 MB |
| 2304x1296 | 14.8 | 652 (3000) | 94 KB | 5.9 MB |

The longest gap was 134 ms and the small stream kept 14.8 fps. The picture has real extra detail.
Not measured: the bitrate with much motion, whether the Wi-Fi keeps up with it, and power use.

### Live video: what the camera can afford (2026-12-23)

- Encryption costs about 4% of the processor for the small stream and grows with the bitrate.
- Floating point is done in software: levelling the sound that way took half the processor. In whole
  numbers it takes about 1%.
- The encoder does not say that its pictures are in order, so Chrome's hardware decoder held back about 7 after
  every key frame. The agent adds that to the parameter set (`agent/sdkenc/sps.go`).
- Go 1.22 seems to build wrong code for this processor when a function has more than 32 KB of variables on its
  stack: clip sound came out as pure clipping although all tests passed on the PC. Keep big tables off
  the stack, and run changed packages' tests on the camera too (`go test -c` with the settings in `build.sh`).
- From sleep, the first video came 16 s after pressing Watch.
- Visit photos (`agent/full.go`): asking for 2304x1296 makes a key frame at once, so the picture is from 0.1-0.25 s
  after the request (up to 2 s if the stream already had that size) and is on the card after 0.6-0.8 s, about 140 KB.
  This also works while somebody watches. During HD live view the photo is 1920x1080.
- HD (1920x1080) live: 14.9 fps, 790 kbps with a person in view, no lost frames, 1.5 s to switch. The whole
  camera is at 32% of its processor, against 19% for the small stream. It stays on until the camera sleeps.

### Clips (built and installed 2026-12-22)
- `agent/sdkenc/video.go` reads the buffer (layout documented there), `agent/mp4` wraps it, and
  `agent/clip.go` picks the seconds. Setting: `clip_s` (default 8, 0 = off, max 20).
- Within 15 s of boot a clip starts at the first frame (0.39 s). Otherwise it starts `preroll_ms`
  before the photo, moved back to the previous key frame (up to 2 s more).
- The photo is saved first. A clip that fails or is damaged never holds up its photo.
- Checked: a clip from boot, one after the buffer had wrapped, and one uploaded and fetched back from
  the cloud. Every frame decoded. Exposure settles within about 5 frames, colour within about 10.
- Size: 145 to 510 KB each. The buffer holds about 36 s.
- Motion wake (14:22, USB plugged in): clean clip from 0.4 to 7.9 s after boot, visitor in the first
  frame, photo at about 4 s. Awake 12.7 s, against 10.3 s without a clip.
- The video skips 0.3 to 0.5 s three times around the photo, apparently once per snapshot of the burst.
- Sound (2026-12-23): `agent/mic` reads the microphone, `agent/flac` encodes it, `agent/mp4` adds the
  track. Setting: `clip_sound` (default on).
  - The audio in sdkencode's buffer (AAC 16 kHz, G.711 8 kHz) is silent filler: it has no recording
    code. `dev_app` recorded through libimp. We use `/dev/dsp` directly, with ioctls read from libimp.
  - `micrec` (C, 56 KB, in `/config`) starts recording 1.2 s after boot; the agent needs the SD card and
    starts at 2.3 s. Sound waits in the pipe `/tmp/birdcam.mic`, each block with its uptime. Without
    micrec the agent records by itself, from about 3 s.
  - The microphone thumps for 0.25 s as it powers up, so 0.32 s is dropped. A clip from boot has sound
    from 1.2 s in (was 3.1 s). `/config` is not mounted before 1.15 s, so earlier needs a new rootfs.
  - The vendor has the same gap and hides it: `dev_app` asks sdkencode where its silent filler ended
    and adds more up to its first real frame ("Fill AAC mute data").
  - The gain stays at the default 16 of 31. A new gain takes effect after a random 0 to 1 s or more.
    Each clip is high-passed at 100 Hz and raised up to 320 times instead.
  - Checked in Chrome: plays, and music in the room came through as clear notes. It also plays with sound on an iPad.
- `agent/cmd/clipdump` writes any part of the buffer to stdout, for checks by hand.

## Speaker
`agent/speaker` plays a sound when the app asks (INTERFACES §6a). A chirp, a chime and a harsh noise are made in
code. The hawk and owl calls are recordings, built into the program (`agent/speaker/calls`).
- The speaker is `/dev/dsp` opened for writing; it works while the microphone records. The calls come from
  `libimp.so`.
- Its amplifier has its own power pin, GPIO 63 (`SPEAK_POWER_GPIO_PIN` in `sdkencode`), high = on. The driver does
  not switch it. The agent does, only while a sound plays. GPIO 60 is something else.
- Volumes are peaks of 2500, 8000 and 20000 of 32767 at the driver's own gain. 2500 suits a room; the others have not
  been heard yet.
