import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import probe


class ProbeTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.write("build.prop", "ro.product.name=qcs8550_ac204\nserial=PRIVATE")

    def write(self, path, text):
        path = self.root / path
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)
        return path

    @staticmethod
    def iw(*args):
        if args[-1] == "info":
            return "Interface wlan0\n  ssid PRIVATE\n  type managed\n"
        if args[-1] == "link":
            return "Connected to 00:01:02:03:04:05 (on wlan0)\n SSID: PRIVATE\n"
        return "2: wlan0 inet 192.168.1.42/24 scope global"

    def test_model_check_precedes_observation(self):
        self.write("build.prop", "ro.product.name=qcs8550_ac204_other")
        with self.assertRaises(SystemExit):
            next(probe.observe(self.root, self.fail, 1, 1, False))

    def test_modes_and_unknowns(self):
        self.assertEqual(probe.wifi(self.iw), dict(mode="managed", associated=True, has_global_ipv4=True))
        ap = probe.wifi(lambda *a: "type AP" if a[-1] == "info" else self.iw(*a))
        self.assertEqual(ap, dict(mode="AP", associated=None, has_global_ipv4=True))
        offline = probe.wifi(lambda *a: {"info": "type managed", "link": "Not connected."}.get(a[-1], ""))
        self.assertEqual(offline, dict(mode="managed", associated=False, has_global_ipv4=False))
        self.assertEqual(set(probe.wifi(lambda *a: None).values()), {None})
        with patch("subprocess.run", side_effect=subprocess.TimeoutExpired("iw", 2)):
            self.assertIsNone(probe.query("iw"))

    def test_power(self):
        prefix = "sys/class/power_supply/PRIVATE/"
        self.assertIsNone(probe.supplies(self.root))
        self.write(prefix + "capacity", "5")
        self.write(prefix + "temp", "395")
        for status in ("Charging", "Discharging", "Not charging", "Full", "PRIVATE"):
            self.write(prefix + "status", status)
            bat, = probe.supplies(self.root)
            self.assertEqual(bat["status"], None if status == "PRIVATE" else status)
            self.assertEqual((bat["percent"], bat["temp_raw"], bat["online"]), (5, 395, None))

    def test_storage_and_inventory(self):
        self.write("proc/self/mountinfo", "22 1 8:0 / /mnt/media_rw/emulated rw - ext4 PRIVATE rw")
        dcim = self.root / "mnt/media_rw/emulated/DCIM"
        dcim.mkdir(parents=True)
        result = probe.storage(self.root, False)
        self.assertEqual(result["emulated"], {"mount_listed": True, "dcim": "empty"})
        self.assertEqual(result["sd"], {"mount_listed": False, "dcim": "missing"})
        (dcim / "PRIVATE.MOV").touch()
        (dcim / "a/b/c").mkdir(parents=True)
        (dcim / "a/DJI_20260101120000_0001_D.MP4").touch()
        (dcim / "alias").symlink_to(dcim / "a")
        result = probe.inventory(dcim)
        self.assertEqual(result["counts"], {"0/other/mov": 1, "1/standard/mp4": 1})
        self.assertEqual((result["deeper"], result["status"]), (1, "partial"))
        self.assertEqual(probe.inventory(dcim, limit=1)["status"], "limit")
        with patch("os.scandir", side_effect=PermissionError()):
            self.assertEqual(probe.storage(self.root, True)["sd"]["dcim"], "unreadable")

    def test_stream_and_redaction(self):
        self.write("sys/class/power_supply/PRIVATE/type", "PRIVATE")
        self.write("mnt/media_rw/emulated/DCIM/PRIVATE.PRIVATE", "PRIVATE")
        with patch("time.sleep") as sleep:
            rows = list(probe.observe(self.root, self.iw, 3, 1, False))
        self.assertEqual([row["seq"] for row in rows], [0, 1, 2])
        self.assertEqual(sleep.call_count, 2)
        self.assertNotIn("inventory", json.dumps(rows))
        rows.extend(probe.observe(self.root, self.iw, 1, 1, True))
        for value in ("PRIVATE", "192.168", "00:01:", str(self.root)):
            self.assertNotIn(value, json.dumps(rows))


if __name__ == "__main__":
    unittest.main()
