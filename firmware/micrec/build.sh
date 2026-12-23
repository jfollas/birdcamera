#!/bin/sh
# Builds micrec for the camera. TOOLCHAIN: a mipsel soft-float musl toolchain (see ../build/get-dropbear.sh).
set -eu
cd "$(dirname "$0")"
: "${TOOLCHAIN:?set TOOLCHAIN=/path/to/mipsel-linux-muslsf-cross}"
CC="$TOOLCHAIN/bin/mipsel-linux-muslsf-gcc"
mkdir -p out
"$CC" -static -Os -s -Wall -Wextra -march=mips32r2 -o out/micrec micrec.c
ls -l out/micrec
