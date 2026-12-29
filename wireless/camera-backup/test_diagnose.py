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
