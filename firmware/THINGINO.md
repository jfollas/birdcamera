# Borrowing from thingino

[thingino](https://github.com/themactep/thingino-firmware) is the open-source firmware for
Ingenic XBurst1 cameras (T10/T20/T21/**T23**/T30/T31). We are **not** flashing thingino — we
keep the vendor bootloader, kernel, Wi-Fi (`hichannel`) and power MCU (see
[`SPEC.md`](SPEC.md) §3). But thingino's ecosystem gives us a matched **toolchain** and a set
of open **userland components** we can cross-compile **statically** and drop into our
`/system` image.

> Sourced from thingino's README + Development wiki (fetched 2026-12-21). Items marked
> *(verify)* weren't confirmed by those pages — check the repo before relying on them.
> We cannot test `mipsel` binaries in this dev env; `file`-check and smoke-test on the bench.

## Priority for this project
1. **Toolchain** — unblocks everything below.
2. **dropbear (+scp)** — encrypted key-only admin (in progress, `build/get-dropbear.sh`).
3. **prudynt-t streamer** — local RTSP/ONVIF = the "live video" feature with no cloud.
4. **ingenic-headers + libimp-control** — compile our own capture/agent against the encoder.
5. **busybox-full / mtd-utils / fw_printenv** — conveniences we currently lack.
6. **audiodaemon / motor / ledd** — only if the feature is wanted.

---

## 1. Toolchain  ← borrow first
- Prebuilt **XBurst1 toolchains**, released at the repo's `toolchain` tag, updated weekly,
  **x86_64 host only**. Variants: `toolchain_xburst1_musl_gcc12/13/14` (musl, **recommended** —
  built for static linking) and `_gnu_gcc12/13/14`; plus `musl_4_4_*` (kernel-4.4 variants —
  we're on 3.10, use the non-4.4 musl).
- Target triple: `mipsel-linux-*` *(verify exact triple; wiki shows `mipsel-linux-gdb`)*. For
  our SoC it must be **little-endian, soft-float** — pass `-msoft-float` to be safe.
- Build-from-source route: `git clone --recurse-submodules …/thingino-firmware && make update`.
  Single package: **`make br-<pkg>`** (build+install a package and deps), `make br-<pkg>-build`,
  `make rebuild-<pkg>`. Cross-gcc lands under `output/<profile>/host/bin/mipsel-linux-*`.
- Use it to statically build **dropbear, prudynt-t, our agent, busybox, mtd-utils, curl** so
  they run on our uClibc rootfs with no libc dependency.

## 2. Streaming — the local-video win
- Two options in thingino:
  - **prudynt-t** — <https://github.com/gtxaspec/prudynt-t> (the "ciao"-branch streamer, with
    an ONVIF server + libconfig). Mature. **Prefer this.**
  - **raptor** — <https://github.com/gtxaspec/raptor> (master's newer streamer; README says
    "still in development and may not be stable").
- Serves RTSP (+RTMP/ONVIF/snapshot) from the Ingenic encoder *(protocol set: verify)*.
  Depends on the **IMP** libraries + **libimp-control** (<https://github.com/gtxaspec/libimp-control>,
  "for interfacing with the Ingenic IMP platform") and a sensor driver *(verify)*.
- For us: we already have the vendor **IMP `.so`** on the device (in the initramfs). Build
  prudynt-t against **ingenic-headers** and link to our libimp → **local RTSP without the
  cloud app**. This is the cleanest route to `live video` in the project specs.

## 3. Ingenic IMP glue (for prudynt and our own capture code)
- **ingenic-headers** — <https://github.com/gtxaspec/ingenic-headers> ("essential headers for
  Ingenic SDK development"). Lets us compile against IMP even though the vendor shipped no
  headers. *(verify T23 coverage)*
- **ingenic-musl** — <https://github.com/gtxaspec/ingenic-musl> (musl shim for the IMP libs).
  Only needed if building against *musl* libimp; we can instead link our device's own libimp.
- **libimp-control** — IMP control helper (used by the streamers).
- **libimp-samples-musl** — <https://github.com/gtxaspec/libimp-samples-musl> — worked
  examples of driving the encoder/ISP; **reference for our capture→clip pipeline.**
- ⚠️ The IMP libraries themselves are **proprietary Ingenic** binaries. We already possess
  the device's own copies (legitimate source) — no need to take binaries from thingino; just
  borrow the open **headers/shim/samples** to build against them.

## 4. Standalone daemons/tools (lift as features require)
| Component | Repo | Use for us |
|---|---|---|
| ingenic-motor | gtxaspec/ingenic-motor | PTZ (if our model has a motor) |
| ingenic-audiodaemon | gtxaspec/ingenic-audiodaemon | two-way / event audio |
| thingino-ledd | gtxaspec/thingino-ledd | IR/status LED control |
| thingino-button | gtxaspec/thingino-button | reset/pair button handling |
| jz-diag-tools | gtxaspec/jz-diag-tools | GPIO/SoC poking during bring-up |
| thingino-linux | gtxaspec/thingino-linux | **kernel source** — if we ever build modules (e.g. the USB **serial gadget** we found missing) |
| u-boot-ingenic | gtxaspec/u-boot-ingenic | bootloader reference (we keep stock) |

## 5. Plain utilities we specifically lack on-device
Build these static from the toolchain (or `make br-<pkg>`) and add to `/system/bin`:
- **dropbear** (+`scp`/`dbclient`) — in progress.
- **busybox (full applet set)** — we're missing `sed/awk/cut/nc/tr/tar/wget`; a fuller
  busybox makes scripting and file transfer far easier. *(stock upstream, thingino-configured)*
- **mtd-utils** — `mkfs.jffs2` (we lack it → needed to build a `/config` image offline),
  `nanddump`, plus a modern `flashcp`.
- **curl/libcurl** — for the agent's HTTPS uploads to our cloud (device has no `wget`).
- **fw_printenv / fw_setenv** (u-boot-tools) — read/modify the U-Boot env safely from Linux.

## 6. How to lift a component (two ways)
- **A — inside thingino's tree:** clone it, pick an XBurst1/T23-ish camera profile, `make
  br-<pkg>`, then copy the built binary from `output/<profile>/target/…` into our
  `overlay/bin`. Good when a package needs thingino's build glue.
- **B — standalone with the toolchain:** grab the prebuilt `xburst1_musl` toolchain, then
  `./configure --host=mipsel-linux-musl CC=mipsel-linux-musl-gcc CFLAGS="-Os -msoft-float"
  LDFLAGS="-static" && make`. Good for simple projects (dropbear, our agent). This is what
  `build/get-dropbear.sh` does.

## Caveats
- **Static only.** Our rootfs is uClibc; a thingino *dynamic* (musl) binary won't run. Always
  link `-static`.
- **Soft-float.** XBurst1 has no FPU — always `-msoft-float`.
- **Licensing:** verify each repo's LICENSE (not stated on the pages read). The open daemons
  are generally GPL/MIT; the **IMP libs are proprietary** (use our device's own copies).
- **Validate on hardware.** We can't run `mipsel` here; `file` each binary (expect
  `ELF 32-bit LSB … MIPS32 rel2 … statically linked`) and test on the bench.
