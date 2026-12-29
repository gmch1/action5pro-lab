import contextlib
import hashlib
import io
import json
import subprocess
import tempfile
import unittest
import zipfile
from pathlib import Path
from unittest.mock import patch

from deploy import diagnose as d
from deploy import push


def reply(data=b"", code=0):
    return subprocess.CompletedProcess([], code, data, b"")


class TransportTests(unittest.TestCase):
    def test_usb_selects_only_direct_device(self):
        with patch.object(
            push, "run", side_effect=[reply(b"AC204USB\n"), reply(b"device\n"), reply(b"usb:1-2\n")]
        ) as invoke:
            self.assertEqual(push.usb_device(None), ["adb", "-s", "AC204USB"])
            self.assertEqual(invoke.call_args_list[0].args[0], ["adb", "-d", "get-serialno"])
        with patch.object(push, "run", return_value=reply(b"", 1)) as invoke:
            with self.assertRaises(RuntimeError):
                push.usb_device(None)
            self.assertEqual(invoke.call_count, 1)
        with self.assertRaises(RuntimeError):
            push.usb_device("192.0.2.3:5555")
        with patch.object(
            push, "run", side_effect=[reply(b"device"), reply(b"unknown"), reply(b"other")]
        ):
            with self.assertRaises(RuntimeError):
                push.usb_device("emulator-123")

    def test_ssh_port_and_strict_key(self):
        t = push.Transport(push.parse(["--camera", "root@camera", "--port", "2222"]))
        with patch.object(push, "run", return_value=reply()) as invoke:
            t.invoke("true")
            t.upload(Path("/tmp"), "/data/ac204-nas/stage.123456")
            self.assertIn("2222", invoke.call_args_list[0].args[0])
            scp = invoke.call_args_list[1].args[0]
            self.assertIn("-O", scp)
            self.assertIn("-oStrictHostKeyChecking=yes", scp)
            self.assertIn("-oBatchMode=yes", scp)
            self.assertIn("2222", scp)
        for bad in ("-option", "root@cam;exit", "root@camera:22"):
            with self.assertRaises(RuntimeError):
                push.Transport(push.parse(["--camera=" + bad]))

    def test_no_device_mutation_on_check_or_doctor(self):
        with patch.object(
            push.Transport, "invoke", return_value=reply(b'{"issues":["release mismatch"]}', 1)
        ) as invoke:
            with patch.object(push, "sources", return_value=({}, b'{"menu.so":"digest"}')) as sources:
                r = push.main(["--camera", "camera", "--doctor"])
                sources.assert_not_called()
                self.assertTrue(r["issues"])
                r = push.main(["--camera", "camera", "--check"])
                self.assertTrue(r["issues"])
                self.assertEqual(invoke.call_count, 2)
                for call in invoke.call_args_list:
                    self.assertEqual(call.args[1], push.DIAG)

    def test_host_scripts_parse(self):
        for script in (push.PREPARE, push.LAUNCH, push.CLEAN):
            code = push.PRELUDE + script.encode()
            self.assertNotIn(b"if __name__", code)
            compile(code, "remote", "exec")

    def test_fixture_bundle(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            source = folder / "build"
            source.mkdir()
            for n in d.FILES:
                header = b"\x7fELF\x02\x01" + bytes(12) + b"\xb7\x00"
                (source / n).write_bytes(header + n.encode())
            paths = {n: source / n for n in d.FILES}
            manifest = json.dumps({n: d.digest(p) for n, p in paths.items()}, sort_keys=True).encode()
            out = folder / "installer"
            with patch.object(push, "sources", return_value=(paths, manifest)):
                push.bundle(out)
                first, second = folder / "first.zip", folder / "second.zip"
                push.bundle(first)
                push.bundle(second)
                self.assertEqual(first.read_bytes(), second.read_bytes())
                with zipfile.ZipFile(first) as package:
                    self.assertIsNone(package.testzip())
                    self.assertIn("Action5Pro-Lab/payload/menu.so", package.namelist())
                    self.assertNotIn("Action5Pro-Lab/payload/trial.so", package.namelist())
                with self.assertRaises(RuntimeError):
                    push.bundle(out)
            for line in (out / "SHA256SUMS").read_text().splitlines():
                sha, path = line.split("  ")
                self.assertEqual(hashlib.sha256((out / path).read_bytes()).hexdigest(), sha)
            with patch.object(push, "HERE", out):
                self.assertEqual(push.sources()[1], manifest)
                (out / "payload" / "network.py").write_bytes(b"damaged")
                with self.assertRaises(RuntimeError):
                    push.sources()

    def test_usb_and_ssh_share_endpoint_and_bad_stage_rejected(self):
        with patch.object(push, "usb_device", return_value=["adb", "-s", "AC204USB"]):
            t = push.Transport(push.parse(["--adb", "--boot"]))
            with (
                patch.object(t, "script", return_value="/tmp/not-owned"),
                patch.object(t, "upload") as send,
            ):
                with self.assertRaises(RuntimeError):
                    push.operate(t, "install", "on", ({}, b"test"))
                send.assert_not_called()
            with patch.object(push, "run", return_value=reply()) as run:
                t.invoke("true")
                self.assertEqual(run.call_args.args[0], ["adb", "-s", "AC204USB", "shell", "-T", "true"])
        self.assertIsNone(push.parse(["--camera", "camera"]).boot)
        self.assertEqual(push.parse(["--adb", "--no-boot"]).boot, "off")
        with self.assertRaises(SystemExit), contextlib.redirect_stderr(io.StringIO()):
            push.parse(["--adb", "--rollback", "--boot"])

    def test_verified_then_disconnected_no_automatic_resubmit(self):
        t = push.Transport(push.parse(["--camera", "camera"]))
        with (
            patch.object(t, "script", return_value="started") as start,
            patch.object(t, "invoke", side_effect=OSError("disconnected")),
            patch.object(push.time, "sleep"),
            contextlib.redirect_stderr(io.StringIO()),
        ):
            with self.assertRaises(OSError):
                push.operate(t, "repair", "keep")
            self.assertEqual(start.call_count, 1)

    def test_plan_and_identical_version_never_upload(self):
        raw = b'{"menu.so":"digest"}'
        release = d.release_id(raw)
        with patch.object(push, "sources", return_value=({}, raw)), patch.object(push, "operate") as op:
            with patch.object(
                push.Transport,
                "report",
                return_value={"issues": [], "installed": release, "panel": "menu"},
            ):
                result = push.main(["--camera", "camera"])
                self.assertEqual(result["operation"]["result"], "unchanged")
                self.assertFalse(result["operation"]["upload"])
            with patch.object(
                push.Transport,
                "report",
                return_value={
                    "issues": ["release mismatch"],
                    "installed": "old",
                    "compatible_menu": True,
                    "worker": {"protocol": 1},
                },
            ):
                result = push.main(["--camera", "camera", "--plan"])
                self.assertEqual(result["plan"], "backend")
            with patch.object(push.Transport, "report", return_value={"issues": ["firmware mismatch"]}):
                result = push.main(["--camera", "camera"])
                self.assertEqual(result["plan"], "blocked")
            op.assert_not_called()

    def test_only_version_change_can_replace_a_valid_stale_helper(self):
        report = {
            "issues": ["recovery helper version mismatch"],
            "installed": "old",
            "disk": "match",
            "panel": "menu",
            "compatible_menu": True,
            "worker": {"protocol": 1},
        }
        self.assertEqual(push.forecast(report, "old")[0], "blocked")
        self.assertIn("--repair", push.describe(report))
        self.assertEqual(push.forecast(report, "new"), ("backend", []))
        report["issues"] = ["helper: recovery helper mismatch"]
        self.assertEqual(push.forecast(report, "new")[0], "blocked")
