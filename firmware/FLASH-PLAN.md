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

- **If `/system` cannot be mounted, rcS runs the vendor's `recovery`.** It reboots into a separate vendor
  system without our software, Wi-Fi settings or SSH. Assume that getting back then needs the flash clip
  (CH341A) and `flash_backup/`. So an image is checked in flash before any reboot.
- If `/system` mounts but our files in it are bad, `/config/app.sh` and `boot.sh` still run: Wi-Fi and
  telnet come up. SSH does not, as dropbear is in `/system`.
- **The vendor's SD-card update (`upgrade.fw` in the card's root) does not run at a normal power-on any
  more.** The check is in the vendor's `dev_app`, which our image replaces. The vendor's `recovery` system
  has the same check of its own (found by reading its program, never tried). So a card with the stock
  `upgrade.fw` may bring the camera back once it is in recovery, without a flash clip. Unknown: whether
  recovery installs it without the vendor's app or cloud, whether it checks a signature, and which
  partitions it rewrites.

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

The vendor's SD-card update is not a way to install our image: it would mean booting into `recovery` on
purpose, with no way in if it refuses the file. Use the hand-flash below.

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
- Camera unreachable: if it is in `recovery`, the stock vendor `upgrade.fw` on a FAT32 card is worth one try
  (untested; it puts the vendor's software back). Otherwise flash clip and the 16 MB backup, then restore `/config`.
