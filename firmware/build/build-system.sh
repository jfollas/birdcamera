#!/bin/sh
# Build a custom /system squashfs image for the T23 bird-cam.
#
# Strategy (see ../SPEC.md §3): DERIVE from the stock /system so every vendor
# shared library and kernel module the kept initramfs needs (IMP, Wi-Fi, MCU)
# is retained; REMOVE only the cloud application layer; ADD our launcher.
#
#   stock /system  ─(copy)─►  .stage/  ─(rm cloud apps)─►  ─(overlay/)─►  mksquashfs
#
# Output: out/system.bin  — flash to /dev/mtd5 ("system"). See README.md.
#
# Env overrides:
#   STOCK=/path/to/extracted/system/tree   (default: ../../fw_analysis/sqfs)
set -eu

HERE=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
# Authoritative source = the REAL on-flash /system from our verified backup.
# (The .fw-derived fw_analysis/sqfs is a near-identical copy; the device runs this one.)
STOCK_IMG="${STOCK_IMG:-$HERE/../../flash_backup/mtd_system.bin}"
OVERLAY="$HERE/overlay"                            # files layered onto /system root
STAGE="$HERE/.stage"
OUT="$HERE/out/system.bin"
PART_BYTES=6586368                                 # system partition = 6432 KiB

# squashfs params MUST match the stock image (unsquashfs -s): v4.0, xz, 128 KiB block.
# -all-root forces uid/gid 0 since we build as an unprivileged user.
MKSQ_OPTS="-comp xz -b 131072 -noappend -all-root"

# Cloud app binaries to strip (everything else is kept).
CLOUD_APPS="dev_app addx_webrtc addx_webrtc_run"

echo "[build] stock /system image : $STOCK_IMG"
[ -f "$STOCK_IMG" ] || { echo "ERROR: stock image not found at $STOCK_IMG (set STOCK_IMG=...)"; exit 1; }

rm -rf "$STAGE" "$HERE/out"
mkdir -p "$HERE/out"

echo "[build] extracting stock /system from the on-flash image ..."
unsquashfs -d "$STAGE" "$STOCK_IMG" >/dev/null
[ -d "$STAGE/bin" ] && [ -d "$STAGE/lib" ] || { echo "ERROR: extracted tree has no bin/ + lib/ — wrong image?"; exit 1; }

echo "[build] removing stock cloud app layer: $CLOUD_APPS"
for f in $CLOUD_APPS; do
    find "$STAGE" -maxdepth 3 -name "$f" -print -delete 2>/dev/null || true
done

echo "[build] applying birdcam overlay ..."
cp -a "$OVERLAY"/. "$STAGE"/
# overlay files must be executable regardless of host umask
for s in $(ls "$OVERLAY/bin" 2>/dev/null); do
    [ -f "$STAGE/bin/$s" ] && chmod 0755 "$STAGE/bin/$s"
done

echo "[build] mksquashfs ..."
mksquashfs "$STAGE" "$OUT" $MKSQ_OPTS >/dev/null

SZ=$(wc -c < "$OUT")
printf '[build] built %s : %s bytes  (partition %s, %s free)\n' \
    "$OUT" "$SZ" "$PART_BYTES" "$((PART_BYTES - SZ))"
[ "$SZ" -le "$PART_BYTES" ] || { echo "ERROR: image exceeds the system partition!"; exit 1; }

echo "[build] --- superblock (must read: SQUASHFS 4:0, xz, block 131072) ---"
unsquashfs -s "$OUT" | sed -n '1,8p'

LL=$(unsquashfs -ll "$OUT" 2>/dev/null)
echo "[build] --- our launcher present? (expect our ~2KB scripts) ---"
echo "$LL" | grep -E '/bin/(dev_app|addx_webrtc_run)$' || echo "WARN: launcher not found in image"

echo "[build] --- vendor overlay retained? ---"
printf '  kernel modules (.ko): %s\n' "$(echo "$LL" | grep -c '\.ko$')"
printf '  audio prompts       : %s\n' "$(echo "$LL" | grep -c '/audio/')"
printf '  helper bins (udhcpc): %s\n' "$(echo "$LL" | grep -c '/bin/udhcpc$')"

echo "[build] --- stock cloud app gone? (expect: dev_app is our script, no addx_webrtc binary) ---"
echo "$LL" | grep -E '/bin/dev_app$' | awk '{printf "  dev_app size = %s bytes (small = our script)\n",$3}'
echo "$LL" | grep -E '/addx_webrtc$' >/dev/null && echo "  WARN: addx_webrtc binary survived" || echo "  ok: addx_webrtc removed"

echo "[build] md5: $(md5sum "$OUT" | cut -d' ' -f1)"
echo "[build] DONE -> $OUT   (flash to /dev/mtd5; see README.md)"
