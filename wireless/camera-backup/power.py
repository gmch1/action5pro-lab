"""AC204 SysMode lease. One child per task, stdin EOF ends the lease."""
import ctypes as c
import hashlib
from pathlib import Path
import select
import sys
import time

LIB = Path('/usr/lib/libsysmode_util.so')
NAME = b'ac204_video_backup'


def serve(lib, stream, report, wait=select.select, *, idle, clock=time.monotonic):
    handle = c.c_void_p()
    level = c.c_int(-1)

    def call(name, *args):
        if getattr(lib, 'sysmode_' + name)(*args):
            raise RuntimeError(name)

    if not idle():
        report('BUSY')
        return
    call('create_lpc_client_handle', c.byref(handle), 0xff)
    if not handle:
        raise RuntimeError('null handle')
    try:
        call('get_system_power_level', handle, c.byref(level))
        if level.value != 0:
            raise RuntimeError('not S0')
        call('acquire_wakelock', handle, 2, 15000, NAME)
        try:
            last = clock()
            if not idle():
                report('BUSY')
                return
            report('READY')
            while True:
                stopping = wait([stream], [], [], .15)[0]
                if not idle():
                    report('BUSY')
                    return
                if stopping:
                    return
                now = clock()
                if now - last >= 14:
                    raise RuntimeError('lease expired')
                if now - last >= 5:
                    call('acquire_wakelock', handle, 2, 15000, NAME)
                    last = now
                report('IDLE')
        finally:
            call('release_wakelock', handle, 2, NAME)
    finally:
        lib.sysmode_destroy_lpc_client_handle(handle)


if __name__ == '__main__':
    if hashlib.sha256(LIB.read_bytes()).hexdigest() != '6d2471ebf12cc6eb15a1f7243a7197c141537d9ec6cecf83e81702a01316209a':
        raise SystemExit('unexpected SysMode library')
    lib = c.CDLL(str(LIB))
    lib.sysmode_create_lpc_client_handle.argtypes = [c.POINTER(c.c_void_p), c.c_uint]
    lib.sysmode_get_system_power_level.argtypes = [c.c_void_p, c.POINTER(c.c_int)]
    lib.sysmode_acquire_wakelock.argtypes = [c.c_void_p, c.c_uint, c.c_uint, c.c_char_p]
    lib.sysmode_release_wakelock.argtypes = [c.c_void_p, c.c_uint, c.c_char_p]
    lib.sysmode_destroy_lpc_client_handle.argtypes = [c.c_void_p]
    lib.sysmode_destroy_lpc_client_handle.restype = None
    folder = Path(__file__).resolve().parent
    if folder.stat().st_uid or folder.stat().st_mode & 0o077:
        raise SystemExit('untrusted runtime directory')
    sys.path.insert(0, str(folder))
    import camera_state
    with camera_state.camera() as pair:
        serve(lib, sys.stdin, lambda s: print(s, flush=True),
              idle=lambda: camera_state.state(*pair) == (3, 0))
