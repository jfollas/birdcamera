# Firmware Component Spec

On-device software for the rooted **VicoHome CG625A3 / Ingenic T23** bird-feeder camera.

> Reads the shared [`../INTERFACES.md`](../INTERFACES.md). Builds on the reverse-engineering
> in `../fw_analysis/` and the flash backup in `../flash_backup/`.

---

## 1. Purpose & scope

Turn the camera into a **local-first, cloud-optional** sensor that:
- serves live video on the LAN,
- detects activity at the feeder and produces an **event** (pre-roll clip + keyframe),
- uploads events to *our* cloud over an authenticated outbound HTTPS connection,
- stores-and-forwards over SD when offline,
- manages battery/solar power sensibly,
- runs **none** of the stock VicoHome/addx cloud, MQTT, frp tunnel, or Chinese-DNS paths.

Out of scope: species identification (cloud), the user UI (client).

---

## 2. Platform facts that constrain the design

- **SoC/kernel:** Ingenic T23, Linux 3.10.14-Archon, busybox userland. Missing tools:
  `sed/awk/cut/id/nc/tr/wget` (plan around this; `dd`, `md5sum`, `flashcp`, `telnetd`
  present). A modern static busybox + a static `curl`/`mbedtls` or `uclient-fetch` will be
  needed for HTTPS uploads.
- **Power architecture:** the Hi3861-class MCU module power-gates the T23. The sub-MCU
  (HC32L110) + `dev_mcu_daemon` decide sleep/wake. `dev_app` normally *requests standby*
  ~16 s after an unbound idle boot; killing it keeps the SoC up. The watchdog is fed by the
  MCU daemon, which we must keep running.
- **Wi-Fi is not a normal Linux netdev.** It is the Hi3861 module reached over `hichannel`;
  association is driven via `dev_mcu_test --wifi_connect "<ssid>" "<psk>"` → MCU. We depend
  on the vendor MCU stack for networking; we do not replace it.
- **Media pipeline:** Ingenic IMP SDK. `sdkencode` produces the H.264 stream; `dev_app`
  contains the RTSP server, WebRTC, recording, and detection. We either reuse parts of
  `dev_app` or drive IMP directly from our own agent.
- **Persistence:** `/config` (jffs2, mtdblock6) is writable and survives reboot/OTA. `rcS`
  runs `/usr/bin/system.sh` and `/config/app.sh &` at boot if present → this is our hook.
- **Storage:** microSD (FAT) mountable; 16 MB SPI-NOR system flash (full backup exists, so
  experimentation is recoverable).
- **Access today:** root via serial (vendor default login) and telnet. We will add dropbear
  SSH and retire telnet.

---

## 3. Firmware strategy decision — custom `/system` image

**Decision (2026-12-21): build our own firmware image by replacing the `system`
partition, while keeping the vendor bootloader, kernel, and initramfs.** This is the clean
"own image" the project wants, without losing Wi-Fi or battery management.

Why this split — forced by the boot chain (U-Boot `bootargs`, confirmed from `boot.bin`):

| Partition | Format | Disposition |
|---|---|---|
| `boot` (U-Boot) | Ingenic snapshot/fast-boot | **keep** — no benefit to rebuilding |
| `kernel` | jzlzma uImage | **keep** — has every driver (sensor, IMP, Wi-Fi, MCU) |
| `rootfs` | **jzlzma** cpio **initramfs** (`root=/dev/ram0 rdinit=/linuxrc`) | **keep** — we have a decompressor but no compressor, and it must fit 3 MB / ~18 MB RAM; its `rcS` is the vendor plumbing we rely on |
| **`system`** | **squashfs 4.0 / xz / 128 KiB block** | **REPLACE — this is our image** |
| `config` | jffs2 | **ours** — settings/persistence |

No secure boot blocks this: U-Boot does only a uImage **CRC** (not a signature), and every
`RSA`/`Signature` string in the stock app is TLS/cloud, not firmware signing.

**How our code takes over** (from the kept `rcS`): init runs `dev_app &` resolved via
`PATH=/system/bin:…`. Our image ships **`/system/bin/dev_app` = our launcher** and omits the
stock cloud binaries, so the VicoHome/addx cloud app ceases to exist while
`dev_mcu_daemon`, the Wi-Fi `hichannel` stack, the sensor, and IMP keep running. (`rcS` also
backgrounds `addx_webrtc_run &` → we ship a no-op stub.) The other unconditional hook,
`/config/app.sh`, remains a backup entry point.

**`/system` is a thin overlay, not the OS.** It holds only `dev_app` (cloud app), audio
prompts, a few helper bins (`iperf`, `udhcpc`, `logcat`, …) and 11 `.ko` modules — **no
`sdkencode`, no `.so` libraries.** The OS core (busybox, libc + IMP libs, `sdkencode`,
`dev_mcu_daemon`, `insmod_wifi`) lives in the **initramfs**, which we keep untouched; `rcS`
even starts Wi-Fi + the MCU *before* `/system` mounts. So `/system` has **no bearing on
networking/power** — removing `dev_app` is low-risk.

**Derive, don't rebuild:** still build the image *from* the real on-flash `/system`
(`flash_backup/mtd_system.bin`) so the kept helpers/modules are byte-for-byte intact; **remove
only the cloud app layer** (`dev_app`, `addx_webrtc`, `addx_webrtc_run`) and add our launcher.

Capture/stream/upload (the "application brain") is then developed *inside* this image as a
cross-compiled `birdcam-agent` (see §4, and `build/`). Build + flash + recovery:
[`build/README.md`](build/README.md); pipeline: `build/build-system.sh`. Open-source pieces we
cross-compile and lift from the Ingenic ecosystem (toolchain, dropbear, the `prudynt-t`
streamer, IMP headers) are catalogued in [`THINGINO.md`](THINGINO.md).

---

## 4. Functional requirements

### 4.1 Boot & persistence (Phase 0)
- `FW-1` Install `/config/app.sh` as the persistent entry point; it launches our agent and
  survives reboot and OTA.
- `FW-2` **Dropbear SSH, key-only.** Replace cleartext telnet with dropbear set to
  public-key auth only (`-s`, all passwords disabled). Host key persists in
  `/config/dropbear/`; the operator's public key goes in `/config/dropbear/authorized_keys`
  (re-installed into the RAM rootfs's `/.ssh` each boot by `/system/bin/ssh-up`). Brings
  `scp`/`dbclient` too → real file transfer on/off the device. **Anti-lockout:** telnet stays
  up as a fallback until `/config/no-telnet` exists, so a missing/wrong key can't lock us out.
  Binary: static `mipsel` soft-float build from the thingino toolchain (`build/get-dropbear.sh`).
- `FW-2b` **USB-C console** (admin access over the cable). The stock kernel has **no USB
  serial gadget** (`u_serial`/`usb_f_acm`/`ttyGS` — verified absent in modules *and* in the
  decompressed kernel), so a `/dev/ttyACM0` tty is not possible without a custom kernel.
  Instead bring the port up as a **USB-Ethernet gadget** (modules present): RNDIS (Windows/
  Linux) by default, ECM (macOS/Linux) or legacy `g_ether` selectable; assign `10.55.0.1` and
  serve DHCP so a plugged-in computer reaches the shell via `telnet/ssh 10.55.0.1`.
  Implemented by `/system/bin/usb-console`, started from the launcher. **Note:** a USB gadget
  cannot show U-Boot/early-kernel boot — the **UART pads (`ttyS1`, 115200)** remain the only
  early-boot console.
- `FW-2d` **BLE silence.** Bluetooth here is a **separate chip on I²C** (`ble_scl/sda/int/
  rst_pin`), driven only by the stock `dev_app` via `/sys/class/gpio` — there is **no MCU
  command** and no Linux BT stack. Removing `dev_app` already leaves it uninitialised (it only
  advertises when the host commands it), so BLE is silent by construction. `/system/bin/ble-off`
  additionally holds the chip in **hardware reset** (reset GPIO read from `/config/hardware.ini`
  `ble_rst_pin`). Verify with a phone BLE scanner. *(MCUs: Hi3861L main + HC32L110C6UA sub.)*
- `FW-2e` **Sub-1GHz chime silence.** A TX-only **HopeRF CMT2119A** (bit-banged via
  `cmt2119a_send.ko` / `/dev/cmt2119a`) is loaded & keyed by **`sdkencode`** (kept), not
  `dev_app`. It emits only during a doorbell/chime "ring" burst, which is triggered by the MCU
  wakeup type + the stock app — never generated by our image (no doorbell button, no
  `dev_app`), so it's idle. `/system/bin/sub1g-off` removes the TX driver as insurance.
  Permanent gate (manual): set `sub1g_enable=0` in `/config/codec_profile.json` (do **not**
  auto-edit — that file also holds the video-codec config).
- `FW-3` Set a **static IP** (or DHCP reservation) and a stable hostname.
- `FW-4` **Kill-switch stock cloud:** prevent `dev_app`'s cloud modules (mqtt, http2,
  `xfrpc` tunnel, cloudstorage, log upload) from reaching the internet. Mechanisms, in
  order of preference: (a) don't launch them; (b) `iptables`/`nft` egress allowlist to only
  our cloud; (c) null-route the vendor domains + the hardcoded CN DNS resolvers
  (114/180/223) via `/etc/hosts` + a pinned `resolv.conf`.
- `FW-5` Set DNS to a resolver *we* choose (router or a known-good public resolver), never
  the firmware's Chinese fallbacks.

### 4.2 Live video (Phase 1)
- `FW-6` Serve **RTSP** (H.264) on the LAN, and/or **WebRTC** for low-latency browser view.
- `FW-7` Two substreams: a full-res "main" and a low-bitrate "sub" for thumbnails/preview.
- `FW-8` Live view must work with the internet down.

### 4.3 Event capture (Phase 2)
- `FW-9` **Continuous pre-roll ring buffer** (≥ 2 s, configurable) so a clip begins *before*
  the trigger. This is the make-or-break feature for fast-arriving birds.
- `FW-10` **Motion/zone trigger**: pixel-change detection on a configurable feeder/perch
  zone, tuned for small fast subjects. PIR is a secondary/assist trigger, not primary.
- `FW-11` On trigger, cut an **MP4 clip** (pre-roll + event + tail) and select the
  **sharpest keyframe** (focus metric → `keyframe.sharpness` in the event JSON).
- `FW-12` Write clip + keyframe to **SD first** (durable), then enqueue for upload.
- `FW-13` Debounce/coalesce: one bird visit = one event; a `cooldownMs` prevents clip spam.
- `FW-14` Optional capture schedule (e.g., civil-dawn → dusk) to save battery.

### 4.4 Upload agent (Phase 2)
- `FW-15` Build and POST the **event JSON** (`INTERFACES.md` §2) to `POST /v1/events`,
  then PUT media to the returned targets, then `POST .../complete`.
- `FW-16` **Store-and-forward queue** on SD: survive reboots, retry with backoff, upload in
  ULID order, cap disk usage, drop oldest when full (configurable).
- `FW-17` Auth with the per-device **bearer token** from `/config` (`INTERFACES.md` §5).
- `FW-18` Send the keyframe only for AI (full-res main for the clip, downsizable still);
  never stream frames to the cloud.
- `FW-19` Pull config from `GET /v1/config` (zones, schedule, thresholds, cloud base URL)
  and apply without a reboot.
- `FW-20` Heartbeat with battery/rssi/fw version.

### 4.5 Power policy (Phase 4)
- `FW-21` Configurable **power modes**, because keep-awake (needed for always-ready live
  view) conflicts with battery life:
  - `performance` — SoC stays up; best for mains/strong-solar; instant live + motion.
  - `balanced` — stay up while charging / battery > threshold; otherwise sleep and
    **wake on PIR**, boot fast, capture, upload, sleep.
  - `eco` — PIR-wake only; no standing live view.
- `FW-22` Report battery/charge and mode in heartbeat so the client can show it.
- `FW-23` Never starve the MCU watchdog; integrate with (don't fight) the sleep-vote daemon.

### 4.6 Non-functional
- `FW-24` **Recoverable:** keep the stock image flashable; our changes live in `/config`
  + SD, not by overwriting system partitions, until Phase-B maturity.
- `FW-25` **Fail-safe:** if our agent crashes, the watchdog/daemon keep the device alive and
  SSH-reachable; the agent auto-restarts.
- `FW-26` **Private by default:** no outbound connection except to our cloud base URL and
  the chosen DNS/NTP.
- `FW-27` Time sync from a chosen NTP (needed for correct event timestamps).

---

## 5. On-device layout (target)

Built into the custom `/system` image (squashfs, flashed to mtd5 — a thin overlay):
```
/system/
  bin/
    dev_app           # OUR launcher (replaces the stock cloud app; rcS starts it)
    addx_webrtc_run   # no-op stub (silences rcS)
    birdcam-agent     # our supervisor: capture → clip → queue → upload (added as it lands)
    iperf, udhcpc, logcat, pcm_play, …   # vendor helper bins: KEPT
  lib/modules/        # 11 vendor .ko: KEPT
  audio/              # vendor voice prompts: KEPT
# (OS core — busybox, libc, IMP libs, sdkencode, dev_mcu_daemon, insmod_* — is in the
#  INITRAMFS, which this image does not touch.)
```
Writable state in `/config` (jffs2, mtd6) and on SD:
```
/config/
  app.sh              # optional backup launcher hook (rcS runs it if present)
  birdcam/
    config.json       # cached cloud config (zones, schedule, thresholds, base URL)
    device.token      # cloud bearer token (chmod 600)
    dropbear/         # host keys + authorized_keys (once telnet is retired)
/mnt/sd/birdcam/
  spool/              # store-and-forward upload queue (event JSON + media, ULID-named)
  recordings/         # optional local retention independent of cloud
```

---

## 6. Open questions / risks

Resolved by analysis:
- ~~Signature/verified boot on partitions?~~ **No** — U-Boot does only a uImage CRC; app
  `RSA`/`Signature` strings are TLS/cloud. A custom `/system` boots.
- ~~How is the rootfs loaded?~~ **initramfs** (`root=/dev/ram0`), jzlzma-compressed → kept.

Still open:
- **Does removing the cloud app leave the SoC awake, or does `dev_mcu_daemon` auto-sleep
  without a NO_SLEEP vote?** Empirically, killing stock `dev_app` kept the SoC up 230 s+, so
  "no voter ⇒ stays awake" looks right — but confirm with the custom image running; if it
  sleeps, have the launcher cast a keep-awake vote via `dev_mcu_test`.
- **Do any kept initramfs daemons need a `/system/lib` library that only the cloud app
  pulled in?** Mitigated by deriving from stock (we delete only app binaries, keep all libs),
  but verify Wi-Fi/MCU after the first custom boot.
- **squashfs compat:** stock uses xz / 128 KiB / v4.0 with no BCJ filter (xz squashfs has no
  MIPS BCJ anyway). Pinned in `build/`; re-check with `unsquashfs -s` if a future image
  won't mount.
- Does the kept encoder (`sdkencode`) expose a usable local RTSP/pre-roll without the cloud
  app, or do we drive IMP directly for capture? (Phase-3 question.)
- `iptables`/`nft` availability for egress control — with the cloud app gone from the image,
  this matters less (nothing dials out), but still enumerate for defense-in-depth.
- **USB-C gadget (`FW-2b`) bench unknowns:** does entering device mode (`rmmod dwc2` +
  `dwc2-device`) interfere with **charging** on that port (likely not — charging is a PMIC/MCU
  path — but verify)? Does RNDIS bind cleanly via configfs, or is `g_ether` the reliable path
  here? Confirm the PC enumerates and gets a DHCP lease from `udhcpd`.
- Battery draw in `balanced` vs `performance` — measure before committing a default.
- OTA: stock SD `upgrade.fw` would overwrite our `/system`; keep stock update checks out of
  our image and document the repack-with-our-`system.bin` path for intentional updates.

---

## 7. Deliverables

- `app.sh` + agent supervisor, SSH enablement, cloud kill-switch (Phase 0).
- Documented local RTSP/WebRTC bring-up (Phase 1).
- Capture+upload agent implementing `INTERFACES.md` §2/§4 with SD store-and-forward (Phase 2).
- Power-mode manager (Phase 4).
- A reproducible "apply to a fresh stock device" install script + a restore-to-stock note.
