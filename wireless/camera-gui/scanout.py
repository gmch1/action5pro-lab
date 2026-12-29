"""Rear display AR24 readback adapted from AlliotTech/action-control, MIT.
See LICENSE.AlliotTech. No camera preview or process memory reads.
"""
import base64
import ctypes
import hashlib
import os
import pathlib
import re
import struct
import sys
import time
import zlib

MAX_BUFFER_BYTES = 4 * 1024 * 1024
DRM_STATE = "/sys/kernel/debug/dri/0/state"


def drm_planes(state):
    """Parse only complete plane blocks; CRTC/connector tails are separate."""
    planes = []
    for block in re.split(r"(?m)(?=^(?:plane|crtc|connector)\[)", state):
        match = re.match(r"plane\[(\d+)\]: ([^\n]+)\n", block)
        if not match:
            continue
        crtc = re.search(r"^\tcrtc=([^\n]+)$", block, re.M)
        fb = re.search(r"^\tfb=(\d+)$", block, re.M)
        if not crtc or not fb or int(fb[1]) == 0:
            continue
        fmt = re.search(r"^\t\tformat=(\S+)", block, re.M)
        planes.append({"plane_id": int(match[1]), "crtc": crtc[1],
                       "fb_id": int(fb[1]), "format": fmt[1] if fmt else None})
    return planes


def packed_pixels(data, pitch, width=400, height=712, offset=0):
    if not (0 < width <= 2048 and 0 < height <= 2048 and width * 4 <= pitch <= 8192):
        raise ValueError("Invalid pixel geometry")
    if offset < 0 or offset + (height - 1) * pitch + width * 4 > len(data):
        raise ValueError("Short pixel buffer")
    return b"".join(data[offset + y * pitch:offset + y * pitch + width * 4]
                    for y in range(height))


def libc_handle():
    lib = ctypes.CDLL(None, use_errno=True)
    lib.syscall.restype = ctypes.c_long
    lib.mmap.restype = ctypes.c_void_p
    lib.mmap.argtypes = [ctypes.c_void_p, ctypes.c_size_t, ctypes.c_int,
                        ctypes.c_int, ctypes.c_int, ctypes.c_long]
    lib.munmap.argtypes = [ctypes.c_void_p, ctypes.c_size_t]
    lib.ioctl.argtypes = [ctypes.c_int, ctypes.c_ulong, ctypes.c_void_p]
    return lib


def ioctl(lib, fd, request, argument):
    if lib.ioctl(fd, request, ctypes.byref(argument)) < 0:
        raise OSError(ctypes.get_errno(), f"readback ioctl {request:#x}")


def read_dma(lib, fd, size):
    if not 0 < size <= MAX_BUFFER_BYTES:
        raise ValueError("Unexpected DMA buffer size")
    address = lib.mmap(None, size, 1, 1, fd, 0)  # PROT_READ, MAP_SHARED
    if address == ctypes.c_void_p(-1).value:
        raise OSError(ctypes.get_errno(), "Read-only DMA mapping")
    try:
        flags = ctypes.c_uint64(1)  # DMA_BUF_SYNC_READ | START
        ioctl(lib, fd, 0x40086200, flags)
        try:
            return ctypes.string_at(address, size)
        finally:
            flags.value = 5  # DMA_BUF_SYNC_READ | END
            ioctl(lib, fd, 0x40086200, flags)
    finally:
        lib.munmap(address, size)


def capture_scanout(lib, plane):
    fd = os.open("/dev/dri/card0", os.O_RDONLY | os.O_CLOEXEC)
    # drm_mode_fb_cmd2: 17 u32, alignment padding, 4 u64. Linux UAPI, 104 bytes.
    fb = (ctypes.c_uint64 * 13)()
    values = ctypes.cast(fb, ctypes.POINTER(ctypes.c_uint32))
    values[0] = plane["fb_id"]
    acquired = False
    try:
        ioctl(lib, fd, 0xC06864CE, fb)  # DRM_IOCTL_MODE_GETFB2
        acquired = True
        width, height, fmt = values[1], values[2], values[3]
        pitch, offset = values[9], values[13]
        if fmt != 0x34325241 or fb[9] != 0 or not (400 <= width <= 448 and 712 <= height <= 736):
            raise ValueError("Unsupported rear AR24 scanout layout")
        prime = (ctypes.c_int32 * 3)(values[5], os.O_CLOEXEC, -1)
        ioctl(lib, fd, 0xC00C642D, prime)  # DRM_IOCTL_PRIME_HANDLE_TO_FD, read only
        try:
            data = read_dma(lib, prime[2], offset + pitch * height)
        finally:
            os.close(prime[2])
        # Check selection immediately after the copy. PNG compression and other
        # plane captures can span several normal double-buffer flips.
        copied_ns = time.monotonic_ns()
        selected = {(p["plane_id"], p["fb_id"]) for p in drm_planes(pathlib.Path(DRM_STATE).read_text())}
        still_selected = (plane["plane_id"], plane["fb_id"]) in selected
        pixels = packed_pixels(data, pitch, offset=offset)
        return {**plane, "width": 400, "height": 712,
                "copied_ns": copied_ns, "still_selected": still_selected,
                "sha256": hashlib.sha256(pixels).hexdigest(),
                "pixels_zlib": base64.b64encode(zlib.compress(pixels)).decode()}
    finally:
        try:
            if acquired:
                for handle in set(values[5:9]) - {0}:
                    ioctl(lib, fd, 0x40086409, (ctypes.c_uint32 * 2)(handle, 0))  # GEM_CLOSE
        finally:
            os.close(fd)


def png_from_bgra(pixels, width, height, portrait=False):
    """Capture the native portrait layout or the default landscape view."""
    if len(pixels) != width * height * 4:
        raise ValueError("Invalid packed pixel length")
    rows = []
    out_w, out_h = (width, height) if portrait else (height, width)
    for y in range(out_h):
        row = bytearray([0])
        for x in range(out_w):
            at = (y * width + x if portrait else x * width + width - 1 - y) * 4
            b, g, r, a = pixels[at:at + 4]
            row.extend((r, g, b, a))
        rows.append(row)

    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", out_w, out_h, 8, 6, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(b"".join(rows))) + chunk(b"IEND", b""))


if __name__ == "__main__":
    lib = libc_handle()
    for plane in drm_planes(pathlib.Path(DRM_STATE).read_text()):
        if plane["crtc"] != "crtc-0" or plane["format"] != "AR24":
            continue
        for _ in range(8):
            candidates = drm_planes(pathlib.Path(DRM_STATE).read_text())
            current = next((v for v in candidates if v["plane_id"] == plane["plane_id"]
                            and v["crtc"] == "crtc-0" and v["format"] == "AR24"), None)
            if not current:
                break
            try:
                item = capture_scanout(lib, current)
            except FileNotFoundError:
                continue
            if item["still_selected"]:
                break
        else:
            continue
        if current and item["still_selected"]:
            data = zlib.decompress(base64.b64decode(item["pixels_zlib"]))
            if data.count(b"\x00") < len(data) * .995:
                print(plane["plane_id"], base64.b64encode(png_from_bgra(data, 400, 712, "--portrait" in sys.argv)).decode())
