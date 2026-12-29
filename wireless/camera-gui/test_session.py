import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import scanout
import session


class SessionTests(unittest.TestCase):
    def setUp(self):
        self.item = dict(
            creator_func_name="gui_image_loader_create",
            plugin=str(session.IMAGE),
            parameter=["image_loader_id=1;"],
        )

    def test_only_image_path_changes(self):
        data = dict(plugins_configs=[{"creator_func_name": "other"}, self.item])
        out = json.loads(session.config(json.dumps(data), "/run/ui.so"))
        self.assertEqual(out["plugins_configs"][1].pop("plugin"), "/run/ui.so")
        self.item.pop("plugin")
        self.assertEqual(out, data)

    def test_foreign_and_duplicate_loaders_rejected(self):
        for items in ([], [self.item, self.item], [dict(self.item, plugin="/other")]):
            with self.assertRaises(RuntimeError):
                session.config(json.dumps(dict(plugins_configs=items)), "/run/ui.so")

    def test_rollback_leaves_foreign_override_alone(self):
        with tempfile.TemporaryDirectory() as folder, patch.object(session, "ctl") as ctl:
            path = Path(folder) / "override.conf"
            path.write_text("different")
            with patch.object(session, "DROP", path), self.assertRaises(RuntimeError):
                session.detach()
            self.assertEqual(path.read_text(), "different")
            ctl.assert_not_called()

    def test_rollback_defers_while_recording(self):
        with (
            patch.object(session, "detach") as detach,
            patch.object(session, "busy", return_value=True),
            patch.object(session, "loaded", return_value=True),
            patch.object(session, "ctl") as ctl,
        ):
            self.assertFalse(session.rollback())
            detach.assert_called_once()
            ctl.assert_not_called()

    def test_portrait_dimensions(self):
        for portrait, size in [(True, (2, 3)), (False, (3, 2))]:
            data = scanout.png_from_bgra(bytes(24), 2, 3, portrait)
            self.assertEqual(
                (int.from_bytes(data[16:20], "big"), int.from_bytes(data[20:24], "big")), size
            )

    def test_short_frame_rejected(self):
        with self.assertRaises(ValueError):
            scanout.packed_pixels(b"", 1600)
        self.assertEqual(scanout.packed_pixels(b"abcd....efgh", 8, 1, 2), b"abcdefgh")


class GuardSafetyTests(unittest.TestCase):
    def test_unrelated_timer_cannot_undo_new_menu(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            with (
                patch.object(session, "ROOT", root),
                patch.object(session, "STATE", root / "state"),
                patch.object(session, "detach") as detach,
                patch.object(session, "ctl") as ctl,
            ):
                active = session.new_attempt("menu")
                session.save_state(active)
                for action in ("expire", "rescue", "defer"):
                    session.rescue(action, "deadbeefdeadbeef")
                self.assertEqual(session.attempt(), active)
                ctl.assert_not_called()
                detach.assert_not_called()

    def test_rule_ownership(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / "drop"
            path.write_text(session.attempt_rule("a" * 16))
            with patch.object(session, "DROP", path), patch.object(session, "ctl") as ctl:
                with self.assertRaises(RuntimeError):
                    session.detach("b" * 16)
                self.assertTrue(path.exists())
                ctl.assert_not_called()

    def test_rollback_pending_during_media(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            with (
                patch.object(session, "ROOT", root),
                patch.object(session, "STATE", root / "state"),
                patch.object(session, "pid", return_value=51),
                patch.object(session, "loaded", return_value=True),
                patch.object(session, "safe_window", side_effect=RuntimeError("recording")),
                patch.object(session, "detach") as detach,
                patch.object(session, "ctl") as ctl,
            ):
                s = session.new_attempt("trial")
                session.save_state(s)
                self.assertFalse(session.restore(s["token"]))
                self.assertEqual(session.attempt()["phase"], "return")
                detach.assert_called_once_with(s["token"])
                ctl.assert_not_called()

    def test_stale_heartbeat_or_open_menu_is_not_idle(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            with (
                patch.object(session, "ROOT", root),
                patch.object(session, "loaded", return_value=True),
                patch.object(session, "pid", return_value=51),
                patch.object(session.time, "monotonic", return_value=22),
            ):
                base = dict(
                    pid=51,
                    attached=1,
                    root_ready=1,
                    error=0,
                    panel_visible=0,
                    control_found=0,
                    menu_attached=0,
                    callback_ticks=20,
                )
                sample = dict(
                    base, ui_protocol=1, monotonic_ms=21000, preview_idle=1, playback=0, shutting_down=0
                )
                self.assertFalse(session.panel_idle())
                for invalid in (
                    None,
                    [],
                    {},
                    {"pid": 51},
                    {**base, "preview_idle": 1},
                    {**base, "playback": 1},
                ):
                    (root / "status.json").write_text(json.dumps(invalid))
                    self.assertFalse(session.panel_idle())
                (root / "status.json").write_text(json.dumps(base))
                self.assertTrue(session.panel_idle())
                for changes in (
                    {"pid": 52},
                    {"error": 1},
                    {"root_ready": 0},
                    {"monotonic_ms": None},
                    {"monotonic_ms": 23000},
                    {"ui_protocol": 2},
                    {"monotonic_ms": 1000},
                    {"playback": 1},
                    {"control_found": 1},
                    {"shutting_down": 1},
                    {"panel_visible": 1},
                    {},
                ):
                    (root / "status.json").write_text(json.dumps({**sample, **changes}))
                    self.assertEqual(session.panel_idle(), not changes)

    def test_usb_profiles(self):
        adb = {"ffs.adb"}
        camera = adb | {"ffs.bulk", "ffs.bulk1", "ffs.bulk4", "ffs.bulk5"}
        self.assertTrue(session.usb_profile(["configured"], camera))
        self.assertTrue(session.usb_profile(["configured"], adb))
        self.assertTrue(session.usb_profile(["not attached"], set()))
        for endpoint in ("ffs.mtp", "mass_storage.0", "uvc.0", "unknown"):
            self.assertFalse(session.usb_profile(["configured"], camera | {endpoint}))
        for states in ([], ["suspended"], ["configured", "configured"]):
            self.assertFalse(session.usb_profile(states, adb))

    def test_single_owner_lock(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / "lock"
            with session.lock(path):
                with self.assertRaises(RuntimeError), session.lock(path):
                    self.fail("nested lock")
            with session.lock(path):
                pass


if __name__ == "__main__":
    unittest.main()
