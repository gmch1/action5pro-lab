"""Observation, bounded retries and exclusive panel maintenance on AC204."""

import importlib.util
import json
import os
import socket
import struct
import subprocess
import threading
import time
from pathlib import Path

if __package__:
    from . import diagnose as d
else:
    import diagnose as d


def session_module():
    directory = Path(__file__).resolve().parent
    script = directory / "session.py"
    if __package__:  # Repository tests; the payload contains a flat set of files.
        script = directory.parents[1] / "camera-gui/session.py"
    spec = importlib.util.spec_from_file_location("ac204_session", script)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


gui = session_module()
GUARD = "ac204-panel-guard.service"
REPORT = d.RUN / "guard.json"
BUDGET = d.RUN / "panel-budget.json"
ISOLATED = d.BASE / "panel-isolation.json"
DISABLED = d.BASE / "disable-ui"
TRIAL_STOP = d.RUN / "trial-stopped"
ATTEMPT = d.RUN / "attachment.json"
BUSY = (
    "connecting",
    "scan",
    "upload",
    "verify",
    "recheck",
    "stopping",
    "restoring",
    "pairing",
    "countdown",
    "validating",
    "powerdown",
)


class Lease:
    """An open socket reserves the idle controller. A restart invalidates it."""

    def __init__(self, info):
        self.info = info
        self.done = threading.Event()
        self.thread = None
        self.conn = None
        self.renewed = 0

    def request(self, op):
        self.conn.sendall(op + b"\n")
        if self.conn.makefile("rb").readline(64) != b"ready\n":
            raise RuntimeError("worker refused maintenance")
        self.renewed = time.monotonic()

    def renew(self):
        while not self.done.wait(5):
            try:
                self.request(b"renew")
            except (RuntimeError, OSError):
                self.done.set()

    def check(self):
        d.require(
            not self.done.is_set() and (not self.conn or time.monotonic() - self.renewed < 12),
            "maintenance lease lost",
        )

    def __enter__(self):
        if self.info is None:
            return self
        d.require(not self.info.get("busy") and self.info["phase"] not in BUSY, "camera task active")
        if self.info["protocol"] == 0:
            # Migration from the old release has no lease protocol. This path
            # is allowed only on an explicit install/rollback, never by guard.
            return self
        self.conn = socket.socket(socket.AF_UNIX)
        try:
            self.conn.settimeout(2)
            self.conn.connect(str(d.RUN / "backup.sock"))
            pid, uid, _ = struct.unpack(
                "3i", self.conn.getsockopt(socket.SOL_SOCKET, socket.SO_PEERCRED, 12)
            )
            d.require(uid == d.ROOT_UID and pid == self.info["pid"], "worker changed before maintenance")
            self.request(b"maintain")
            self.thread = threading.Thread(target=self.renew, daemon=True)
            self.thread.start()
        except BaseException:
            self.conn.close()
            raise
        return self

    def __exit__(self, *_):
        self.done.set()
        if self.thread:
            self.thread.join(timeout=3)
        if self.conn:
            self.conn.close()


def isolation(release):
    if not d.exists(ISOLATED):
        return {}
    d.regular(ISOLATED, 4096)
    info = json.loads(ISOLATED.read_text())
    d.require(isinstance(info, dict) and type(info.get("boots")) is int, "invalid isolation state")
    return info if info.get("release") == release.name else {}


def disabled(release):
    return d.exists(DISABLED) or isolation(release).get("boots", 0) >= 2


def budget(release, boot):
    if d.exists(BUDGET):
        d.regular(BUDGET, 4096)
        b = json.loads(BUDGET.read_text())
        if b["boot"] == boot:
            return b
    return dict(boot=boot, attempts=0, failures=0, due=0)


def reserve(b, now):
    """Not called until the safety checks have passed."""
    if now < b["due"] or b["attempts"] >= 4:
        return False
    b["attempts"] += 1
    return True


def failed(b, now):
    b["failures"] += 1
    b["due"] = now + (10, 30, 120, 120)[min(b["failures"] - 1, 3)]


def write_isolation(info):
    gui.put(ISOLATED, json.dumps(info))
    for path in (ISOLATED, ISOLATED.parent):
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)


def quarantine(release, boot):
    prior = isolation(release)
    if prior.get("boot") != boot:
        write_isolation(dict(boot=boot, release=release.name, boots=prior.get("boots", 0) + 1))


def note_stability(release, b):
    if b["failures"]:
        b["failures"] = 0
        gui.put(BUDGET, json.dumps(b))
    if isolation(release).get("boots") == 1:
        write_isolation(dict(boot=b["boot"], release=release.name, boots=0))


def check_menu(release, manifest, gate, auto=False):
    """Caller owns the deployment lock and a lease or an uncommitted probe."""
    d.require(not disabled(release), "menu disabled")
    d.require(not gui.attempt(), "a prior GUI operation must finish first")
    identity = d.gui_identity()
    if identity[2] == "menu":
        d.confirm_panel(manifest["menu.so"])
        return "unchanged"
    d.require(identity[2] == "stock", "unknown GUI mapping")
    d.require(d.digest(d.RUN / "menu.so") == manifest["menu.so"], "staged plugin mismatch")
    d.require(not d.exists(TRIAL_STOP) or not auto, "trial yielded to stock")
    boot = gui.BOOT_ID.read_text().strip()
    b = budget(release, boot)

    def before_restart():
        gate()
        d.require(
            not disabled(release) and d.gui_identity() == identity, "state changed before GUI restart"
        )
        if auto:
            d.require(reserve(b, time.monotonic()), "panel retry limit")
            gui.put(BUDGET, json.dumps(b))

    previous_attempts = b["attempts"]
    try:
        token = gui.start("menu", before_restart)
        try:
            d.confirm_panel(manifest["menu.so"])
            if gui.awake():
                first = gui.FRAME.read_text()
                time.sleep(2)
                d.require(not gui.awake() or gui.FRAME.read_text() != first, "display inactive")
            gate()
            d.require(not disabled(release), "disabled during startup")
            gui.keep(token)
        except Exception:
            gui.restore_now(token)
            raise
    except Exception:
        if auto and b["attempts"] > previous_attempts:
            failed(b, time.monotonic())
            gui.put(BUDGET, json.dumps(b))
            if b["failures"] >= 4:
                quarantine(release, boot)
        raise
    if not auto:
        TRIAL_STOP.unlink(missing_ok=True)
    return "attached"


class Observations:
    """An unhealthy sample is diagnostic evidence, never a restart command."""

    def __init__(self):
        self.last = None
        self.bad_since = None
        self.bad_count = 0
        self.healthy_since = None

    def sample(self, now, identity, completed, awake):
        if self.last is not None and self.last[0] != identity:
            self.bad_since = None
            self.bad_count = 0
            self.healthy_since = None
        advancing = (
            self.last is not None
            and self.last[0] == identity
            and completed is not None
            and self.last[1] is not None
            and completed > self.last[1]
        )
        self.last = (identity, completed)
        if advancing or not awake:
            self.bad_count = 0
            self.bad_since = None
            if advancing and self.healthy_since is None:
                self.healthy_since = now
            if not advancing:
                self.healthy_since = None
            return "healthy" if advancing else "asleep"
        self.healthy_since = None
        if self.bad_since is None:
            self.bad_since = now
        self.bad_count += 1
        if self.bad_count >= 3 and now - self.bad_since >= 30:
            return "stalled"
        return "observing"


def write_report(reason, identity, b, release):
    data = dict(
        state=reason,
        guard_pid=os.getpid(),
        release=release.name,
        pid=identity[0],
        attempts=b["attempts"],
        failures=b["failures"],
        monotonic=int(time.monotonic()),
    )
    gui.put(REPORT, json.dumps(data))


def monitor(release, first_boot):
    """Supervise the initial boot attach. Later GUI losses are report-only
    until an independent stock playback/interaction signal is validated."""
    boot = gui.BOOT_ID.read_text().strip()
    m = d.manifest(release)
    seen = Observations()
    seen_file = d.RUN / "panel-boot-complete"
    startup = first_boot and not d.exists(seen_file)
    due = time.monotonic() + 9
    while d.current() == release:
        now = time.monotonic()
        identity = (0, "", "unknown")
        b = budget(release, boot)
        state = "waiting"
        try:
            if d.exists(d.TXN):
                state = "deploying"
            elif d.exists(ATTEMPT):
                s = gui.attempt()
                state = "attaching"
                if s and (
                    s["phase"] == "return"
                    or now - s["started"] >= (15 if s["phase"] == "armed" else 180)
                ):
                    state = "rollback-pending"
                    with gui.lock(d.BASE / "deploy.lock"):
                        if not d.exists(d.TXN) and gui.attempt(s["token"]):
                            # Reconcile a missed timer, but do not interfere with
                            # a live deployment or grant the UI new permissions.
                            if not gui.pid():
                                gui.restore(s["token"])
                            else:
                                with Lease(d.worker(release)):
                                    gui.restore(s["token"])
                elif s and s.get("variant") == "trial":
                    startup = False
                    state = "trial"
            else:
                identity = d.gui_identity()
                pid, _, kind = identity
                if disabled(release) or d.exists(TRIAL_STOP):
                    startup = False
                    state = "disabled"
                    if kind == "menu" and d.exists(DISABLED):
                        with gui.lock(d.BASE / "deploy.lock"):
                            d.require(
                                d.current() == release and not d.exists(d.TXN), "deployment pending"
                            )
                            with Lease(d.worker(release)) as lease:
                                lease.check()
                                gui.stock()
                elif kind == "menu":
                    startup = False
                    try:
                        count = d.frame(pid)
                    except (OSError, ValueError, KeyError, RuntimeError):
                        count = None
                    state = seen.sample(now, identity, count, gui.awake())
                    if seen.healthy_since is not None and now - seen.healthy_since >= 600:
                        note_stability(release, b)
                elif kind == "stock" and startup:
                    state = "waiting-for-idle"
                    if b["attempts"] >= 4:
                        state = "retry-limit"
                    elif (
                        now >= max(due, b["due"])
                        and gui.awake()
                        and gui.usb_states() == ["not attached"]
                    ):
                        with gui.lock(d.BASE / "deploy.lock"):
                            d.require(
                                not d.exists(d.TXN) and d.current() == release, "deployment pending"
                            )
                            d.conflicts()
                            d.firmware()
                            with Lease(d.check_release(release, m)) as lease:
                                check_menu(release, m, lease.check, auto=True)
                        startup = False
                        state = "attached"
                else:
                    state = "menu-missing" if kind == "stock" else kind
        except (OSError, ValueError, RuntimeError, subprocess.SubprocessError):
            state = "deferred"
            current = budget(release, boot)
            due = current["due"] if current["failures"] > b["failures"] else now + 15
            b = current
        if not startup and not d.exists(seen_file):
            gui.put(seen_file, boot)
        write_report(state, identity, b, release)
        time.sleep(1 if state == "deploying" else 5)
