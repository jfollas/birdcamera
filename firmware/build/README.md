# Custom `/system` image — build, flash, recover

Builds our own firmware for the T23 bird-cam by **replacing only the `system`
partition** (squashfs), keeping the vendor bootloader, kernel, and initramfs so Wi-Fi and
the power MCU keep working. Rationale and boot-chain evidence are in [`../SPEC.md`](../SPEC.md) §3.

```
build/
├── build-system.sh     # stock /system → strip cloud apps → add overlay → mksquashfs
├── overlay/            # files layered onto the /system root
│   └── bin/
│       ├── dev_app         # OUR launcher (replaces stock cloud app; rcS runs it)
│       ├── addx_webrtc_run # no-op stub (silences rcS)
│       └── usb-console     # brings USB-C up as a USB-Ethernet gadget (shell over the cable)
└── out/system.bin      # build output (flash this)
```

## 1. Build (on this machine)

```sh
cd firmware/build
./build-system.sh
```

What it does: copies the extracted stock `/system` (`../../fw_analysis/sqfs`), **removes
only** `dev_app`, `addx_webrtc`, `addx_webrtc_run`, overlays our launcher, and runs
`mksquashfs -comp xz -b 131072 -all-root` (the exact params the stock image uses). It then
prints the superblock, confirms the launcher is present and the cloud apps are gone, checks
the image fits the 6432 KiB partition, and prints an md5.

`/system` turns out to be a **thin overlay**: `dev_app` (the cloud app), audio prompts, a
few helper bins (`iperf`, `udhcpc`, `logcat`, …) and 11 `.ko` modules — all of which we
**keep** except `dev_app`. The actual OS core (busybox, libc + IMP libraries, `sdkencode`,
`dev_mcu_daemon`, `insmod_wifi`) lives in the **initramfs**, which this build never touches —
so Wi-Fi/MCU/sensor/IMP are unaffected. (`rcS` even brings up Wi-Fi and the MCU *before*
`/system` is mounted.)

> Requires `mksquashfs`/`unsquashfs` (squashfs-tools) + `xz` — all present here.

## 2. Get `system.bin` onto the camera

The device has **no `wget`/`tftp`/`nc`**, so use the **microSD card** (reliable) or dropbear
`scp` once we install it. SD route:

1. Copy `out/system.bin` to a FAT32 SD card.
2. Insert it; on the camera (telnet/serial root):
   ```sh
   mkdir -p /tmp/sd && mount /dev/mmcblk0p1 /tmp/sd   # or the device mdev assigns
   md5sum /tmp/sd/system.bin                           # compare to the build md5
   cp /tmp/sd/system.bin /tmp/system.bin
   ```

## 3. Flash it (on the camera, as root) — use the helper

Copy `system.bin`, `system.bin.md5`, `flash-system.sh`, and the stock backup
`mtd_system.bin` to the SD card. Then on the camera:

```sh
mkdir -p /tmp/sd && mount /dev/mmcblk0p1 /tmp/sd
sh /tmp/sd/flash-system.sh /tmp/sd/system.bin     # type GO when prompted
```
`flash-system.sh` refuses non-squashfs input, finds the **"system"** partition by name (never
a hard-coded number), checks it fits, keeps the SoC awake, lazily unmounts `/system`, flashes +
verifies, then reboots. After reboot, `rcS` mounts your `/system`, runs your `dev_app`
launcher, and telnet comes up on `:23`. Check `/tmp/birdcam.log`.

### Validation checklist (after reboot)
- `cat /tmp/birdcam.log` → `[birdcam] launcher start`, `[ssh-up]`, `[usb-console]`, `[ble-off]`, `[sub1g-off]`.
- `uptime` keeps climbing (SoC not power-gating) — wait past ~30 s.
- `ps | grep -c dev_app` → only our script; **no** `addx`/cloud processes; nothing dials out.
- Wi-Fi back: `dev_mcu_test --wifi_status`; `ping <gateway>`; telnet/ssh from the LAN.
- `lsmod | grep -c cmt2119a` → `0` (chime TX driver removed).
- USB-C: plug into a PC → RNDIS adapter + DHCP → `telnet 10.55.0.1`.
- BLE: phone scanner shows the camera **not** advertising.

### USB-C console (shell over the cable)

The launcher also runs `usb-console`, which brings the USB-C port up as a **USB-Ethernet
gadget** (there is no USB serial tty in this kernel). Plug the camera into a computer:

- It enumerates as a USB network adapter (**RNDIS** by default — Windows/Linux; set
  `MODE=ecm` in `dev_app` for macOS/Linux, or `MODE=gether` for the legacy path).
- `udhcpd` hands your computer an address in `10.55.0.10-20`.
- Reach the shell at **`telnet 10.55.0.1`** (or ssh, once dropbear is in — M2).

Watch `/tmp/birdcam.log` for the `[usb-console]` lines. This is the practical replacement for
the UART pads for a *post-boot* shell; it cannot show U-Boot/early boot (UART only for that).

> Double-check the mtd index against `/proc/mtd` every time — flashing the wrong partition
> (e.g. `kernel`) is how you brick it. `system` is the only one this procedure touches.

## 4. Recovery (reversible by design)

Because boot/kernel/initramfs are untouched, a bad `/system` still boots far enough to get a
shell, and `rcS` even calls `recovery` automatically if `/system` won't mount.

- **Restore stock `/system`** (on-device, from our backup — copy `mtd_system.bin` to SD first):
  ```sh
  flashcp -v /tmp/sd/mtd_system.bin /dev/mtd5 && reboot
  ```
  (`../../flash_backup/mtd_system.bin`, part of the verified 16 MB backup.)
- **Serial getty** login (vendor default login) is independent of `/system` — always there
  to fix things.
- **Ultimate un-brick:** CH341A + SOIC-8 clip to reflash `birdcam_all_16MB.bin` off-board.
  Recommended insurance before any boot/kernel experiments (this procedure doesn't need it).

## 5. Roadmap for this image

- **M1 (this scaffold):** prove a self-built `/system` boots + gives a network root shell.
- **M2:** swap passwordless telnet for **dropbear** (key auth); add a cross-compiled
  `birdcam-agent` and supervise it from the launcher loop.
- **M3:** local RTSP/WebRTC from the kept encoder; then the capture→clip→upload pipeline
  per [`../SPEC.md`](../SPEC.md) / [`../../INTERFACES.md`](../../INTERFACES.md).

## Notes / gotchas

- **Derive, don't rebuild:** never `mksquashfs` a hand-made `/system` — the vendor libs in
  `/system/lib` are undocumented dependencies of the kept initramfs daemons. Start from stock.
- **squashfs params must match** the kernel's support: xz, 128 KiB block, v4.0. The script
  pins these; if a future image won't mount, re-check with `unsquashfs -s` against stock.
- **Stay in budget:** the `system` partition is 6432 KiB; the script fails the build if the
  image is larger.
