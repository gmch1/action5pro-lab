import json
import os
import socket
import tempfile
import threading
import unittest
from pathlib import Path
from unittest.mock import patch

from deploy import diagnose as d
from deploy import panel_guard as guard


class GuardTests(unittest.TestCase):
    def test_observation_window(self):
        s = guard.Observations()
        one = (44, "first", "menu")
        other = (44, "second", "menu")
        self.assertEqual(s.sample(0, one, 1, True), "observing")
        self.assertEqual(s.sample(5, one, 3, True), "healthy")
        for t in (10, 15, 20, 35):
            self.assertEqual(s.sample(t, one, 3, True), "observing")
        self.assertEqual(s.sample(40, one, 3, True), "stalled")
        self.assertEqual(s.sample(45, other, 1, True), "observing")
        for t in range(50, 200, 5):
            self.assertEqual(s.sample(t, other, 1, False), "asleep")
        self.assertEqual(s.sample(201, other, 1, True), "observing")
        self.assertEqual(s.sample(205, other, 3, True), "healthy")

    def test_retry_budget_and_persistent_isolation(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            version = root / "release-one"
            with (
                patch.multiple(
                    guard, BUDGET=root / "budget", ISOLATED=root / "fail", DISABLED=root / "disabled"
                ),
                patch.object(d, "ROOT_UID", os.geteuid()),
            ):
                b = guard.budget(version, "boot")
                for now, delay in ((0, 10), (10, 30), (40, 120), (160, 120)):
                    self.assertTrue(guard.reserve(b, now))
                    guard.failed(b, now)
                    self.assertEqual(b["due"], now + delay)
                    self.assertFalse(guard.reserve(b, b["due"] - 1))
                guard.BUDGET.write_text(json.dumps(b))
                guard.BUDGET.chmod(0o600)
                self.assertFalse(guard.reserve(guard.budget(version, "boot"), 999))
                self.assertEqual(guard.budget(version, "new")["attempts"], 0)
                guard.quarantine(version, "boot")
                guard.quarantine(version, "boot")
                self.assertFalse(guard.disabled(version))
                guard.note_stability(version, b)
                self.assertEqual(guard.isolation(version)["boots"], 0)
                guard.quarantine(version, "next")
                guard.quarantine(version, "new")
                self.assertTrue(guard.disabled(version))
                self.assertFalse(guard.disabled(root / "other-version"))
                guard.DISABLED.touch()
                self.assertTrue(guard.disabled(root / "other-version"))

    def test_lease_socket_closed_on_exit(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            with (
                socket.socket(socket.AF_UNIX) as listener,
                patch.multiple(d, ROOT_UID=os.getuid(), RUN=root),
            ):
                listener.bind(str(root / "backup.sock"))
                listener.listen(1)
                lines = []

                def serve():
                    conn, _ = listener.accept()
                    with conn:
                        conn.settimeout(3)
                        lines.append(conn.recv(128))
                        conn.sendall(b"ready\n")
                        lines.append(conn.recv(128))

                thread = threading.Thread(target=serve)
                thread.start()
                with guard.Lease(dict(protocol=1, phase="idle", pid=os.getpid())) as lease:
                    lease.check()
                thread.join(timeout=5)
                self.assertEqual(lines, [b"maintain\n", b""])

    def test_busy_and_prior_trial_stop_do_not_restart(self):
        for phase in guard.BUSY:
            with self.assertRaises(RuntimeError), guard.Lease(dict(protocol=1, phase=phase)):
                self.fail("admitted while busy")
        with (
            patch.object(guard, "disabled", return_value=False),
            patch.object(guard.gui, "attempt", return_value=None),
            patch.object(d, "gui_identity", return_value=(10, "born", "stock")),
            patch.object(d, "digest", return_value="hash"),
            patch.object(d, "exists", return_value=True),
            patch.object(guard.gui, "start") as start,
        ):
            with self.assertRaisesRegex(RuntimeError, "trial"):
                guard.check_menu(Path("/tmp/release"), {"menu.so": "hash"}, lambda: None, auto=True)
            start.assert_not_called()
