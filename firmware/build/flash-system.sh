#!/bin/sh
# flash-system.sh — flash a custom /system image to the T23 "system" partition.
# RUN THIS ON THE CAMERA (telnet or serial root), from the SD card.
#
#   usage:  sh /tmp/sd/flash-system.sh [image]      (default image: /tmp/sd/system.bin)
#   restore stock:  sh /tmp/sd/flash-system.sh /tmp/sd/mtd_system.bin
#
# Safe by construction: verifies squashfs magic, finds the "system" partition BY
# NAME (never a hard-coded number), checks it fits, keeps the SoC awake, lazily
# unmounts /system so the live read-path can't be corrupted mid-write, and asks
# you to type GO before erasing anything. Uses only busybox builtins (no sed/awk/cut).
set -u
IMG="${1:-/tmp/sd/system.bin}"
log() { echo "[flash] $*"; }

[ -f "$IMG" ] || { log "image not found: $IMG"; exit 1; }

# 1) must be a squashfs ('hsqs' magic) — refuse anything else
magic=$(dd if="$IMG" bs=4 count=1 2>/dev/null)
case "$magic" in
    hsqs*) : ;;
    *) log "REFUSING: $IMG is not a squashfs image (bad magic)"; exit 1 ;;
esac

# 2) find the 'system' mtd BY NAME from /proc/mtd (header line won't match)
MTD=""; PART_BYTES=0
while read dev size esz name; do
    if [ "$name" = '"system"' ]; then
        MTD="/dev/${dev%:}"
        PART_BYTES=$(( 0x$size ))
    fi
done < /proc/mtd
[ -n "$MTD" ] || { log "no 'system' partition in /proc/mtd — aborting"; exit 1; }

IMG_BYTES=$(wc -c < "$IMG")
log "image : $IMG  ($IMG_BYTES bytes)"
log "target: $MTD  (partition $PART_BYTES bytes)"
[ "$IMG_BYTES" -le "$PART_BYTES" ] || { log "image larger than partition — aborting"; exit 1; }

# 3) md5 (informational; compare against the value printed by the build)
set -- $(md5sum "$IMG"); log "md5(image) = $1"

# 4) keep the SoC awake during the write (stock app would power-gate ~16 s after boot)
killall dev_app        2>/dev/null
killall addx_webrtc_run 2>/dev/null; killall addx_webrtc 2>/dev/null
dev_mcu_test --wdg_off 2>/dev/null

# 5) detach the live /system so on-demand squashfs reads can't hit the flash we overwrite
umount /system 2>/dev/null || umount -l /system 2>/dev/null

# 6) confirm, then erase+write+verify, then reboot into the new /system
printf '[flash] About to ERASE and WRITE %s. Type GO to proceed: ' "$MTD"
read ans
[ "$ans" = "GO" ] || { log "aborted by user — nothing written"; exit 1; }

if flashcp -v "$IMG" "$MTD"; then
    sync
    log "OK. Rebooting into the new /system in 2s..."
    sleep 2
    reboot
else
    log "flashcp FAILED. Do NOT reboot. Re-run with the stock backup:"
    log "   sh $0 /tmp/sd/mtd_system.bin"
    exit 1
fi
