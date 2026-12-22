#!/usr/bin/env bash
# get-dropbear.sh — produce a static mipsel (XBurst1, soft-float) dropbear and
# drop dropbear/dropbearkey/dbclient/scp into overlay/bin so build-system.sh
# bakes them into the image. Run on a machine with internet + a toolchain.
#
# WHY static: the device uses uClibc 0.9.33.2; a STATIC musl binary has no libc
# dependency and runs regardless. WHY soft-float: XBurst1 has no FPU.
#
# Two methods — pick with METHOD=:
#   METHOD=musl   (default) download a prebuilt mipsel-linux-musl soft-float
#                 toolchain (musl-cross-make style) and build dropbear static.
#   METHOD=thingino  use thingino's own XBurst1 musl toolchain — best match;
#                 point TOOLCHAIN=/path/to/.../host/bin at an existing checkout
#                 (…/output/<profile>/host/bin from a thingino build).
#
# After it runs, re-run ./build-system.sh to bake the binaries in.
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
OVBIN="$HERE/overlay/bin"
WORK="${WORK:-/tmp/dropbear-build}"
DBVER="${DBVER:-2022.83}"
TRIPLE="${TRIPLE:-mipsel-linux-musl}"
METHOD="${METHOD:-musl}"
mkdir -p "$OVBIN" "$WORK"; cd "$WORK"

# --- 1. toolchain --------------------------------------------------------------
CC_PREFIX=""
case "$METHOD" in
  thingino)
    : "${TOOLCHAIN:?set TOOLCHAIN=/path/to/thingino/output/<profile>/host/bin}"
    export PATH="$TOOLCHAIN:$PATH"
    CC_PREFIX="$(ls "$TOOLCHAIN" | sed -n 's/-gcc$//p' | head -1)"   # e.g. mipsel-thingino-linux-musl
    ;;
  musl)
    # Prebuilt soft-float mipsel musl toolchain. Mirror list — try in order.
    TC_DIR="$WORK/mipsel-linux-musl-cross"
    if [ ! -x "$TC_DIR/bin/${TRIPLE}-gcc" ]; then
      for URL in \
        "https://more.musl.cc/11/x86_64-linux-musl/mipsel-linux-musl-cross.tgz" \
        "https://musl.cc/mipsel-linux-musl-cross.tgz" ; do
        echo "[tc] trying $URL"
        if curl -fL --retry 2 -o tc.tgz "$URL"; then tar xf tc.tgz && break; fi
      done
      [ -x "$TC_DIR/bin/${TRIPLE}-gcc" ] || { echo "ERROR: no toolchain. Use METHOD=thingino TOOLCHAIN=..."; exit 1; }
    fi
    export PATH="$TC_DIR/bin:$PATH"
    CC_PREFIX="$TRIPLE"
    ;;
  *) echo "unknown METHOD=$METHOD"; exit 1;;
esac
echo "[tc] using ${CC_PREFIX}-gcc"; "${CC_PREFIX}-gcc" --version | head -1

# --- 2. dropbear source --------------------------------------------------------
SRC="$WORK/dropbear-$DBVER"
if [ ! -d "$SRC" ]; then
  curl -fL -o db.tar.bz2 "https://matt.ucc.asn.au/dropbear/releases/dropbear-$DBVER.tar.bz2"
  tar xf db.tar.bz2
fi
cd "$SRC"

# --- 3. build static, soft-float, multi-call ----------------------------------
# MULTI=1 -> one 'dropbearmulti' containing dropbear/dropbearkey/dbclient/scp.
make clean >/dev/null 2>&1 || true
./configure --host="$CC_PREFIX" \
    CC="${CC_PREFIX}-gcc" \
    CFLAGS="-Os -ffunction-sections -fdata-sections -msoft-float" \
    LDFLAGS="-static -Wl,--gc-sections"
make -j"$(nproc)" PROGRAMS="dropbear dropbearkey dbclient scp" MULTI=1 STATIC=1

# --- 4. install into overlay/bin ----------------------------------------------
"${CC_PREFIX}-strip" dropbearmulti
cp -f dropbearmulti "$OVBIN/dropbearmulti"
for app in dropbear dropbearkey dbclient scp; do
    ln -sf dropbearmulti "$OVBIN/$app"
done
echo "[ok] installed:"; ls -l "$OVBIN"/dropbear* "$OVBIN"/dbclient "$OVBIN"/scp
file "$OVBIN/dropbearmulti" || true
echo "[next] cd $HERE && ./build-system.sh   # bake into the image"
