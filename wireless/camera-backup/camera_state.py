"""AC204 status reader and explicitly requested timed clip. ABI cross-checked against AlliotTech/action-control
native_camera_reader.py (MIT, see ../camera-gui/LICENSE.AlliotTech)."""
import ctypes as C
import os
import select
import sys
import time
import hashlib
import json
from contextlib import contextmanager
from pathlib import Path

CLIENT = '/usr/lib/libdcam_camera_service_client.so'
LIBRARIES = {
    CLIENT: '98731a8252ee1d1e557af05e3369d33192b9c25142e97513c774f47c16bf27fa',
    '/usr/lib/libdcam_camera_service_server.so': 'da7713234f19353054fd9faede2fa9feb211a99564ba4352d796d538cf9c859f',
}


def checked(fn, *args):
    result = fn(*args)
    if result:
        raise RuntimeError(f'{fn.__name__}: {result}')


def getter(fn, handle):
    value = C.c_int(-1)
    checked(fn, handle, C.byref(value))
    return value.value


def bind():
    if C.sizeof(C.c_void_p) != 8 or 'ro.product.name=qcs8550_ac204' not in Path('/build.prop').read_text().splitlines():
        raise RuntimeError('wrong device')
    for name, expected in LIBRARIES.items():
        if hashlib.sha256(Path(name).read_bytes()).hexdigest() != expected:
            raise RuntimeError('camera ABI changed')
    lib = C.CDLL(CLIENT)
    handle = C.c_void_p
    out = C.POINTER(C.c_int)
    for name, args in {
        'camera_manager_create': [handle, C.POINTER(handle)],
        'camera_manager_destroy': [handle],
        'camera_manager_get_camera_amount': [handle, out],
        'camera_manager_connect_camera': [handle, C.c_int, C.POINTER(handle)],
        'camera_get_record_state': [handle, out],
        'camera_get_capture_state': [handle, out],
        'camera_get_mode_profile': [handle, out],
    }.items():
        fn = getattr(lib, name)
        fn.argtypes, fn.restype = args, C.c_int
    return lib


@contextmanager
def camera():
    lib = bind()
    manager, device = C.c_void_p(), C.c_void_p()
    params = (C.c_void_p * 2)()  # null callback and user data
    checked(lib.camera_manager_create, C.byref(params), C.byref(manager))
    if not manager:
        raise RuntimeError('missing camera manager')
    try:
        if getter(lib.camera_manager_get_camera_amount, manager) != 1:
            raise RuntimeError('unexpected device count')
        checked(lib.camera_manager_connect_camera, manager, 0, C.byref(device))
        if not device:
            raise RuntimeError('missing camera handle')
        yield lib, device
    finally:
        checked(lib.camera_manager_destroy, manager)


def state(lib, device):
    return (getter(lib.camera_get_record_state, device),
            getter(lib.camera_get_capture_state, device))


def safe_to_record():
    media = Path('/mnt/media_rw/emulated')
    mounts = [parts[4] for line in Path('/proc/self/mountinfo').read_text().splitlines()
              if len(parts := line.split()) > 4 and parts[4].startswith('/mnt/media_rw/')]
    if mounts != [str(media)]:
        return False
    temp = int(Path('/sys/class/power_supply/battery/temp').read_text())
    role = Path('/sys/class/typec/port0/power_role').read_text().strip()
    if not media.is_mount() or not (media / 'DCIM').is_dir() or not 0 <= temp < 430:
        return False
    stats = os.statvfs(media)
    return ('[sink]' in role or role == 'sink') and stats.f_bavail * stats.f_frsize >= 2**30


def timed_clip(pair, seconds, ready=safe_to_record, clock=time.monotonic, report=lambda: None,
               stopped=lambda delay: bool(select.select([sys.stdin], [], [], delay)[0])):
    lib, dev = pair
    if seconds not in (5, 10, 15) or not ready() or stopped(0):
        raise RuntimeError('camera unavailable')
    if getter(lib.camera_get_mode_profile, dev) != 1 or state(*pair) != (3, 0):
        raise RuntimeError('not idle in video mode')
    checked(lib.camera_start_recording, dev)
    # Never stop an existing clip. End ownership as soon as the camera
    # transitions out of recording (including use of the physical shutter).
    try:
        deadline = clock() + 4
        while state(*pair)[0] != 1:
            if clock() >= deadline:
                raise RuntimeError('start not confirmed')
            time.sleep(.1)
        end = clock() + seconds
        report()
        while clock() < end:
            if state(*pair)[0] != 1:
                return
            if stopped(.15) or not ready():
                break
    except Exception:
        if state(*pair)[0] == 1:
            checked(lib.camera_stop_recording, dev)
        raise
    if state(*pair)[0] == 1:
        checked(lib.camera_stop_recording, dev)
    deadline = clock() + 4
    while state(*pair)[0] != 3:
        if clock() >= deadline:
            raise RuntimeError('stop not confirmed')
        time.sleep(.1)


if __name__ == '__main__':
    with camera() as pair:
        lib, device = pair
        if len(sys.argv) == 3 and sys.argv[1] == 'clip':
            for fn in (lib.camera_start_recording, lib.camera_stop_recording):
                fn.argtypes, fn.restype = [C.c_void_p], C.c_int
            timed_clip(pair, int(sys.argv[2]), report=lambda: print("RECORDING", flush=True))
        report = dict(state=state(*pair), mode=getter(lib.camera_get_mode_profile, device))
    print(json.dumps(report))
