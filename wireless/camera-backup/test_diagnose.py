import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from deploy import diagnose as d


class Diagnostics(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        fake = patch.multiple(
            d,
            BASE=self.root,
            APP=self.root / "current",
            UNIT=self.root / "ac204-nas.service",
            HOOK=self.root / "boot",
            DROP=self.root / "gui.conf",
            UPGRADE_DROP=self.root / "upgrade.conf",
        )
        fake.start()
        self.addCleanup(fake.stop)

    def test_current_is_a_direct_private_release(self):
        self.assertIsNone(d.current())
        d.APP.symlink_to("../foreign")
        with self.assertRaises(RuntimeError):
            d.current()
        d.APP.unlink()
        path = self.root / "release-0123456789abcdef"
        path.symlink_to("/tmp")
        d.APP.symlink_to(path)
        with self.assertRaises(RuntimeError):
            d.current()

    def test_malformed_or_newer_heartbeat_never_falls_back_to_legacy(self):
        path = self.root / "status.json"
        legacy = dict(pid=7, attached=1, root_ready=1, error=0, callback_ticks=81)
        current = dict(legacy, ui_protocol=1, monotonic_ms=11900, completed_ticks=80, scan_ticks=39)
        with (
            patch.multiple(d, RUN=self.root, ROOT_UID=os.geteuid()),
            patch.object(d.time, "monotonic", return_value=12),
        ):
            for sample, ticks in ((legacy, 81), (current, 39)):
                path.write_text(json.dumps(sample))
                self.assertEqual(d.frame(7), ticks)
            for patch_data in (
                {"ui_protocol": 2},
                {"ui_protocol": None},
                {"scan_ticks": None},
                {"completed_ticks": "80"},
                {"monotonic_ms": 12001},
                {"monotonic_ms": None},
            ):
                path.write_text(json.dumps({**current, **patch_data}))
                with self.subTest(patch_data=patch_data), self.assertRaises(RuntimeError):
                    d.frame(7)
            del current["ui_protocol"]
            path.write_text(json.dumps(current))
            with self.assertRaises(RuntimeError):
                d.frame(7)

    def test_exact_live_identity(self):
        image = self.root / "menu.so"
        image.write_bytes(b"old")
        st = image.stat()
        row = f"0000-1000 r-xp 0 {os.major(st.st_dev):02x}:{os.minor(st.st_dev):02x} {st.st_ino} {image}"
        self.assertEqual(d.mapped_library(row, self.root), "menu")
        self.assertEqual(d.mapped_library(row + " (deleted)", self.root), "stale")
        self.assertEqual(d.mapped_library(row.replace("menu.so", "trial.so"), self.root), "trial")
        self.assertEqual(d.mapped_library(row.replace("menu.so", "arbitrary"), self.root), "unknown")
        self.assertEqual(d.mapped_library("", self.root), "stock")
        other = self.root / "other"
        other.write_bytes(b"new")
        other.replace(image)
        self.assertEqual(d.mapped_library(row, self.root), "stale")

    def test_conflicts_before_mutation(self):
        d.HOOK.write_bytes(b"#!/bin/sh\n")
        with (
            patch.object(d, "regular"),
            patch.object(
                d,
                "props",
                side_effect=[
                    {"LoadState": "loaded", "FragmentPath": "/etc/systemd/system/gui.service"},
                    {"LoadState": "not-found"},
                ],
            ),
        ):
            d.conflicts()
            for block in (b"# AC204 NAS managed boot", b"action-control.service", d.BLOCK + d.BLOCK):
                d.HOOK.write_bytes(block)
                with self.assertRaises(RuntimeError):
                    d.conflicts()
                self.assertEqual(d.HOOK.read_bytes(), block)

    def test_stock_and_installed_reports(self):
        d.HOOK.write_bytes(d.OLD_BLOCK)
        rel = self.root / "release-0123456789abcdef"
        d.APP.symlink_to(rel)
        with (
            patch.object(d, "model"),
            patch.object(d, "firmware", return_value=None),
            patch.object(d, "private_dir", return_value=None),
            patch.object(d, "conflicts", return_value=None),
            patch.object(d, "ctl", return_value=b"inactive"),
            patch.object(d, "gui_identity", return_value=(3, "73", "menu")),
            patch.object(d, "manifest", return_value={"menu.so": "abc"}),
            patch.object(
                d, "check_release", return_value={"pid": 1, "phase": "idle", "secret": "hidden"}
            ),
            patch.object(d, "confirm_panel", return_value=None),
        ):
            good = d.inspect(rel.name, "on")
            self.assertFalse(good["issues"])
            self.assertNotIn("hidden", json.dumps(good))
            bad = d.inspect("release-aaaaaaaaaaaaaaaa", "off")
            self.assertIn("release mismatch", bad["issues"])
            self.assertIn("boot policy mismatch", bad["issues"])
            with patch.object(d, "gui_identity", return_value=(3, "74", "trial")):
                self.assertIn("unexpected panel state", d.inspect()["issues"])
            with patch.object(d, "check_release", return_value={"phase": "restore_failed"}):
                self.assertIn("backend recovery required", d.inspect()["issues"])
