"""Deployment tests use real files, symlinks and journal writes, never camera services."""

import hashlib
import json
import os
import tempfile
import unittest
from contextlib import ExitStack
from pathlib import Path
from unittest.mock import patch

from deploy import diagnose as d
from deploy import manage as m
from deploy import panel_guard as guard


class PowerLoss(BaseException):
    """Abort without entering the manager's normal exception rollback."""


class FakeCamera:
    def __init__(self):
        self.stack = ExitStack()
        self.base = Path(self.stack.enter_context(tempfile.TemporaryDirectory()))
        self.app = self.base / "managed"
        self.app.mkdir(mode=0o700)
        self.run = self.base / "run"
        self.run.mkdir(mode=0o700)
        self.unit = self.base / "ac204-nas.service"
        self.hook = self.base / "init.post_boot.sh"
        self.original = b"#!/bin/sh\necho vendor\nexit 0\n"
        self.hook.write_bytes(self.original)
        self.hook.chmod(0o755)
        self.gui = "stock"
        self.service = None
        self.guard = False
        self.timers = set()
        self.restarts = 0
        self.starts = 0
        self.managed = dict(settings=b"private", keys=b"private", receipts=b"private")
        for k, v in self.managed.items():
            (self.app / k).write_bytes(v)

    def __enter__(self):
        use = self.stack.enter_context
        use(
            patch.multiple(
                d,
                ROOT_UID=os.geteuid(),
                BASE=self.app,
                RUN=self.run,
                APP=self.app / "current",
                MANAGER=self.app / "installer",
                TXN=self.app / "transaction.json",
                HOOK=self.hook,
                UNIT=self.unit,
                DROP=self.run / "drop",
                UPGRADE_DROP=self.run / "netdrop",
                firmware=lambda: None,
                props=self.props,
                ctl=self.ctl,
                worker=self.worker,
                gui_identity=lambda: (7, "epoch", self.gui),
                confirm_panel=self.confirm_panel,
            )
        )
        use(
            patch.multiple(
                guard,
                ATTEMPT=self.run / "attachment.json",
                REPORT=self.run / "guard.json",
                BUDGET=self.run / "budget.json",
                ISOLATED=self.app / "isolation",
                DISABLED=self.app / "disable-ui",
                TRIAL_STOP=self.run / "trial-stopped",
            )
        )
        use(
            patch.multiple(
                m.gui,
                BASE=self.app,
                ROOT=self.run,
                STATE=guard.ATTEMPT,
                SELF=m.gui.SELF,
                stock=self.stock,
                start=self.attach,
                keep=lambda token: None,
                safe_window=lambda: (),
                safety_sample=lambda: (),
                verify_stock=self.verify_stock,
                awake=lambda: False,
            )
        )
        use(patch.multiple(m, ctl=self.ctl, run=self.run_cmd))
        use(patch.object(guard.Lease, "__enter__", lambda lease: lease))
        return self

    def __exit__(self, *exc):
        self.stack.close()

    def staging(self, variant, gui="same", legacy=False):
        path = Path(tempfile.mkdtemp(prefix="stage.", dir=self.app))
        manifest = {}
        for name in d.LEGACY if legacy else d.FILES:
            data = {
                "menu.so": gui,
                "camerad": variant,
                "ac204-nas.service": "fake service " + variant,
                "manage.py": "manager " + variant,
            }.get(name, name).encode()
            (path / name).write_bytes(data)
            (path / name).chmod(0o600)
            manifest[name] = hashlib.sha256(data).hexdigest()
        (path / "manifest.json").write_bytes(json.dumps(manifest, sort_keys=True).encode())
        return path

    def snapshot(self):
        return {k: (self.app / k).read_bytes() for k in self.managed}

    def confirm_panel(self, expected):
        if self.gui != "menu" or d.digest(self.run / "menu.so") != expected:
            raise RuntimeError("panel not healthy")

    def verify_stock(self):
        if self.gui != "stock":
            raise RuntimeError("not stock")

    def attach(self, kind, gate):
        self.verify_stock()
        gate()
        self.restarts += 1
        self.gui = "menu"
        (self.run / "status.json").write_text(json.dumps({"ui_protocol": 1, "error": 0}))
        return "fake token"

    def stock(self):
        self.restarts += 1
        self.gui = "stock"

    def worker(self, release, legacy=False):
        if self.service != release:
            raise RuntimeError("wrong running version")
        return {
            "protocol": 0 if legacy else 1,
            "phase": "idle",
            "pid": 123,
            "release": release.name,
            "pending": False if legacy else d.TXN.exists(),
            "busy": False,
        }

    def props(self, unit, *fields):
        if unit == "gui.service":
            return {"LoadState": "loaded", "FragmentPath": "/etc/systemd/system/gui.service"}
        if unit == guard.GUARD and self.guard:
            return {"ActiveState": "active", "ExecStart": m.SCRIPT + " guard observe test"}
        if unit == self.unit.name and self.unit.exists():
            return {"LoadState": "loaded", "FragmentPath": str(self.unit)}
        return {"LoadState": "not-found"}

    def ctl(self, op, *args, **kwargs):
        if op == "daemon-reload":
            return b""
        name = args[0]
        if name.startswith("ac204-reconcile-") and name.endswith(".timer"):
            if op == "stop":
                self.timers.discard(name)
            return b"active" if name in self.timers else b"inactive"
        if op == "is-active":
            if name == self.unit.name and self.service or name == guard.GUARD and self.guard:
                return b"active"
            return b"inactive"
        if op == "stop":
            if name == guard.GUARD:
                self.guard = False
            elif name == self.unit.name:
                self.service = None
            else:
                raise AssertionError(name)
            return b""
        if op == "start" and name == self.unit.name:
            if not self.service:
                self.starts += 1
                self.service = d.current()
                with patch.object(m, "SELF", self.service):
                    m.stage()
            return b""
        raise AssertionError((op, args))

    def run_cmd(self, *args, **kwargs):
        if args[0] == "/usr/bin/systemd-run" and args[-2] == "reconcile":
            self.timers.add("ac204-reconcile-" + args[-1] + ".timer")
            return b""
        if args[0] != "/usr/bin/systemd-run" or args[-3] != "guard":
            raise AssertionError(args)
        self.guard = True
        guard.REPORT.write_text(json.dumps({"release": args[-1]}))

    def reset_runtime(self):
        for p in self.run.iterdir():
            p.unlink()
        self.gui = "stock"
        self.guard = False
        self.service = None


class Lifecycle(unittest.TestCase):
    def test_install_repeat_upgrade_rollback_uninstall(self):
        with FakeCamera() as c:
            initial = m.install(True, c.staging("A"))
            self.assertEqual(initial["result"], "full")
            old = d.current()
            self.assertEqual((c.restarts, c.starts), (1, 1))
            self.assertTrue(c.guard)
            self.assertEqual(d.boot_kind(c.hook.read_bytes()), "managed")
            original = (c.run / "menu.so").stat().st_ino
            self.assertEqual(m.install(None, c.staging("A"))["result"], "unchanged")
            self.assertEqual((c.restarts, c.starts), (1, 1))
            self.assertEqual(m.install(None, c.staging("B"))["result"], "backend")
            self.assertEqual((c.restarts, c.starts), (1, 2))
            self.assertEqual((c.run / "menu.so").stat().st_ino, original)
            self.assertTrue(old.is_dir())
            self.assertEqual(m.execute("rollback", "keep")["result"], "backend")
            self.assertEqual(d.current(), old)
            self.assertEqual(m.install(None, c.staging("C", "changed"))["result"], "full")
            self.assertEqual(c.restarts, 3)
            self.assertEqual(m.execute("uninstall", "keep")["result"], "uninstalled")
            self.assertEqual(c.hook.read_bytes(), c.original)
            self.assertFalse(c.unit.exists() or c.guard or d.exists(d.APP) or d.exists(d.TXN))
            self.assertFalse(list(c.app.glob("release-*")))
            self.assertEqual(c.snapshot(), c.managed)

    def test_crash_at_every_phase(self):
        for phase in ("prepared", "quiesced", "switched", "probing", "committed"):
            with self.subTest(phase=phase), FakeCamera() as c:
                m.install(True, c.staging("A"))
                old = d.current()
                source = c.staging("B")
                target = d.release_path(d.release_id((source / "manifest.json").read_bytes()))
                write = m.journal

                def crash(tx, at, write=write, phase=phase):
                    write(tx, at)
                    if phase == at:
                        raise PowerLoss

                with patch.object(m, "journal", crash), self.assertRaises(PowerLoss):
                    m.install(True, source)
                if phase == "switched":
                    (target / "manage.py").write_text("broken release")
                c.reset_runtime()
                expected = target if phase == "committed" else old
                m.start_at_boot()
                self.assertEqual(d.current(), expected)
                self.assertEqual(c.service, expected)
                self.assertEqual(d.helper().name, d.helper_id(d.manifest(expected)))
                self.assertEqual(c.unit.read_bytes(), (expected / c.unit.name).read_bytes())
                self.assertEqual(m.recover()["result"], "nothing-pending")
                self.assertFalse(d.TXN.exists())
                self.assertEqual(c.snapshot(), c.managed)

    def test_failure_before_switch_recovers(self):
        with FakeCamera() as c:
            m.install(True, c.staging("A"))
            old = d.current()
            stop = m.quiesce_worker

            def fault(tx):
                stop(tx)
                if not hasattr(fault, "raised"):
                    fault.raised = True
                    raise RuntimeError("failed stop")

            with (
                patch.object(m, "quiesce_worker", fault),
                self.assertRaisesRegex(RuntimeError, "failed stop"),
            ):
                m.install(True, c.staging("B"))
            self.assertFalse(d.TXN.exists())
            self.assertEqual(c.service, old)
            self.assertEqual(c.snapshot(), c.managed)

    def test_first_install_fault_and_disabled_boot(self):
        with FakeCamera() as c:
            with (
                patch.object(guard, "check_menu", side_effect=RuntimeError("bad menu")),
                self.assertRaises(RuntimeError),
            ):
                m.install(True, c.staging("A"))
            self.assertIsNone(d.current())
            self.assertFalse(c.unit.exists())
            self.assertEqual(c.hook.read_bytes(), c.original)
            m.install(None, c.staging("B"))
            self.assertEqual(d.boot_kind(c.hook.read_bytes()), "off")
            before = (c.restarts, c.starts)
            m.install(True, c.staging("B"))
            self.assertEqual(before, (c.restarts, c.starts))
            self.assertEqual(d.boot_kind(c.hook.read_bytes()), "managed")

    def test_interrupted_removal_preserves_external_changes(self):
        with FakeCamera() as c:
            m.install(True, c.staging("A"))
            c.hook.write_bytes(c.hook.read_bytes() + b"# unrelated edit\n")
            with patch.object(m, "purge", side_effect=PowerLoss), self.assertRaises(PowerLoss):
                m.uninstall()
            self.assertEqual(m.read_tx()["phase"], "uninstall")
            c.reset_runtime()
            self.assertEqual(m.start_at_boot()["result"], "uninstalled")
            self.assertEqual(c.hook.read_bytes(), c.original + b"# unrelated edit\n")
            self.assertEqual(c.snapshot(), c.managed)
            self.assertEqual(m.recover()["result"], "nothing-pending")

    def test_foreign_files_are_not_adopted(self):
        with FakeCamera() as c:
            m.install(True, c.staging("A"))
            old = d.current()
            c.unit.write_text("third party")
            with self.assertRaisesRegex(RuntimeError, "modified system unit"):
                m.install(True, c.staging("B"))
            self.assertEqual(c.service, old)
            self.assertFalse(d.TXN.exists())
            self.assertEqual(c.unit.read_text(), "third party")

    def test_unknown_hook_early_exit_rejected(self):
        with self.assertRaises(RuntimeError):
            m.boot(b"#!/bin/sh\nexit 0\necho unreachable\n", True)
        data = m.boot(b"#!/bin/sh\nexit 0\n", True)
        self.assertLess(data.index(m.BLOCK), data.index(b"exit 0"))

    def test_unowned_payload(self):
        with FakeCamera() as c:
            candidate = c.staging("A")
            (candidate / "unknown").touch()
            with self.assertRaises(RuntimeError):
                m.install(True, candidate)
            self.assertFalse(c.unit.exists())
            self.assertTrue((candidate / "unknown").exists())

    def test_error_recording_transaction_does_not_stop_worker(self):
        with FakeCamera() as c:
            m.install(True, c.staging("A"))
            old = d.current()
            with patch.object(m, "journal", side_effect=OSError(28, "full")), self.assertRaises(OSError):
                m.install(True, c.staging("B"))
            self.assertEqual(c.service, old)
            self.assertFalse(d.TXN.exists())
            self.assertEqual(c.restarts, 1)

    def test_same_boot_recovery_ignores_stale_timer(self):
        with FakeCamera() as c:
            m.install(True, c.staging("A"))
            old = d.current()
            self.assertFalse(c.timers)
            with patch.object(m, "start_worker", side_effect=PowerLoss), self.assertRaises(PowerLoss):
                m.install(True, c.staging("B"))
            tx = m.read_tx()
            self.assertIn("ac204-reconcile-" + tx["id"] + ".timer", c.timers)
            m.reconcile("a" * 16)
            self.assertTrue(d.TXN.exists())
            m.reconcile(tx["id"])
            self.assertEqual(d.current(), old)
            self.assertEqual(c.service, old)
            self.assertFalse(c.timers)
            m.reconcile(tx["id"])
            self.assertEqual(c.snapshot(), c.managed)

    def test_boot_recovers_damaged_current_without_importing_it(self):
        with FakeCamera() as c:
            m.install(True, c.staging("A"))
            previous = d.current()
            m.install(True, c.staging("B"))
            broken = d.current()
            (broken / "manage.py").write_text("not a script")
            c.reset_runtime()
            result = m.start_at_boot()
            self.assertEqual(result["result"], "restored")
            self.assertEqual(d.current(), previous)
            self.assertFalse((c.app / "previous").exists())
            self.assertEqual(c.service, previous)
            self.assertEqual(c.snapshot(), c.managed)
            self.assertFalse(c.timers)

    def test_rollback_does_not_accept_foreign_replacement(self):
        with FakeCamera() as c:
            m.install(True, c.staging("A"))
            m.install(True, c.staging("B"))
            (d.current() / "manage.py").write_text("bad")
            c.unit.write_text("external edit")
            c.reset_runtime()
            with self.assertRaisesRegex(RuntimeError, "changed service"):
                m.start_at_boot()
            self.assertEqual(c.unit.read_text(), "external edit")
            self.assertIsNone(c.service)

    def test_rejection_does_not_promote_candidate_recovery_code(self):
        for fault in ("safety_sample", "journal", "stop_legacy_timer"):
            with self.subTest(fault=fault), FakeCamera() as c:
                m.install(True, c.staging("A"))
                original = d.helper()
                before = d.current()
                error = RuntimeError("rejected")
                target = m.gui if fault == "safety_sample" else m
                with (
                    patch.object(target, fault, side_effect=[error, None]),
                    self.assertRaisesRegex(RuntimeError, "rejected"),
                ):
                    m.install(True, c.staging("B"))
                self.assertEqual(original, d.helper())
                self.assertEqual(before, d.current())
                self.assertEqual(c.service, before)
                self.assertFalse(d.TXN.exists() or c.timers)

    def test_first_journal_error_leaves_no_installer(self):
        with FakeCamera() as c:
            with patch.object(m, "journal", side_effect=OSError(28, "full")), self.assertRaises(OSError):
                m.install(True, c.staging("A"))
            self.assertFalse(d.exists(d.MANAGER) or d.TXN.exists() or c.timers)
            self.assertIsNone(d.current())

    def test_repair_realigns_valid_but_stale_helper(self):
        for disabled in (False, True):
            with self.subTest(disabled=disabled), FakeCamera() as c, patch.object(d, "model"):
                m.install(True, c.staging("A"))
                good = d.helper()
                if disabled:
                    guard.DISABLED.touch()
                    c.gui = "stock"
                other = c.staging("B")
                stale = m.prepare_helper(other, d.manifest(other, staging=True))
                self.assertNotEqual(stale, good)
                self.assertIn("recovery helper version mismatch", d.inspect(heartbeat=False)["issues"])
                self.assertEqual(m.repair()["result"], "disabled" if disabled else "unchanged")
                self.assertEqual(d.helper(), good)
                self.assertEqual(c.gui, "stock" if disabled else "menu")
                self.assertEqual((c.starts, c.restarts), (1, 1))
                self.assertNotIn(
                    "recovery helper version mismatch", d.inspect(heartbeat=False)["issues"]
                )

    def test_journal_rename_before_sync_failure_preserves_rescue(self):
        with FakeCamera() as c:
            m.install(True, c.staging("A"))
            original = d.helper()
            write = m.journal

            def fail_after_rename(tx, phase):
                write(tx, phase)
                raise OSError(5, "directory sync failed")

            with patch.object(m, "journal", fail_after_rename), self.assertRaises(OSError):
                m.install(True, c.staging("B"))
            self.assertTrue(d.TXN.exists() and c.timers)
            self.assertEqual(d.helper(), original)
            m.reconcile(m.read_tx()["id"])
            self.assertEqual(d.helper(), original)
            self.assertFalse(d.TXN.exists() or c.timers)
