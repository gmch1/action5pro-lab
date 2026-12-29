"""AC204 release/transaction coordinator. Runs locally on the camera.

The installer symlink points to a verified copy of the recovery code outside
current. It can restore the last confirmed release without importing candidate
code. Only the deploy job owns deploy.lock; service start hooks never take it.
"""

import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

SELF = Path(__file__).resolve().parent
if __package__:
    from . import diagnose as d
    from . import panel_guard as panel
else:
    if os.geteuid() or SELF.stat().st_uid or SELF.stat().st_mode & 0o077:
        raise SystemExit("untrusted installer directory")
    sys.path.insert(0, str(SELF))
    import diagnose as d
    import panel_guard as panel

FILES, BLOCK = d.FILES, d.BLOCK
require, run, ctl = d.require, d.command, d.ctl
gui = panel.gui
PY = "/usr/bin/python3"
SCRIPT = "/data/ac204-nas/installer/manage.py"
STOP_RULE = b"[Service]\nExecStopPost=\n"
PHASES = ("prepared", "quiesced", "switched", "probing", "committed", "uninstall", "fallback")


def sync_dir(path):
    fd = os.open(path, os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def atomic(path, content, mode=0o600):
    fd, name = tempfile.mkstemp(dir=path.parent)
    try:
        with os.fdopen(fd, "wb") as f:
            os.fchmod(fd, mode)
            f.write(content)
            f.flush()
            os.fsync(f)
        os.replace(name, path)
        sync_dir(path.parent)
    finally:
        Path(name).unlink(missing_ok=True)


def unlink(path):
    if d.exists(path):
        path.unlink()
        sync_dir(path.parent)


def link(target, path):
    tmp = path.parent / (".link-" + os.urandom(8).hex())
    tmp.symlink_to(target)
    try:
        os.replace(tmp, path)
        sync_dir(path.parent)
    finally:
        tmp.unlink(missing_ok=True)


def boot(data, enable, block=BLOCK):
    kind = d.boot_kind(data)
    require(kind != "conflict", "foreign boot edits")
    current = {"managed": BLOCK, "legacy": d.OLD_BLOCK}.get(kind)
    plain = data.replace(current, b"") if current else data
    if not enable:
        return plain
    # Never append an unreachable block beyond an unconditional shell exit.
    exits = list(re.finditer(rb"(?m)^[ \t]*(?:exec|return|exit)\b[^\n]*", plain))
    if exits:
        last = exits[-1]
        require(
            len(exits) == 1 and last.group().strip() == b"exit 0" and not plain[last.end() :].strip(),
            "nonstandard boot script",
        )
        return plain[: last.start()] + block + plain[last.start() :]
    return plain + block


def set_boot(kind):
    d.regular(d.HOOK, 1 << 20)
    before = d.HOOK.read_bytes()
    after = boot(before, kind != "off", d.OLD_BLOCK if kind == "legacy" else BLOCK)
    if after == before:
        return
    for code in (before, after):
        subprocess.run(["sh", "-n"], input=code, check=True, timeout=5)
    require(d.HOOK.read_bytes() == before, "boot script changed")
    atomic(d.HOOK, after, d.HOOK.stat().st_mode & 0o777)
    require(d.HOOK.read_bytes() == after, "boot hook write failed")


def ensure_runtime():
    d.RUN.mkdir(mode=0o700, exist_ok=True)
    d.private_dir(d.RUN)


def stage():
    """ExecStartPre. Do not replace the inode of a running compatible menu."""
    release = d.current()
    require(release == SELF, "worker release changed")
    m = d.manifest(release)
    d.firmware()
    d.conflicts()
    ensure_runtime()
    if d.exists(d.TXN):
        tx = read_tx()
        require(
            tx["action"] == "install" and release.name in (tx["before"], tx["after"]),
            "unexpected transaction during startup",
        )
    for name in d.RUNTIME:
        path = d.RUN / name
        mode = 0o700 if name == "menu.so" else 0o600
        if d.exists(path):
            info = d.regular(path)
            if info.st_mode & 0o777 == mode and d.digest(path) == m[name]:
                continue
            if name == "menu.so":
                require(d.gui_identity()[2] == "stock", "active plugin file cannot be replaced")
        atomic(path, (release / name).read_bytes(), mode)
    (d.RUN / "pair").unlink(missing_ok=True)


def publish(source, m):
    target = d.release_path(d.release_id((source / "manifest.json").read_bytes()))
    if source == target:
        return target
    require(
        source.parent == d.BASE and re.fullmatch(r"stage\.[a-zA-Z0-9_-]{6,40}", source.name),
        "unexpected stage path",
    )
    if d.exists(target):
        require(d.manifest(target) == m, "conflicting release")
        shutil.rmtree(source)
    else:
        for name in (*m, "manifest.json"):
            path = source / name
            with path.open("rb") as f:
                os.fchmod(f.fileno(), 0o700 if name in ("menu.so", "camerad") else 0o600)
                os.fsync(f)
        sync_dir(source)
        os.rename(source, target)
    sync_dir(d.BASE)
    require(d.manifest(target) == m, "release changed")
    return target


def prepare_helper(release, m, *, activate=True):
    """Keep recovery independent of the candidate, even on first migration."""
    target = d.BASE / d.helper_id(m)
    if not d.exists(target):
        tmp = Path(tempfile.mkdtemp(dir=d.BASE, prefix=".helper-"))
        try:
            for name in d.SUPPORT:
                atomic(tmp / name, (release / name).read_bytes())
            sync_dir(tmp)
            os.rename(tmp, target)
            sync_dir(d.BASE)
        finally:
            if tmp.exists():
                shutil.rmtree(tmp)
    d.helper_manifest(target)
    if activate and (not d.exists(d.MANAGER) or d.helper() != target):
        link(target, d.MANAGER)
    return target


def active_gui():
    return d.gui_identity()[2] != "stock"


def retire_guard():
    # Legacy, unnumbered trial timer. Never retire a live or foreign overlay.
    timer = "nas-ui-rollback.timer"
    if ctl("is-active", timer, check=False) not in (b"active", b"activating"):
        return
    require(not active_gui(), "GUI still loaded")
    command = ctl("show", "nas-ui-rollback.service", "-p", "ExecStart", "--value")
    require(
        b"argv[]=/usr/bin/python3 -I -B /run/ac204-nas-ui/session.py rollback ;" in command,
        "unrecognized rollback timer",
    )
    ctl("stop", timer)


def guarded_stop(name, expected):
    props = d.props(name, "LoadState", "ActiveState", "ExecStart", "MainPID", "FragmentPath")
    if props.get("ActiveState") in ("active", "activating", "reloading", "deactivating"):
        require(expected in props.get("ExecStart", ""), "unknown service: " + name)
        ctl("stop", name)


def stop_monitor():
    guarded_stop(panel.GUARD, SCRIPT + " guard ")


def launch_monitor(release, startup=False):
    if not (release / "panel_guard.py").is_file():
        return
    mode = "startup" if startup else "observe"
    stop_monitor()
    panel.REPORT.unlink(missing_ok=True)
    run(
        "/usr/bin/systemd-run",
        "--quiet",
        "--collect",
        "--unit=" + panel.GUARD,
        "--property=UMask=0077",
        "--property=Restart=on-failure",
        "--property=RestartSec=10s",
        "--property=LimitCORE=0",
        PY,
        "-I",
        "-B",
        SCRIPT,
        "guard",
        mode,
        release.name,
    )
    end = time.monotonic() + 8
    while time.monotonic() < end:
        if panel.REPORT.exists():
            data = json.loads(panel.REPORT.read_text())
            if data.get("release") == release.name:
                return
        time.sleep(0.2)
    raise RuntimeError("monitor not ready")


def stop_legacy_timer():
    if ctl("is-active", "ac204-nas-panel.timer", check=False) in (b"active", b"activating"):
        props = d.props("ac204-nas-panel.service", "ExecStart")
        require(
            "/data/ac204-nas/current/manage.py panel" in props.get("ExecStart", ""),
            "unknown panel timer",
        )
        ctl("stop", "ac204-nas-panel.timer")
    guarded_stop("ac204-nas-panel.service", "/data/ac204-nas/current/manage.py panel")


def stop_worker(keep_manual):
    # Only the old worker needs a temporary override during migration.
    # Current network.py checks the boot-bound transaction itself.
    if not keep_manual:
        ctl("stop", d.UNIT.name, timeout=100)
        return
    drop = Path("/run/systemd/system") / (d.UNIT.name + ".d") / "91-ac204-upgrade.conf"
    drop.parent.mkdir(exist_ok=True)
    with drop.open("xb") as f:
        f.write(STOP_RULE)
    try:
        ctl("daemon-reload")
        require(not ctl("show", d.UNIT.name, "-p", "ExecStopPost", "--value"), "unexpected stop hook")
        ctl("stop", d.UNIT.name, timeout=100)
    finally:
        require(not drop.is_symlink() and drop.read_bytes() == STOP_RULE, "foreign network override")
        drop.unlink()
        ctl("daemon-reload")


def quiesce_worker(tx):
    if not d.exists(d.UNIT):
        return
    verify_unit(tx)
    legacy = b"network.py recover" in d.UNIT.read_bytes()
    stop_worker(legacy and tx["keep_manual"] and (d.RUN / "network/manual").is_file())
    require(
        ctl("is-active", d.UNIT.name, check=False) not in (b"active", b"activating", b"deactivating"),
        "worker still active",
    )


def start_worker(release, m):
    ctl("daemon-reload")
    ctl("start", d.UNIT.name)
    end = time.monotonic() + 12
    while time.monotonic() < end:
        try:
            info = d.check_release(release, m)
            if "diagnose.py" not in m or not info["pending"] or d.exists(d.TXN):
                require(
                    not info.get("fault") and info["phase"] not in ("save_failed", "restore_failed"),
                    "worker recovery required",
                )
                return info
        except (OSError, ValueError, RuntimeError):
            pass
        time.sleep(0.3)
    raise RuntimeError("worker identity or health not confirmed")


def preflight():
    d.firmware()
    d.conflicts()
    require(not gui.attempt(), "unfinished GUI recovery")
    require(not d.exists(panel.TRIAL_STOP), "trial stopped: repair explicitly")
    require(
        not d.exists(d.RUN / "network") or (d.RUN / "network/manual").is_file(),
        "network transition or recovery pending",
    )
    require(
        ctl("is-active", "ac204-videos.service", check=False) not in (b"active", b"activating"),
        "temporary worker active",
    )
    require(
        ctl("is-active", "nas-ui-rollback.timer", check=False) not in (b"active", b"activating"),
        "trial rollback timer active",
    )
    current = d.current()
    if current:
        m = d.manifest(current)
        require(d.UNIT.read_bytes() == (current / d.UNIT.name).read_bytes(), "modified system unit")
        info = d.check_release(current, m)
        require(not info.get("fault") and not info.get("pending"), "worker requires recovery")
    else:
        require(
            not d.exists(d.UNIT)
            and d.boot_kind(d.HOOK.read_bytes()) == "off"
            and not d.exists(d.RUN / "backup.sock"),
            "unowned installation",
        )
        m, info = None, None
    require(d.gui_identity()[2] in ("stock", "menu"), "unexpected GUI mapping")
    return current, m, info


def compatible(old, new, info, manifest):
    # The wire version and exact menu build must agree with a live, responsive
    # instance. A matching filename alone must never authorize a hot update.
    return bool(
        old
        and new
        and info
        and info.get("protocol") == 1
        and "diagnose.py" in new
        and old["menu.so"] == new["menu.so"]
        and manifest.get("ui_protocol") == 1
        and not manifest.get("error")
    )


def plan(before, old, after, new, info):
    kind = d.gui_identity()[2]
    if panel.disabled(after):
        require(kind == "stock", "disable must drain the current menu first")
        return "unchanged" if before == after else "backend"
    if kind == "menu":
        require(before and d.digest(d.RUN / "menu.so") == old["menu.so"], "foreign GUI mapping")
        d.confirm_panel(old["menu.so"])
        if before == after:
            return "unchanged"
        state = json.loads((d.RUN / "status.json").read_text())
        if compatible(old, new, info, state):
            return "backend"
    return "full"


def read_previous():
    path = d.BASE / "previous"
    if not d.exists(path):
        return None
    d.regular(path, 64)
    name = path.read_text().strip()
    return d.release_path(name).name


def set_previous(name):
    if name:
        atomic(d.BASE / "previous", d.release_path(name).name.encode())
    else:
        unlink(d.BASE / "previous")


def arm_recovery(tx, helper):
    # Fired by PID 1 even if the SSH client and the deployment job both die.
    # The helper is already published independently of current.
    name = "ac204-reconcile-" + tx["id"]
    run(
        "/usr/bin/systemd-run",
        "--quiet",
        "--collect",
        "--unit=" + name,
        "--on-active=120s",
        "--timer-property=AccuracySec=1s",
        "--property=UMask=0077",
        PY,
        "-I",
        "-B",
        str(helper / "manage.py"),
        "reconcile",
        tx["id"],
    )
    require(ctl("is-active", name + ".timer") == b"active", "transaction rescue unavailable")


def begin_transaction(tx, phase, helper=None):
    """Reserve rescue before stopping anything. Don't publish an untested
    helper over an existing one just because the transfer completed."""
    helper = helper or d.helper()
    d.helper_manifest(helper)
    first = not d.exists(d.MANAGER)
    if not first:
        d.helper()
    try:
        arm_recovery(tx, helper)
        # First-time installations need an independent way to read the journal.
        if first:
            link(helper, d.MANAGER)
        journal(tx, phase)
    except Exception:
        # The rename may have succeeded before a failed directory fsync.
        # If so, leave the timer and entry point for recovery.
        if not d.exists(d.TXN):
            ctl("stop", "ac204-reconcile-" + tx["id"] + ".timer", check=False)
            if first and d.MANAGER.is_symlink() and os.readlink(d.MANAGER) == str(helper):
                unlink(d.MANAGER)
        raise


def clear_transaction(tx):
    require(read_tx()["id"] == tx["id"], "transaction changed")
    unlink(d.TXN)
    # An already queued callback will re-check the id while holding the lock.
    if tx["boot_id"] == gui.BOOT_ID.read_text().strip():
        ctl("stop", "ac204-reconcile-" + tx["id"] + ".timer", check=False)


def reconcile(token):
    require(re.fullmatch("[a-f0-9]{16}", token), "invalid rescue token")
    with gui.lock(d.BASE / "deploy.lock", wait=120):
        if not d.exists(d.TXN):
            return
        tx = read_tx()
        if tx["id"] != token or tx["boot_id"] != gui.BOOT_ID.read_text().strip():
            return
        recover()


def journal(tx, phase):
    state = {**tx, "phase": phase}
    atomic(d.TXN, json.dumps(state, sort_keys=True).encode())
    tx["phase"] = phase


def read_tx():
    d.regular(d.TXN, 65536)
    tx = json.loads(d.TXN.read_text())
    require(
        tx.get("phase") in PHASES
        and tx.get("action") in ("install", "uninstall")
        and (tx["phase"] == "uninstall") == (tx["action"] == "uninstall")
        and tx.get("old_boot") in ("managed", "legacy", "off")
        and tx.get("boot") in ("managed", "off")
        and re.fullmatch("[a-f0-9]{16}", tx.get("id", "")),
        "unrecognized transaction",
    )
    for key in ("before", "after", "previous"):
        if tx[key] is not None:
            d.release_path(tx[key])
    require(tx["before"] or tx["after"], "empty transaction")
    return tx


def new_tx(old, after, enable, mode):
    units = {}
    for release in (old, after):
        if release:
            units[release.name] = d.digest(release / d.UNIT.name)
    return dict(
        id=os.urandom(8).hex(),
        action="install" if after else "uninstall",
        before=old.name if old else None,
        after=after.name if after else None,
        previous=read_previous(),
        old_boot=d.boot_kind(d.HOOK.read_bytes()),
        boot="managed" if enable else "off",
        units=units,
        mode=mode,
        keep_manual=bool(old and (d.RUN / "network/manual").is_file()),
        boot_id=gui.BOOT_ID.read_text().strip(),
    )


def verify_unit(tx):
    if d.exists(d.UNIT):
        d.regular(d.UNIT, 65536)
        require(d.digest(d.UNIT) in tx["units"].values(), "unrecognized unit during recovery")
    current = d.current()
    require(not current or current.name in (tx["before"], tx["after"]), "unrelated current release")


def activate(tx, target):
    verify_unit(tx)
    if not target:
        unlink(d.UNIT)
        unlink(d.APP)
        ctl("daemon-reload")
        return
    require(d.digest(target / d.UNIT.name) == tx["units"][target.name], "release unit changed")
    link(target, d.APP)
    atomic(d.UNIT, (target / d.UNIT.name).read_bytes(), 0o644)
    ctl("daemon-reload")


def wait_ready(release, m):
    end = time.monotonic() + 5
    while time.monotonic() < end:
        info = d.worker(release, legacy="diagnose.py" not in m)
        if not info.get("pending"):
            return
        time.sleep(0.2)
    raise RuntimeError("worker still in probe mode")


def record_confirmed(release, manifest):
    # Never infer a good version from whichever directory happens to be linked.
    path = d.BASE / "confirmed.json"
    if release is None:
        unlink(path)
        return
    data = {
        "release": release.name,
        "previous": read_previous(),
        "unit": manifest[d.UNIT.name],
        "worker": manifest["camerad"],
        "network": manifest["network.py"],
    }
    encoded = json.dumps(data, sort_keys=True).encode()
    if not path.exists() or path.read_bytes() != encoded:
        atomic(path, encoded)


def fallback(booting=False):
    """Recover a damaged current from the last confirmed pair only.

    Run from the independent helper. Never execute or import a program from
    the rejected directory and never overwrite an unrelated system service.
    """
    d.firmware()
    d.conflicts()
    path = d.BASE / "confirmed.json"
    d.regular(path, 4096)
    good = json.loads(path.read_text())
    rejected = d.release_path(good["release"])
    require(d.current() in (None, rejected), "unexpected current")
    previous = read_previous()
    require(
        previous and previous == good["previous"] and previous != rejected.name,
        "no confirmed fallback release",
    )
    target = d.release_path(previous)
    manifest = d.manifest(target)
    require(d.digest(d.UNIT) == good["unit"], "changed service")
    info = None
    if ctl("is-active", d.UNIT.name, check=False) == b"active":
        require(
            d.digest(rejected / "camerad") == good["worker"]
            and d.digest(d.RUN / "network.py") == good["network"],
            "unrecognized running worker",
        )
        info = d.worker(rejected)
    require(not gui.attempt(), "panel operation pending")
    require(d.gui_identity()[2] in ("menu", "stock", "absent"), "unrecognized GUI")
    with panel.Lease(info) as lease:
        tx = new_tx(None, target, d.boot_kind(d.HOOK.read_bytes()) != "off", "full")
        tx.update(before=rejected.name, previous=None, keep_manual=(d.RUN / "network/manual").is_file())
        tx["units"][rejected.name] = good["unit"]
        if d.gui_identity()[2] == "menu" and d.digest(d.RUN / "menu.so") == manifest["menu.so"]:
            d.confirm_panel(manifest["menu.so"])
            tx["mode"] = "backend"
        if info:
            gui.safe_window()
        lease.check()
        begin_transaction(tx, "fallback")
        return recover(booting)


def after_commit(tx, release, m):
    verify_unit(tx)
    require(
        release == d.current() and (release / d.UNIT.name).read_bytes() == d.UNIT.read_bytes(),
        "unexpected commit state",
    )
    set_previous(tx["before"] if tx["before"] != tx["after"] else tx["previous"])
    set_boot(tx["boot"])
    record_confirmed(release, m)
    if "diagnose.py" in m:
        prepare_helper(release, m)
    launch_monitor(release)
    clear_transaction(tx)
    wait_ready(release, m)


def clean_releases():
    """Garbage collection is outside the commit and never scans user data."""
    keep = {d.current()}
    previous = read_previous()
    if previous:
        keep.add(d.release_path(previous))
    helpers = {d.helper()}
    for release in keep:
        if release and (release / "panel_guard.py").is_file():
            helpers.add(d.BASE / d.helper_id(d.manifest(release)))
    for folder in d.BASE.glob("helper-*"):
        if folder not in helpers:
            try:
                d.helper_manifest(folder)
                shutil.rmtree(folder)
            except (RuntimeError, OSError):
                continue
    for path in d.BASE.glob("release-*"):
        if path in keep:
            continue
        try:
            d.manifest(path)
            shutil.rmtree(path)
        except (OSError, ValueError, RuntimeError):
            continue


def install(enable=None, source=None):
    old, old_m, info = preflight()
    source = source or SELF
    staged = source.name.startswith("stage.")
    m = d.manifest(source, staging=staged)
    requested = d.boot_kind(d.HOOK.read_bytes()) != "off" if enable is None else enable
    boot(d.HOOK.read_bytes(), requested)
    if staged:
        require(set(m) == set(FILES), "partial upgrade")
        pending = publish(source, m)
    else:
        pending = source
    mode = plan(old, old_m, pending, m, info)
    if mode == "unchanged":
        if "diagnose.py" in m:
            prepare_helper(pending, m)
            if ctl("is-active", panel.GUARD, check=False) != b"active":
                launch_monitor(pending)
        if d.boot_kind(d.HOOK.read_bytes()) != ("managed" if requested else "off"):
            set_boot("managed" if requested else "off")
        return {"result": "unchanged", "release": pending.name}
    require(not d.exists(d.TXN), "transaction pending")
    gui.SELF = pending / "session.py" if "diagnose.py" in m else d.helper() / "session.py"
    if old:
        require(d.current() == old, "active release changed")
    tx = new_tx(old, pending, requested, mode)
    with panel.Lease(info) as lease:
        if mode == "full":
            gui.safe_window()
        else:
            gui.safety_sample()
        lease.check()
        helper = prepare_helper(pending, m, activate=False) if "diagnose.py" in m else d.helper()
        gui.SELF = helper / "session.py"
        lease.check()
        begin_transaction(tx, "prepared", helper)
        try:
            if requested or tx["old_boot"] != "off":
                set_boot("managed")
            stop_monitor()
            stop_legacy_timer()
            if mode == "full" and active_gui():
                gui.stock()
            lease.check()
            quiesce_worker(tx)
            journal(tx, "quiesced")
            activate(tx, pending)
            journal(tx, "switched")
            journal(tx, "probing")
            candidate = start_worker(pending, m)
            if "diagnose.py" in m:
                require(candidate["pending"], "candidate started without transaction gate")
            stop_legacy_timer()
            if mode == "full":

                def gate():
                    require(read_tx()["id"] == tx["id"], "transaction changed")
                    d.worker(pending, legacy="diagnose.py" not in m)

                panel.check_menu(pending, m, gate)
            elif not panel.disabled(pending):
                d.confirm_panel(m["menu.so"])
            d.check_release(pending, m)
            journal(tx, "committed")
            after_commit(tx, pending, m)
        except Exception:
            recover()
            raise
    clean_releases()
    return {"result": mode, "release": pending.name}


def clear_legacy_override(tx):
    drop = d.UPGRADE_DROP
    if d.exists(drop):
        require(
            tx.get("keep_manual") and tx["boot_id"] == gui.BOOT_ID.read_text().strip(),
            "unrecognized stop override",
        )
        d.regular(drop, 128)
        require(drop.read_bytes() == STOP_RULE, "foreign stop override")
        drop.unlink()
    ctl("daemon-reload")


def recover(booting=False):
    """Run before normal services. A failed recovery retains the transaction."""
    if not d.exists(d.TXN):
        return {"result": "nothing-pending"}
    tx = read_tx()
    gui.SELF = d.helper() / "session.py"
    if gui.attempt():
        gui.restore_now(gui.attempt()["token"])
    clear_legacy_override(tx)
    d.conflicts()
    verify_unit(tx)
    if tx["action"] == "uninstall":
        return finish_uninstall(tx)
    committed = tx["phase"] == "committed"
    name = tx["after"] if committed or tx["phase"] == "fallback" else tx["before"]
    target = d.release_path(name) if name else None
    # Never execute code out of the rejected release. Restoration of owned
    # files is allowed even when the original firmware no longer matches.
    m = d.manifest(target) if target else None
    stop_monitor()
    stop_legacy_timer()
    current = d.current()
    if (
        d.exists(d.UNIT)
        and (current != target or not committed)
        and not (
            current == target
            and tx["phase"] == "prepared"
            and ctl("is-active", d.UNIT.name, check=False) == b"active"
        )
    ):
        if d.gui_identity()[2] != "absent" and active_gui() and (tx["mode"] == "full" or not target):
            require(d.gui_identity()[2] == "menu", "unknown panel during recovery")
            gui.stock()
        quiesce_worker(tx)
    activate(tx, target)
    set_boot(tx["boot"] if committed else tx["old_boot"])
    set_previous(tx["before"] if committed and tx["before"] != name else tx["previous"])
    if target:
        d.firmware()
        if "diagnose.py" in m:
            prepare_helper(target, m)
        if not booting or d.boot_kind(d.HOOK.read_bytes()) != "off":
            start_worker(target, m)
            if "diagnose.py" in m:
                launch_monitor(target, startup=booting)
    record_confirmed(target, m)
    clear_transaction(tx)
    return {
        "result": "completed" if committed else "restored",
        "release": name,
        "panel": d.gui_identity()[2],
    }


def start_at_boot():
    if d.exists(d.TXN):
        return recover(booting=True)
    if d.boot_kind(d.HOOK.read_bytes()) != "managed":
        return {"result": "disabled"}
    d.firmware()
    d.conflicts()
    release = d.current()
    try:
        require(release, "no installed release")
        m = d.manifest(release)
    except (OSError, ValueError, RuntimeError):
        return fallback(booting=True)
    require(d.UNIT.read_bytes() == (release / d.UNIT.name).read_bytes(), "service changed")
    start_worker(release, m)
    if "diagnose.py" in m:
        launch_monitor(release, startup=True)
    return {"result": "started", "release": release.name}


def repair():
    if d.exists(d.TXN):
        return recover()
    s = gui.attempt()
    if s:
        gui.restore_now(s["token"])
        return {"result": "restored-stock"}
    d.firmware()
    d.conflicts()
    release = d.current()
    require(release, "no installed release")
    m = d.manifest(release)
    require(d.UNIT.read_bytes() == (release / d.UNIT.name).read_bytes(), "service changed")
    if ctl("is-active", d.UNIT.name, check=False) != b"active":
        start_worker(release, m)
    stop_legacy_timer()
    info = d.check_release(release, m)
    require(not info.get("fault"), "backend requires recovery")
    with panel.Lease(info) as lease:
        if panel.disabled(release):
            if d.gui_identity()[2] == "menu":
                gui.stock()
            result = "disabled"
        else:
            result = panel.check_menu(release, m, lease.check)
            panel.TRIAL_STOP.unlink(missing_ok=True)
    if "diagnose.py" in m:
        prepare_helper(release, m)
        launch_monitor(release)
    return {"result": result, "release": release.name}


def owned_files():
    # Record before removal. If a wipe is interrupted, verify every remaining
    # file against this exact list before continuing; never delete extras.
    inventory = {}
    for folder in d.BASE.iterdir():
        if d.RELEASE.fullmatch(folder.name):
            m = d.manifest(folder)
            inventory[folder.name] = {**m, "manifest.json": d.digest(folder / "manifest.json")}
    return inventory


def purge(inventory):
    for name, m in inventory.items():
        folder = d.release_path(name)
        if not d.exists(folder):
            continue
        d.private_dir(folder)
        require(
            set(m) in (set(d.FILES) | {"manifest.json"}, set(d.LEGACY) | {"manifest.json"}),
            "invalid removal inventory",
        )
        files = list(folder.iterdir())
        for item in files:
            d.regular(item)
            require(item.name in m and d.digest(item) == m[item.name], "unowned release file")
        for item in files:
            item.unlink()
        folder.rmdir()
        sync_dir(d.BASE)


def finish_uninstall(tx):
    verify_unit(tx)
    stop_monitor()
    stop_legacy_timer()
    if d.gui_identity()[2] == "menu":
        gui.stock()
    gui.verify_stock()
    ssh = "ac204-support-ssh.service"
    if ctl("is-active", ssh, check=False) in (b"active", b"activating"):
        props = d.props(ssh, "ExecStart", "MainPID")
        pid = int(props.get("MainPID") or 0)
        require(
            pid > 1
            and os.readlink("/proc/%d/exe" % pid)
            in (str(d.BASE / "ssh/dropbear"), str(d.BASE / "ssh/pin/dropbear"))
            and str(d.BASE / "ssh/") in props.get("ExecStart", ""),
            "unrecognized SSH service",
        )
        ctl("stop", ssh)
    quiesce_worker(tx)
    require(not d.exists(d.RUN / "network"), "network recovery pending")
    activate(tx, None)
    set_previous(None)
    purge(tx["inventory"])
    for name in (
        *d.RUNTIME,
        "plugins.json",
        "status.json",
        "pair",
        "guard.json",
        "panel-budget.json",
        "panel-boot-complete",
        "trial-stopped",
        "status.tmp",
        "network.lock",
        "daemon.lock",
    ):
        (d.RUN / name).unlink(missing_ok=True)
    set_boot("off")
    unlink(d.BASE / "confirmed.json")
    clear_transaction(tx)
    # The independent helper is deliberately last. Keep settings, key files,
    # history, backup receipts and unknown directories.
    if d.exists(d.MANAGER):
        d.helper()
        unlink(d.MANAGER)
    for folder in d.BASE.glob("helper-*"):
        try:
            d.helper_manifest(folder)
            shutil.rmtree(folder)
        except (OSError, RuntimeError):
            continue
    return {"result": "uninstalled"}


def uninstall():
    old, _, info = preflight()
    require(old, "no installed release")
    with panel.Lease(info) as lease:
        gui.safe_window()
        tx = new_tx(old, None, False, "full")
        tx["inventory"] = owned_files()
        lease.check()
        begin_transaction(tx, "uninstall")
        return finish_uninstall(tx)


def dispatch(op, policy):
    if op == "boot":
        return start_at_boot()
    if op == "recover":
        return recover()
    if op == "repair":
        return repair()
    require(not d.exists(d.TXN), "unfinished transaction; run recovery first")
    if op == "rollback":
        active = d.current()
        try:
            require(active, "missing current")
            d.manifest(active)
        except (OSError, ValueError, RuntimeError):
            return fallback()
        name = read_previous()
        require(name, "no previous release")
        return install(None, d.release_path(name))
    if op == "uninstall":
        return uninstall()
    require(op == "install" and policy in ("on", "off", "keep"), "invalid operation")
    return install({"on": True, "off": False, "keep": None}[policy])


def execute(op, policy):
    with gui.lock(d.BASE / "deploy.lock"):
        return dispatch(op, policy)


def main(args):
    os.umask(0o077)
    d.model()
    d.private_dir(d.BASE)
    ensure_runtime()
    op = args[0]
    if op == "stage":
        stage()
        return
    if op == "reconcile":
        reconcile(args[1])
        return
    if op == "guard":
        require(args[1] in ("startup", "observe") and SELF == d.helper(), "unexpected guard")
        panel.monitor(d.release_path(args[2]), args[1] == "startup")
        return
    if op == "job":
        _, job, action, policy = args
        require(re.fullmatch("[0-9a-f]{16}", job), "bad job id")
        output = d.RUN / ("deploy-" + job + ".json")
        try:
            result = execute(action, policy)
        except Exception as exc:
            # Do not log network credentials, package data or command replies.
            error = str(exc) if isinstance(exc, RuntimeError) else type(exc).__name__
            atomic(output, json.dumps({"error": error, "pending": d.exists(d.TXN)}).encode())
            raise
        atomic(output, json.dumps(result).encode())
        return
    if op == "panel":
        op = "repair"
    if op == "enable":
        op = "install"
        args = [op, "on"]
    print(json.dumps(execute(op, args[1] if len(args) > 1 else "keep")))


if __name__ == "__main__":
    main(sys.argv[1:])
