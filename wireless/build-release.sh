#!/bin/sh
# Linux/macOS host, from any working directory. Never connects to a device.
set -eu
case "$#" in
  0) output= ;;
  1) case "$1" in
       /*) output=$1 ;;
       *) output=$PWD/$1 ;;
     esac ;;
  *) echo "usage: sh build-release.sh [output.zip]" >&2; exit 2 ;;
esac
cd "$(dirname "$0")"
sh camera-gui/build.sh
(
    cd camera-backup
    # A documentation-only commit must not change the application bundle.
    CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -buildvcs=false -trimpath -ldflags '-s -w' \
        -o ../artifacts/gui/camerad ./cmd/camerad
)
if [ -n "$output" ]; then
    python3 -I -B camera-backup/deploy/push.py --bundle "$output"
fi
