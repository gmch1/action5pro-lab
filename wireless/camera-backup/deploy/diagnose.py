"""Read-only checks for AC204. Also runs over SSH/USB stdin before staging.

Do not print arbitrary camera configuration, protocol replies, paths supplied by
a third party, or credentials. A running service and an installed link are
separate observations.
"""

import hashlib
import json
import os
import re
import socket
import stat
import struct
import subprocess
import sys
import time
from pathlib import Path

ROOT_UID = 0
BASE = Path("/data/ac204-nas")
RUN = Path("/run/ac204-nas-ui")
APP = BASE / "current"
MANAGER = BASE / "installer"
TXN = BASE / "transaction.json"
UNIT = Path("/etc/systemd/system/ac204-nas.service")
HOOK = Path("/etc/init.post_boot.sh")
GUI = Path("/usr/bin/dji_gui_on_disp0")
CONFIG = Path("/etc/disp0_plugins_config.json")
IMAGE = Path("/usr/lib/libgui_image_loader.so")
DROP = Path("/run/systemd/system/gui.service.d/80-nas-ui.conf")
UPGRADE_DROP = Path("/run/systemd/system/ac204-nas.service.d/91-ac204-upgrade.conf")
GUI_HASHES = {
    GUI: "30eb933b1c2315984e150885124d277c13c1cef3194ba6c08cb3d4d1f6656db1",
    IMAGE: "4774cc379c3cdbcc11242b7bde1b7490f3061c11c09ed79f05e2f0afd7c53c82",
    CONFIG: "b196b2bd7415a2c4a4970a9292aac7e3b5b01e7f822aad4098aceed2ba6a41cf",
}
AUX_HASHES = {
    Path(
        "/usr/lib/libdcam_camera_service_client.so"
    ): "98731a8252ee1d1e557af05e3369d33192b9c25142e97513c774f47c16bf27fa",
    Path(
        "/usr/lib/libdcam_camera_service_server.so"
    ): "da7713234f19353054fd9faede2fa9feb211a99564ba4352d796d538cf9c859f",
    Path(
        "/usr/lib/libsysmode_util.so"
    ): "6d2471ebf12cc6eb15a1f7243a7197c141537d9ec6cecf83e81702a01316209a",
    Path("/usr/bin/dji_network"): "a6134da5cfa564e6f712fb978fb907f2a2a99509e6abf724acdf4ea147d050aa",
    Path(
        "/system/etc/wms_feature.json"
    ): "fffae76ee3286658101f7e73bedbb2655460eabae6d3843fd85ab7b0666c32d4",
}
RUNTIME = ("camera_state.py", "power.py", "session.py", "menu.so", "network.py")
LEGACY = RUNTIME + ("camerad", "manage.py", "ac204-nas.service", "LICENSE.AlliotTech")
SUPPORT = ("manage.py", "diagnose.py", "panel_guard.py", "session.py", "camera_state.py")
FILES = LEGACY + ("diagnose.py", "panel_guard.py")
RELEASE = re.compile(r"release-[a-f0-9]{16}")
OLD_BLOCK = b"""
# >>> AC204 NAS managed boot >>>
(systemctl daemon-reload && systemctl --no-block start ac204-nas.service) || :
# <<< AC204 NAS managed boot <<<
"""
BLOCK = b"""
# >>> AC204 NAS managed boot >>>
(systemctl daemon-reload && systemd-run --no-block --collect --unit=ac204-nas-boot /usr/bin/python3 -I -B /data/ac204-nas/installer/manage.py boot) || :
# <<< AC204 NAS managed boot <<<
"""


def require(test, reason):
    if not test:
        raise RuntimeError(reason)


def command(*args, check=True, timeout=30):
    p = subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout)
    require(not check or p.returncode == 0, "command failed: " + Path(args[0]).name + " " + args[1])
    return p.stdout.strip()


def ctl(*args, **kw):
    return command("systemctl", *args, **kw)


def props(unit, *fields):
    data = ctl("show", unit, "--property=" + ",".join(fields), check=False, timeout=5)
    return dict(row.split("=", 1) for row in data.decode().splitlines() if "=" in row)


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(256 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def private_dir(path):
    st = path.lstat()
    require(
        stat.S_ISDIR(st.st_mode) and st.st_uid == ROOT_UID and not st.st_mode & 0o077,
        "unsafe private directory",
    )


def regular(path, limit=64 << 20):
    st = path.lstat()
    require(
        stat.S_ISREG(st.st_mode)
        and st.st_uid == ROOT_UID
        and not st.st_mode & 0o022
        and st.st_size <= limit,
        "unsafe file: " + path.name,
    )
    return st


def exists(p):
    return os.path.lexists(p)


def release_path(name):
    require(isinstance(name, str) and RELEASE.fullmatch(name), "invalid release id")
    return BASE / name


def current():
    if not exists(APP):
        return None
    require(APP.is_symlink(), "unmanaged current path")
    target = Path(os.readlink(APP))
    if not target.is_absolute():
        target = BASE / target
    require(target == release_path(target.name) and not target.is_symlink(), "foreign release link")
    return target


def manifest(path, *, staging=False):
    private_dir(path)
    data = path / "manifest.json"
    regular(data, 65536)
    raw = data.read_bytes()
    if not staging:
        require(path == release_path(path.name) and path.name == release_id(raw), "release id mismatch")
    m = json.loads(raw)
    require(
        isinstance(m, dict) and (set(m) == set(FILES) or not staging and set(m) == set(LEGACY)),
        "unexpected manifest entries",
    )
    require(
        set(f.name for f in path.iterdir()) == set(m) | {"manifest.json"}, "unexpected release files"
    )
    for name, wanted in m.items():
        file = path / name
        st = regular(file)
        require(
            st.st_size and st.st_nlink == 1 and isinstance(wanted, str) and digest(file) == wanted,
            "file mismatch: " + name,
        )
    return m


def release_id(raw):
    return "release-" + hashlib.sha256(raw).hexdigest()[:16]


def helper_id(m):
    raw = json.dumps({name: m[name] for name in SUPPORT}, sort_keys=True).encode()
    return "helper-" + hashlib.sha256(raw).hexdigest()[:16]


def helper_manifest(folder):
    private_dir(folder)
    require(
        folder.parent == BASE and set(p.name for p in folder.iterdir()) == set(SUPPORT),
        "unexpected recovery helper files",
    )
    m = {}
    for name in SUPPORT:
        regular(folder / name, 1 << 20)
        m[name] = digest(folder / name)
    require(folder.name == helper_id(m), "recovery helper mismatch")
    return m


def helper():
    require(MANAGER.is_symlink(), "missing independent recovery helper")
    folder = Path(os.readlink(MANAGER))
    require(
        folder.parent == BASE and re.fullmatch("helper-[a-f0-9]{16}", folder.name), "invalid helper link"
    )
    helper_manifest(folder)
    return folder


def boot_kind(data):
    for name, block in [("managed", BLOCK), ("legacy", OLD_BLOCK)]:
        if data.count(block) == 1 and b"AC204 NAS managed boot" not in data.replace(block, b""):
            return name
    return "conflict" if b"AC204 NAS managed boot" in data else "off"


def model():
    require(os.geteuid() == 0, "root access required")
    require(
        os.uname().machine == "aarch64"
        and "ro.product.name=qcs8550_ac204" in Path("/build.prop").read_text().splitlines(),
        "expected AC204 aarch64",
    )


def firmware():
    for file, expected in {**GUI_HASHES, **AUX_HASHES}.items():
        require(digest(file) == expected, "firmware mismatch: " + file.name)


def conflicts(*, allow_upgrade=False):
    """No writes. Never adopt a foreign init block, service or loader."""
    regular(HOOK, 1 << 20)
    code = HOOK.read_bytes()
    require(boot_kind(code) != "conflict", "modified boot block")
    require(
        b"action-control.service" not in code
        and not any(
            exists(Path("/etc/systemd/system") / n)
            for n in ("action-control.service", "action-control-network.service")
        )
        and not exists(Path("/blackbox/upgrade/action-control/.install-state.json")),
        "Action Control detected; shared GUI or boot configuration",
    )
    require(not exists(DROP), "pending GUI override")
    require(allow_upgrade or not exists(UPGRADE_DROP), "pending network stop override")
    g = props("gui.service", "DropInPaths", "LoadState", "FragmentPath", "BindReadOnlyPaths")
    require(
        g.get("LoadState") == "loaded"
        and not g.get("DropInPaths")
        and not g.get("BindReadOnlyPaths")
        and g.get("FragmentPath") == "/etc/systemd/system/gui.service",
        "unexpected GUI service",
    )
    unit = props(UNIT.name, "FragmentPath", "DropInPaths", "LoadState")
    require(
        unit.get("LoadState") in ("loaded", "not-found")
        and unit.get("FragmentPath", "") in ("", str(UNIT))
        and (
            not unit.get("DropInPaths") or allow_upgrade and unit.get("DropInPaths") == str(UPGRADE_DROP)
        ),
        "foreign service",
    )
    if exists(UNIT):
        regular(UNIT, 65536)


def process_id(pid):
    """Linux /proc/PID/stat field 22; comm may contain spaces and parentheses."""
    return (Path("/proc") / str(pid) / "stat").read_text().rsplit(")", 1)[1].split()[19]


def gui_pid():
    return int(props("gui.service", "MainPID").get("MainPID") or 0)


def mapped_library(maps, runtime=RUN):
    paths = set()
    for line in maps.splitlines():
        fields = line.split(None, 5)
        if len(fields) < 6 or not fields[5].startswith(str(runtime) + "/"):
            continue
        path = fields[5]
        if path.endswith(" (deleted)"):
            return "stale"
        if path == str(runtime / "trial.so"):
            return "trial"
        if path != str(runtime / "menu.so"):
            return "unknown"
        info = (runtime / "menu.so").stat()
        dev = tuple(int(v, 16) for v in fields[3].split(":"))
        if dev != (os.major(info.st_dev), os.minor(info.st_dev)) or int(fields[4]) != info.st_ino:
            return "stale"
        paths.add(path)
    return "menu" if paths else "stock"


def gui_identity():
    pid = gui_pid()
    if not pid:
        return 0, "", "absent"
    root = Path("/proc") / str(pid)
    born = process_id(pid)
    require((root / "exe").resolve() == GUI, "unexpected GUI process")
    kind = mapped_library((root / "maps").read_text(), RUN)
    if kind in ("menu", "stock"):
        config = root / "root" / CONFIG.relative_to("/")
        expected = RUN / "plugins.json" if kind == "menu" else CONFIG
        if not os.path.samefile(config, expected):
            kind = "unknown"
    require(process_id(pid) == born, "GUI process changed")
    return pid, born, kind


def frame(pid):
    path = RUN / "status.json"
    regular(path, 8192)
    data = json.loads(path.read_text())
    require(
        isinstance(data, dict)
        and data.get("pid") == pid
        and data.get("attached") == 1
        and data.get("root_ready") == 1
        and data.get("error") == 0,
        "invalid GUI status",
    )
    if "ui_protocol" not in data:
        require(
            "monotonic_ms" not in data
            and "preview_idle" not in data
            and type(data.get("callback_ticks")) is int
            and data["callback_ticks"] > 0,
            "invalid legacy heartbeat",
        )
        return data["callback_ticks"]
    require(
        type(data["ui_protocol"]) is int and data["ui_protocol"] == 1,
        "unsupported GUI protocol",
    )
    require(
        all(type(data.get(k)) is int for k in ("monotonic_ms", "completed_ticks", "scan_ticks"))
        and 0 <= int(time.monotonic() * 1000) - data["monotonic_ms"] < 15000
        and data["completed_ticks"] > 0
        and data["scan_ticks"] >= 0,
        "stale or invalid panel heartbeat",
    )
    return data["scan_ticks"]


def confirm_panel(expected, timeout=8):
    pid, born, kind = gui_identity()
    require(kind == "menu" and digest(RUN / "menu.so") == expected, "menu version mismatch")
    ticks = frame(pid)
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        time.sleep(0.25)
        if frame(pid) > ticks:
            require(gui_identity() == (pid, born, kind), "GUI process changed")
            return
    raise RuntimeError("menu heartbeat not confirmed")


def backend(cmd, expected_pid=None):
    with socket.socket(socket.AF_UNIX) as peer:
        peer.settimeout(2)
        peer.connect(str(RUN / "backup.sock"))
        peer_pid, uid, _ = struct.unpack(
            "3i", peer.getsockopt(socket.SOL_SOCKET, socket.SO_PEERCRED, 12)
        )
        require(uid == 0 and (not expected_pid or peer_pid == expected_pid), "unexpected socket owner")
        peer.sendall(cmd.encode() + b"\n")
        raw = peer.makefile("rb").readline(4096)
        require(raw.endswith(b"\n"), "incomplete worker response")
        return raw.strip()


def worker(release, legacy=False):
    unit = props(UNIT.name, "MainPID", "ActiveState", "FragmentPath")
    pid = int(unit.get("MainPID") or 0)
    require(
        unit.get("ActiveState") == "active" and pid > 1 and unit.get("FragmentPath") == str(UNIT),
        "backend inactive",
    )
    executable = Path("/proc") / str(pid) / "exe"
    require(os.path.samefile(executable, release / "camerad"), "backend executable mismatch")
    if legacy:
        fields = backend("status", pid).split()
        require(
            len(fields) == 6 and fields[0] == b"v1" and fields[5] == b"false", "legacy status failed"
        )
        return {"protocol": 0, "phase": fields[1].decode(), "pid": pid, "release": release.name}
    info = json.loads(backend("health", pid))
    require(
        isinstance(info, dict)
        and info.get("protocol") == 1
        and info.get("release") == release.name
        and info.get("pid") == pid
        and info.get("service") is True,
        "backend version mismatch",
    )
    return info


def check_release(release, m):
    require(UNIT.read_bytes() == (release / UNIT.name).read_bytes(), "service file mismatch")
    for name in RUNTIME:
        regular(RUN / name)
        require(digest(RUN / name) == m[name], "runtime mismatch: " + name)
    return worker(release, legacy="diagnose.py" not in m)


def inspect(expected="", want_boot="any", expected_plugin="", heartbeat=True):
    """All fields are explicitly allowlisted so a report can be shared."""
    out = {"schema": 1, "installed": None, "requested": expected or None, "issues": []}

    def probe(key, read):
        try:
            out[key] = read()
        except (
            OSError,
            ValueError,
            IndexError,
            KeyError,
            TypeError,
            RuntimeError,
            subprocess.SubprocessError,
        ) as e:
            out[key] = "unknown"
            out["issues"].append(
                key + ": " + (str(e) if isinstance(e, RuntimeError) else type(e).__name__)
            )

    model()
    probe("firmware", lambda: firmware() or "match")
    probe("ownership", lambda: conflicts() or "clean")
    probe("boot", lambda: boot_kind(HOOK.read_bytes()))
    if want_boot != "any" and ((out["boot"] in ("managed", "legacy")) != (want_boot == "on")):
        out["issues"].append("boot policy mismatch")
    if exists(BASE):
        probe("store", lambda: private_dir(BASE) or "private")
    if exists(TXN):
        out["issues"].append("unfinished transaction")

        def phase():
            regular(TXN, 65536)
            name = json.loads(TXN.read_text())["phase"]
            require(
                name
                in ("prepared", "quiesced", "switched", "probing", "committed", "uninstall", "fallback"),
                "unknown phase",
            )
            return name

        probe("transaction", phase)
    if exists(RUN / "attachment.json"):
        out["issues"].append("pending GUI operation")
    if exists(RUN / "trial-stopped"):
        out["issues"].append("trial recovery pending: use --repair")
    if exists(RUN):
        probe("runtime", lambda: private_dir(RUN) or "private")
    out["disabled"] = exists(BASE / "disable-ui")
    probe("panel", lambda: gui_identity()[2])
    probe("timer", lambda: ctl("is-active", "nas-ui-rollback.timer", check=False).decode())
    if out["timer"] in ("active", "activating"):
        out["issues"].append("legacy rollback pending")
    if out.get("store") == "unknown":
        return out
    probe("installed", lambda: current().name if exists(APP) else None)
    if expected and out["installed"] != expected:
        out["issues"].append("release mismatch")
    if not out["installed"]:
        if exists(UNIT) or out["boot"] != "off" or out.get("panel") != "stock":
            out["issues"].append("unowned installation residue")
        return out
    if out["installed"] == "unknown":
        return out
    release = release_path(out["installed"])
    try:
        m = manifest(release)
        out["disk"] = "match"
    except (OSError, ValueError, RuntimeError) as e:
        out["disk"] = "invalid"
        out["issues"].append("disk: " + (str(e) if isinstance(e, RuntimeError) else type(e).__name__))
        return out
    if "diagnose.py" in m:
        probe("helper", lambda: helper().name)
        if out["helper"] not in ("unknown", helper_id(m)) and not exists(TXN):
            out["issues"].append("recovery helper version mismatch")
        if exists(BASE / "panel-isolation.json"):

            def breaker():
                path = BASE / "panel-isolation.json"
                regular(path, 4096)
                b = json.loads(path.read_text())
                require(isinstance(b, dict) and type(b.get("boots")) is int, "invalid quarantine record")
                return b.get("release") == release.name and b["boots"] >= 2

            probe("quarantined", breaker)
            if out["quarantined"] is True:
                out["disabled"] = True

        def guard():
            service = props("ac204-panel-guard.service", "MainPID", "ActiveState")
            require(service.get("ActiveState") == "active", "guard inactive")
            path = RUN / "guard.json"
            regular(path, 4096)
            g = json.loads(path.read_text())
            require(0 <= time.monotonic() - g["monotonic"] < 45, "stale guard observation")
            require(
                g.get("release") == release.name and str(g.get("guard_pid")) == service["MainPID"],
                "wrong guard generation",
            )
            return {k: g[k] for k in ("state", "attempts", "failures")}

        probe("guard", guard)
    probe("worker", lambda: check_release(release, m))
    info = out["worker"]
    if isinstance(info, dict):
        if info.get("phase") in ("save_failed", "restore_failed") or info.get("fault"):
            out["issues"].append("backend recovery required")
        if info.get("pending"):
            out["issues"].append("worker in probe mode")
        out["worker"] = {
            k: info[k] for k in ("protocol", "pid", "release", "phase", "busy", "pending") if k in info
        }
    if out["panel"] != ("stock" if out["disabled"] else "menu"):
        out["issues"].append("unexpected panel state")
    if out.get("quarantined") is True:
        out["issues"].append("menu quarantined")
    if out["panel"] == "menu" and heartbeat:
        probe("heartbeat", lambda: confirm_panel(m["menu.so"]) or "advancing")
        if expected_plugin:

            def protocol():
                data = json.loads((RUN / "status.json").read_text())
                return data.get("ui_protocol") == 1 and expected_plugin == m["menu.so"]

            probe("compatible_menu", protocol)
    if exists(TXN) and "transaction" not in out:
        out["issues"].append("deployment started during check")
    return out


if __name__ == "__main__":
    try:
        report = inspect(*sys.argv[1:])
    except Exception as exc:
        report = {"issues": [str(exc) if isinstance(exc, RuntimeError) else type(exc).__name__]}
    print(json.dumps(report, sort_keys=True))
    sys.exit(1 if report["issues"] else 0)
