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
2. Full-resolution stills. Framesource 0 (up to 2304x1296) is stopped until a client starts it;
   work out that command and whether a JPEG can come from it.
3. Clips: read H.264 from the 4.29 MB segment, pre-roll, mux to MP4.
4. Real triggers (PIR or motion) in place of the trigger file.

To rebuild the disassembly environment: `firmware/.venv-re` (capstone, pyelftools).

## Do not run a second `sdkencode`

On 2026-12-22 `sdkencode --help` started a second full instance, because it ignores arguments.
When that instance was killed, the sensor stream stopped (`gc3003 stream off`) and all three
framesource channels went to `stop`. The original process stayed alive but got no frames.
The second instance also recreated the `/tmp/*.socket` files, so they no longer led to it.
A reboot restored both. To inspect the binary, use the copy in `fw_analysis/rootfs/usr/bin/`.
