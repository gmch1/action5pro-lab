#!/bin/sh
set -eu
cd "$(dirname "$0")"
out=../artifacts/gui
mkdir -p "$out"
compile() {
    if command -v aarch64-linux-gnu-gcc >/dev/null; then
        aarch64-linux-gnu-gcc "$@"
    else
        "${ZIG_PYTHON:-$out/env/bin/python}" -m ziglang cc -target aarch64-linux-gnu.2.28 "$@"
    fi
}
for variant in menu trial; do
    flags=""
    if [ "$variant" = trial ]; then flags=-DLAB_INPUT; fi
    compile -std=c11 -fPIC -shared -O2 -g0 -s -Wall -Wextra -Werror -fvisibility=hidden \
        -Wl,-z,relro,-z,now -Wl,--no-undefined $flags plugin.c ui.c sha256.c observe.c job.c wifi.c \
        -o "$out/$variant.so" -ldl -pthread
    test "$(nm -D --defined-only "$out/$variant.so" | awk '$2=="T"{print $3}')" = gui_image_loader_create
done
