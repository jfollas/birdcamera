# Plan: move the agent from the SD card into flash

Status: planned, not started. Do it once the software is final, because every later change to the
built-in copy means rewriting the whole `system` partition.

## Goal

- Without a card, or with a dead one: live view, check-ins and remote wake keep working, and photos and
  clips are still uploaded when the network is up.
- With a card: everything as now. The card holds photos while offline, logs and settings files.
- Wake to first photo is no slower than today, and faster if step 1 shows it can be.

## Facts

| | |
|---|---|
| `system` partition | 6,586,368 bytes, squashfs, read-only |
| Full image with agent and micrec (built and measured) | xz 4.45 MB, gzip 5.10 MB, lzo 5.46 MB; lz4 leaves only 94 KB |
| `/config` | 512 KB, writable; too small for the agent (6.5 MB, 1.6 MB with xz) |
| Built-in storage ready / card ready | 1.2 s / 2.25 s after boot |
| Agent starts today | 2.3 s after boot |

- **If `/system` cannot be mounted, rcS runs the vendor's `recovery`**, a separate system in its own
  partition. We may still be able to reach the camera there (see "Update and recovery options"), but that is
  untested, so plan on needing the flash clip (CH341A) and `flash_backup/`. An image is checked in flash
  before any reboot.
- If `/system` mounts but our files in it are bad, `/config/app.sh` and `boot.sh` still run: Wi-Fi and
  telnet come up. SSH does not, as dropbear is in `/system`.
- The vendor's SD-card update (`upgrade.fw`) does not run at a normal power-on any more: that check is in the
  vendor's `dev_app`, which our image replaces.

## Ready to start when

- [ ] The battery test is evaluated and the sleep settings are chosen.
- [ ] Motion photos have run outdoors for some days, with real birds.
- [x] Clips play with sound on an iPad (2026-12-23), which uses the same browser engine as an iPhone.
- [ ] `wake_url` is refused without its `wake_token`, as `cloud_url` is.
- [ ] No agent change has been needed for a week.
- [ ] The flash clip is at hand and `flash_backup/birdcam_all_16MB.bin` is also stored elsewhere.

## Steps

### 1. Measure first, without writing flash

Unpacking xz on this processor may cost more time than waiting for the card. Mount test images from a
file, or run the agent from one, and measure the time from start to "ready" with cold caches for xz, gzip
and lzo (first check which of these the camera's squashfs module really supports). Also watch free
memory, as unpacked program pages are dropped and unpacked again when memory is short.

**Decision:** use the fastest format that fits. If none beats 2.3 s, built-in becomes only the fallback
for a missing card, the card copy stays the default, and steps 2 to 5 still apply.

### 2. Make the agent work without a card

- `boot.sh`: start the agent without waiting for the card, and keep it running when the card is removed.
  A settings file on the card is still applied, followed by an agent restart.
- Agent: before the card is mounted, or without one, keep events in `/tmp` with a small fixed limit
  (memory is tight: 2 to 5 MB free), oldest dropped first. Move them to the card when it appears.
- Sleep loses what is in `/tmp`. Upload first; give up after the existing 60 s offline limit and log it.
- `wakes.csv`, `telemetry.csv` and `last-photo`: skip or keep in `/tmp` without a card.

All of this can be built and tested with the agent still on the card.

### 3. Choose which copy runs

New setting `agent = flash | card`, default `flash`. It is read from `/config`, so choosing costs no wait.

- `card`: for development and quick fixes. Works as today; falls back to the built-in copy if the card
  or the file is missing, or the card copy exits within 30 s three times in a row.
- The log and the heartbeat's `fwVersion` say which copy is running. Give each build its own version;
  it has stayed `bc-fw-0.3.1` through many builds.

### 4. Build and flash

- `build-system.sh`: add the agent; fail if less than 256 KB stays free. Confirm no settings, keys or
  tokens are in the image. micrec stays in `/config`, where it starts just as early.
- `flash-system.sh`. SSH itself runs from
  `/system`, so the script must run detached, with only tools from the vendor's rootfs, and log to the
  card. After writing, read the partition back and compare its md5 with the image. On a mismatch write
  again, then the previous image, and never reboot.
- Before: USB power in, `sleep = off`, agent stopped, new image, current image and stock image on the
  card with their md5 sums checked there.
- **Ask the owner right before writing.**

### 5. Check, then settle

- [ ] SSH, Wi-Fi, live view, remote wake and hourly check-in work.
- [ ] Motion wake: photo and clip with sound; wake-to-photo time compared with before.
- [ ] The same without a card, and with the card pulled out while running.
- [ ] A broken agent on the card falls back to the built-in one.
- [ ] Sleep current unchanged: one more overnight battery run.
- [ ] Then remove the agent from the card and set `agent = flash`.

## Going back

- Agent problem: put a working agent on the card and set `agent = card`. No flashing.
- Image problem with the camera reachable: flash the previous image the same way.
- Camera unreachable: flash clip and the 16 MB backup, then restore `/config`.

## Update and recovery options (for later)

Not needed for the prototype: it can be opened and reflashed with the clip. This is for when cameras need
firmware updates without that. It comes from reading the flash backup; **nothing here was tried on the
camera** unless it says so.

### What starts what

1. The processor's boot ROM loads the first-stage loader from the `boot` partition.
2. That loader starts the kernel and root filesystem directly. It starts U-Boot instead when the kernel or
   root filesystem is damaged, or when Linux asked for recovery (`recovery` command: a marker in a register
   that survives the reboot). It also supports holding a button, but the pin is set to -1 (off) in the `tag`
   partition of this camera.
3. U-Boot has SD card commands but does not use them. Its default `bootcmd` starts the `recovery` partition
   (flash offset 0x658000).

A bad `/system` is not noticed by the loader. rcS handles that one, by running `recovery`.

### What the recovery system does

- Mounts `/config`, loads the SD card and Wi-Fi drivers, starts `telnetd` and runs **our `/config/app.sh`**.
  So Wi-Fi and telnet may come up. There is no SSH. Its `dev_mcu_*` tools are other builds than the main
  system's, so our Wi-Fi commands may behave differently.
- Its `recovery_app` looks for `upgrade.fw` on the card, unpacks it, checks `FW.md5`, and writes the
  partitions whose version differs: boot, tag, kernel, rootfs, system, and also the chip (MCU) firmware.
  No sign of a signature check in its messages; not confirmed in the code.

### Options

| Option | Opens the case | State |
|---|---|---|
| Over Wi-Fi: agent downloads an image, checks it, writes `system`, reads it back, reboots | no | to build; the same steps as `flash-system.sh`. Best choice for normal updates |
| Our own image from the SD card, installed by `boot.sh` | no | to build; for a camera without network. Must check that the image is ours |
| Vendor's `upgrade.fw` format, through recovery | no | untested; puts the vendor's software back, or takes a repacked image if there is no signature check. Leave the chip firmware out: our remote wake depends on it |
| Boot ROM from an SD card, by shorting flash pins 5 and 6 at power-on | yes | untested; [described by Thingino](https://github.com/themactep/thingino-firmware/wiki) for this chip family. Needs a boot loader made for the T23. Works without U-Boot. Shorting the wrong pins can destroy the board |
| Flash clip (CH341A) and the 16 MB backup | yes | the fallback for the prototype |

There is one `system` partition, so a power cut while writing leaves it broken. Unattended updates need a
way back that works by itself: recovery with our `/config/app.sh` could be that, if the test below passes.

### Test before relying on recovery

With the flash clip ready, USB power in, `sleep = off` and **no `upgrade.fw` on the card**, run `recovery`.
See whether Wi-Fi and telnet come up, whether the camera leaves recovery after a plain reboot, and what
`recovery_app` does without a file. Ask the owner first: if it does not come back, the case must be opened.
