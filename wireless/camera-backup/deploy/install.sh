#!/bin/sh
# Run from the source tree after building, or from a standalone bundle.
set -eu
cd "$(dirname "$0")"
exec python3 -I -B ./push.py --adb "$@"
