"""Single-use, private rear GUI mount for AC204. No changes to the stock JSON."""

import ctypes
import hashlib
import json
import os
import re
import subprocess
import sys
import tempfile
import time
from contextlib import contextmanager
from pathlib import Path

ROOT = Path("/run/ac204-nas-ui")
CONFIG = Path("/etc/disp0_plugins_config.json")
GUI = Path("/usr/bin/dji_gui_on_disp0")
IMAGE = Path("/usr/lib/libgui_image_loader.so")
DROP = Path("/run/systemd/system/gui.service.d/80-nas-ui.conf")
RULE = f"[Service]\nBindReadOnlyPaths={ROOT}/plugins.json:{CONFIG}\n"
TIMER = "nas-ui-rollback"
SELF = Path(__file__).resolve()
BASE = Path("/data/ac204-nas")
STATE = ROOT / "attachment.json"
PANEL = "gui.service"
PYTHON = "/usr/bin/python3"
RUNNER = "/usr/bin/systemd-run"
BOOT_ID = Path("/proc/sys/kernel/random/boot_id")
FRAME = Path("/sys/class/drm/sde-crtc-0/retire_frame_event")
HASHES = {
    GUI: "30eb933b1c2315984e150885124d277c13c1cef3194ba6c08cb3d4d1f6656db1",
    IMAGE: "4774cc379c3cdbcc11242b7bde1b7490f3061c11c09ed79f05e2f0afd7c53c82",
    CONFIG: "b196b2bd7415a2c4a4970a9292aac7e3b5b01e7f822aad4098aceed2ba6a41cf",
}


def require(test, message):
    if not test:
        raise RuntimeError(message)


def ctl(*args):
    return subprocess.check_output(["systemctl", *args], timeout=6, text=True).strip()


def pid():
    return int(ctl("show", PANEL, "-p", "MainPID", "--value"))


def busy():
    for fd in Path("/proc").glob("[0-9]*/fd/*"):
        try:
            target = os.readlink(fd)
            if target.startswith("/mnt/media_rw/") and "/DCIM/" in target:
                return True
        except FileNotFoundError:
            continue
    return False


def check():
    require("ro.product.name=qcs8550_ac204" in Path("/build.prop").read_text().splitlines(), "model")
    for path, digest in HASHES.items():
        require(hashlib.sha256(path.read_bytes()).hexdigest() == digest, path.name)
    require(not ctl("show", "gui.service", "-p", "DropInPaths", "--value"), "other GUI override")
    require(not busy(), "media active")
    require(int(Path("/sys/class/power_supply/battery/capacity").read_text()) >= 40, "battery")
    require(pid() and Path(f"/proc/{pid()}/exe").resolve() == GUI, "rear service")


def config(raw, library):
    data = json.loads(raw)
    slots = [x for x in data["plugins_configs"] if x["creator_func_name"] == "gui_image_loader_create"]
    require(len(slots) == 1 and slots[0]["plugin"] == str(IMAGE), "loader mismatch")
    slots[0]["plugin"] = str(library)
    return json.dumps(data)


@contextmanager
def lock(path, wait=0):
    # This firmware has ctypes and libc but no Python fcntl module.
    fd = os.open(path, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW | os.O_CLOEXEC, 0o600)
    try:
        flock = ctypes.CDLL(None, use_errno=True).flock
        end = time.monotonic() + wait
        while flock(fd, 2 | 4):  # LOCK_EX | LOCK_NB
            if ctypes.get_errno() != 11 or time.monotonic() >= end:
                raise RuntimeError("another operation owns the lock")
            time.sleep(0.05)
        yield
    finally:
        os.close(fd)


def put(path, data, *, exclusive=False):
    """Atomic on tmpfs. Never overwrite a drop-in created by someone else."""
    fd, name = tempfile.mkstemp(dir=path.parent)
    try:
        with os.fdopen(fd, "w") as f:
            f.write(data)
        if exclusive:
            os.link(name, path)
        else:
            os.replace(name, path)
    finally:
        Path(name).unlink(missing_ok=True)


def prop(name):
    return ctl("show", PANEL, "-p", name, "--value")


def running_image(current):
    return Path(f"/proc/{current}/exe").resolve()


def loaded(variant=None):
    current = pid()
    if not current:
        return False
    maps = Path(f"/proc/{current}/maps").read_text()
    return any(str(ROOT / (v + ".so")) in maps for v in ([variant] if variant else ["menu", "trial"]))


def same_mount(current, expected):
    return os.path.samefile(Path("/proc") / str(current) / "root" / CONFIG.relative_to("/"), expected)


def backend_idle():
    import socket

    if (BASE / "transaction.json").exists() and ctl(
        "show", "ac204-nas.service", "-p", "ActiveState", "--value"
    ) in ("inactive", "failed"):
        return
    if not (ROOT / "backup.sock").exists():
        require(
            not (BASE / "current").exists() or (BASE / "transaction.json").exists(),
            "backend not available",
        )
        return
    with socket.socket(socket.AF_UNIX) as peer:
        peer.settimeout(2)
        peer.connect(str(ROOT / "backup.sock"))
        peer.sendall(b"status\n")
        status = peer.makefile("rb").readline(256).split()
    require(
        len(status) == 6
        and status[0] == b"v1"
        and status[1]
        not in (
            b"connecting",
            b"scan",
            b"upload",
            b"verify",
            b"recheck",
            b"restoring",
            b"stopping",
            b"pairing",
            b"countdown",
            b"validating",
            b"powerdown",
        ),
        "worker busy",
    )


def usb_profile(states, functions):
    # Stock AC204 exposes four vendor FunctionFS bulk endpoints alongside
    # root ADB. Reject MTP, storage, UVC and any unrecognized composite mode.
    if states == ["not attached"]:
        return True
    return states == ["configured"] and functions in (
        {"ffs.adb"},
        {"ffs.adb", "ffs.bulk", "ffs.bulk1", "ffs.bulk4", "ffs.bulk5"},
    )


def usb_states():
    return [p.read_text().strip() for p in Path("/sys/class/udc").glob("*/state")]


def usb_idle():
    states = usb_states()
    functions = {
        p.resolve().name
        for p in Path("/sys/kernel/config/usb_gadget").glob("*/configs/*/*")
        if p.is_symlink()
    }
    return states == usb_states() and usb_profile(states, functions)


def panel_idle():
    if not loaded():
        return True
    # When a plugin is mapped, missing status cannot rule out playback or
    # an open menu. A dead GUI is handled separately in restore().
    try:
        state = json.loads((ROOT / "status.json").read_text())
    except (ValueError, OSError):
        return False
    if not isinstance(state, dict) or state.get("pid") != pid():
        return False
    if any(state.get(k) != 0 for k in ("error", "panel_visible", "control_found", "menu_attached")):
        return False
    if state.get("attached") != 1 or state.get("root_ready") != 1:
        return False
    if "ui_protocol" not in state:
        # Only the pre-protocol plugin lacks preview and timestamp fields.
        return (
            not any(k in state for k in ("preview_idle", "monotonic_ms", "playback", "shutting_down"))
            and type(state.get("callback_ticks")) is int
            and state["callback_ticks"] > 0
        )
    stamp = state.get("monotonic_ms")
    return (
        type(state["ui_protocol"]) is int
        and state["ui_protocol"] == 1
        and type(stamp) is int
        and 0 <= int(time.monotonic() * 1000) - stamp < 15000
        and state.get("preview_idle") == 1
        and state.get("playback") == 0
        and state.get("shutting_down") == 0
    )


def safety_sample():
    backend_idle()
    require(panel_idle(), "close menus, playback or wait for preview")
    for name in ("dji_camera3", "dji_media"):
        require(ctl("is-active", name + ".service") == "active", "media service unavailable")
    require(usb_idle(), "USB mode not confirmed idle")
    require(
        40 <= int(Path("/sys/class/power_supply/battery/capacity").read_text()) <= 100, "low battery"
    )
    require(
        0 <= int(Path("/sys/class/power_supply/battery/temp").read_text()) < 430, "battery temperature"
    )
    state = json.loads(
        subprocess.check_output([PYTHON, "-I", "-B", str(SELF.parent / "camera_state.py")], timeout=5)
    )
    require(state.get("state") == [3, 0] and state.get("mode") == 1, "need idle video preview")
    require(not busy(), "media active")
    mounts = tuple(
        tuple(line.split()[:5])
        for line in Path("/proc/self/mountinfo").read_text().splitlines()
        if len(line.split()) > 4 and line.split()[4].startswith("/mnt/media_rw/")
    )
    require(any(v[4] == "/mnt/media_rw/emulated" for v in mounts), "storage unavailable")
    return mounts


def safe_window():
    mounts = safety_sample()
    time.sleep(3)
    require(safety_sample() == mounts, "camera storage changed")
    return mounts


def attempt_rule(token):
    return "# AC204 " + token + "\n" + RULE + "Restart=no\n"


def save_state(s):
    put(STATE, json.dumps(s, sort_keys=True))


def attempt(token=None):
    if not STATE.exists():
        return None
    state = json.loads(STATE.read_text())
    require(
        re.fullmatch("[0-9a-f]{16}", state["token"]) and state["boot"] == BOOT_ID.read_text().strip(),
        "invalid attachment state",
    )
    if token is not None and token != state["token"]:
        return None
    return state


def matching(token):
    state = attempt(token)
    require(state and state["phase"] == "armed", "attachment expired")
    return state


def detach(token=None):
    if os.path.lexists(DROP):
        require(
            not DROP.is_symlink() and DROP.read_text() == (attempt_rule(token) if token else RULE),
            "not our override",
        )
        DROP.unlink()
    # Also reload if interrupted between unlink and reload.
    ctl("daemon-reload")
    require(
        not prop("DropInPaths") and not prop("BindReadOnlyPaths") and prop("Restart") == "always",
        "original GUI policy not restored",
    )


def awake():
    return any(
        int(p.read_text()) > 0
        for p in Path("/sys/class/backlight").glob("panel*-backlight/actual_brightness")
    )


def verify_stock():
    current = pid()
    require(
        current > 1
        and prop("ActiveState") == "active"
        and running_image(current) == GUI
        and not loaded()
        and same_mount(current, CONFIG),
        "stock GUI not restored",
    )
    first = FRAME.read_text() if awake() else None
    time.sleep(1)
    require(pid() == current and prop("ActiveState") == "active", "stock GUI not stable")
    if first is not None and awake():
        require(FRAME.read_text() != first, "stock display unconfirmed")
    return current


def schedule(token, action, delay):
    name = f"ac204-{action}-{token}"
    if action == "defer":
        name += "-" + os.urandom(4).hex()
    subprocess.run(
        [
            RUNNER,
            "--collect",
            "--quiet",
            "--unit=" + name,
            "--on-active=" + str(delay) + "s",
            "--timer-property=AccuracySec=200ms",
            PYTHON,
            "-I",
            "-B",
            str(SELF),
            action,
            token,
        ],
        timeout=7,
        check=True,
    )
    require(ctl("is-active", name + ".timer") == "active", "rescue timer not armed")


def retire(token):
    # A stale timer is harmless: its token no longer matches any live attempt.
    for action in ("rescue", "expire", "defer"):
        subprocess.run(
            ["systemctl", "stop", f"ac204-{action}-{token}.timer"],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            timeout=6,
        )


def rollback():
    # Legacy/manual standalone path. Managed installs use restore() below.
    detach()
    if loaded() or not pid():
        if busy():
            print("Media active, GUI restart deferred")
            return False
        safe_window()
        ctl("restart" if pid() else "start", PANEL)
    verify_stock()
    return True


def restore(token):
    """Restore only this attempt. A stale timer must never unload a new menu."""
    with lock(ROOT / "mount.lock", wait=10):
        s = attempt(token)
        if s is None:
            return True
        s["phase"] = "return"
        save_state(s)
        detach(token)
    # A busy camera may still have the previous process running. Do not
    # hold the short lock through safety checks or when waiting for media.
    try:
        if pid() and loaded():
            mounts = safe_window()
        else:
            mounts = None
        with lock(ROOT / "mount.lock", wait=10):
            s = attempt(token)
            if s is None:
                return True
            require(s["phase"] == "return", "another attachment in progress")
            require(
                not prop("Job")
                and prop("ActiveState") not in ("activating", "deactivating", "reloading"),
                "GUI job pending",
            )
            current = pid()
            if current and loaded():
                require(not s.get("return_started"), "stock restart already requested")
                require(mounts is not None and safety_sample() == mounts, "media changed")
                require(s.get("loaded_pid") in (None, current), "GUI changed during recovery")
                require(not prop("DropInPaths") and prop("Restart") == "always", "GUI policy changed")
                s["return_started"] = True
                save_state(s)
                ctl("--no-block", "restart", PANEL)
                return False
            if not current:
                # Restoring Restart=always does not start an already dead unit.
                # A missing display must not depend on a plugin heartbeat.
                require(not s.get("stock_started"), "stock GUI failed to start")
                require(not prop("DropInPaths") and prop("Restart") == "always", "GUI policy changed")
                s["stock_started"] = True
                save_state(s)
                ctl("--no-block", "start", PANEL)
                return False
            verify_stock()
            if s.get("variant") == "trial":
                put(ROOT / "trial-stopped", token)
            STATE.unlink()
        retire(token)
        return True
    except (OSError, RuntimeError, ValueError, subprocess.SubprocessError):
        return False


def rescue(action, token):
    """Runs independently of the installer, even after its SSH transport dies."""
    if action == "rescue":
        with lock(ROOT / "mount.lock", wait=12):
            s = attempt(token)
            if not s:
                return
            if (
                s["phase"] == "checking"
                and not os.path.lexists(DROP)
                and prop("Restart") == "always"
                and pid() > 1
            ):
                return
            s["phase"] = "return"
            save_state(s)
            detach(token)
    if restore(token):
        return
    time.sleep(2)
    if not restore(token):
        state = attempt(token)
        if state and not state.get("stock_started") and not state.get("return_started"):
            schedule(token, "defer", 20)


def restore_now(token):
    if restore(token):
        return
    time.sleep(2)
    require(restore(token), "stock GUI recovery pending")


def stock():
    """Explicit removal of a kept menu uses the same generation and safety gates."""
    with lock(ROOT / "mount.lock"):
        require(not attempt(), "another GUI operation is in progress")
        current = pid()
        require(current and loaded() and not prop("DropInPaths"), "unexpected GUI state")
        s = new_attempt("menu")
        s.update(phase="return", loaded_pid=current)
        schedule(s["token"], "expire", 180)
        save_state(s)
    restore_now(s["token"])


def new_attempt(variant):
    return {
        "boot": BOOT_ID.read_text().strip(),
        "token": os.urandom(8).hex(),
        "phase": "armed",
        "variant": variant,
        "started": time.monotonic(),
    }


def start(variant, gate=lambda: None):
    require(variant in ("menu", "trial"), "unknown variant")
    check()
    require(
        not loaded() and prop("Restart") == "always" and not prop("BindReadOnlyPaths"),
        "already loaded or nonstandard policy",
    )
    lib = ROOT / (variant + ".so")
    require(
        lib.is_file()
        and not lib.is_symlink()
        and lib.stat().st_uid == os.geteuid()
        and not lib.stat().st_mode & 0o022,
        "unsafe library",
    )
    mounts = safe_window()
    original = pid()
    s = new_attempt(variant)
    token = s["token"]
    with lock(ROOT / "mount.lock"):
        require(not attempt() and not os.path.lexists(DROP), "another GUI operation is in progress")
        put(ROOT / "plugins.json", config(CONFIG.read_text(), lib))
        for name in ("command", "status.json"):
            (ROOT / name).unlink(missing_ok=True)
        DROP.parent.mkdir(exist_ok=True)
        # Even a SIGKILL after installing the override leaves two independent
        # chances to recover. Both are armed before changing systemd policy.
        schedule(token, "expire", 180)
        schedule(token, "rescue", 15)
        s["started"] = time.monotonic()
        save_state(s)
    try:
        with lock(ROOT / "mount.lock"):
            matching(token)
            put(DROP, attempt_rule(token), exclusive=True)
        ctl("daemon-reload")
        require(
            prop("Restart") == "no"
            and prop("DropInPaths") == str(DROP)
            and str(ROOT / "plugins.json") in prop("BindReadOnlyPaths"),
            "override not active",
        )
        require(safety_sample() == mounts and pid() == original, "camera state changed")
        gate()
        with lock(ROOT / "mount.lock"):
            matching(token)
            require(
                time.monotonic() - s["started"] < 10 and not busy() and not prop("Job"),
                "missed safe restart window",
            )
            ctl("--no-block", "restart", PANEL)
        end = time.monotonic() + 6
        while time.monotonic() < end:
            current = pid()
            if current and current != original:
                try:
                    if same_mount(current, ROOT / "plugins.json"):
                        break
                except FileNotFoundError:
                    pass
            time.sleep(0.10)
        else:
            raise RuntimeError("GUI start timeout")
        with lock(ROOT / "mount.lock", wait=10):
            matching(token)
            detach(token)
            s.update(phase="checking", loaded_pid=current)
            save_state(s)
        end = time.monotonic() + 10
        while time.monotonic() < end:
            if (ROOT / "status.json").is_file():
                a = json.loads((ROOT / "status.json").read_text())
                if a["root_ready"] and a["callback_ticks"] > 4 and a["pid"] == current == pid():
                    require(not a["error"] and a["attached"] and loaded(), "callback failed")
                    return token
            time.sleep(0.25)
        raise RuntimeError("no heartbeat")
    except Exception:
        restore_now(token)
        raise


def keep(token):
    with lock(ROOT / "mount.lock", wait=10):
        s = attempt(token)
        require(
            s and s["variant"] == "menu" and s["phase"] == "checking" and s["loaded_pid"] == pid(),
            "not a verified menu",
        )
        require(not prop("DropInPaths") and prop("Restart") == "always", "temporary rule remains")
        require(loaded("menu"), "not release")
        state = json.loads((ROOT / "status.json").read_text())
        require(state["pid"] == pid() and not state["error"] and state["root_ready"], "GUI unhealthy")
        STATE.unlink()
    retire(token)


def main(args):
    os.umask(0o077)
    require(
        os.geteuid() == 0
        and ROOT.is_dir()
        and not ROOT.is_symlink()
        and ROOT.stat().st_uid == 0
        and not ROOT.stat().st_mode & 0o077,
        "private root-owned directory required",
    )
    action = args[0]
    if action in ("rescue", "expire", "defer"):
        require(len(args) == 2 and re.fullmatch("[0-9a-f]{16}", args[1]), "invalid timer")
        rescue(action, args[1])
        return
    if action == "check":
        check()
        print("baseline OK")
        return
    require(not (BASE / "installer").exists(), "use the installed maintenance manager")
    with lock(ROOT / "standalone.lock"):
        if action in ("menu", "trial"):
            start(action)
        elif action == "rollback":
            s = attempt()
            if s:
                restore_now(s["token"])
            elif not rollback():
                sys.exit(2)
        elif action == "keep":
            keep(attempt()["token"])
        else:
            sys.exit("unknown action")


if __name__ == "__main__":
    main(sys.argv[1:])
