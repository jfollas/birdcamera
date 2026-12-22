#!/bin/sh
# Cross-compile birdcam-agent for the camera: mipsel (little-endian MIPS32), SOFT-FLOAT
# (the T23/XBurst1 has no FPU), fully static (CGO off -> no libc dependency, so it runs on
# the device's uClibc userland regardless). Matches the dropbear ABI we already proved works.
set -eu
HERE="$(cd "$(dirname "$0")" && pwd)"
OUT="${OUT:-$HERE/out}"
mkdir -p "$OUT"
cd "$HERE"

CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat \
  go build -trimpath -ldflags "-s -w" -o "$OUT/birdcam-agent" .

echo "built: $OUT/birdcam-agent"
file "$OUT/birdcam-agent" 2>/dev/null || true
ls -l "$OUT/birdcam-agent"
