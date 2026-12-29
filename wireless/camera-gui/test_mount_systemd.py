"""Opt-in Linux user-systemd integration. Exercises only disposable dummy units.

AC204_SYSTEMD_TEST=1 python3 -B -m unittest test_mount_systemd
Requires a user manager and unprivileged mount namespaces, never root or a camera.
"""

import json
import os
import shutil
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path

# The dummy config and loader are regular files in an isolated runtime dir.
DUMMY = r"""
import json,mmap,os,time
from pathlib import Path
r=Path(__file__).parent
path=json.loads((r/'factory.json').read_text())['plugins_configs'][0]['plugin']
kind='stock' if path.endswith('/native') else 'candidate'
with (r/'starts').open('a') as f:
    print(kind,os.getpid(),file=f)
if kind=='candidate' and (r/'fail').exists():
    raise SystemExit(1)
with open(path,'rb') as f:
    view=mmap.mmap(f.fileno(),0,access=mmap.ACCESS_READ)
    if kind=='candidate':
        tmp=r/'tmp'
        tmp.write_text(json.dumps(dict(pid=os.getpid(),root_ready=1,callback_ticks=6,error=0,attached=1)))
        tmp.replace(r/'status.json')
    time.sleep(90)
"""
RUNNER = r"""
from pathlib import Path
import sys,os,subprocess,json,time
r=Path(__file__).resolve().parent
sys.path.insert(0,str(r))
import session as s
unit,drop=(r/'paths').read_text().splitlines()
def ctl(*args):
    return subprocess.check_output(['systemctl','--user',*args],timeout=6,text=True).strip()
def schedule(token,action,delay):
    name=unit+'-'+action+'-'+token
    with (r/'timers').open('a') as f:
        print(name,file=f)
    subprocess.run(['systemd-run','--user','--collect','--quiet','--unit='+name,
                    '--on-active='+str(delay)+'s','--timer-property=AccuracySec=100ms',
                    sys.executable,'-I','-B',__file__,action,token],check=True)
def retire(token):
    for action in ['expire','rescue']:
        subprocess.run(['systemctl','--user','stop',unit+'-'+action+'-'+token+'.timer'],
                       stderr=subprocess.DEVNULL)
s.ctl=ctl
s.schedule=schedule
s.retire=retire
s.PANEL=unit+'.service'
s.ROOT=r
s.GUI=Path(sys.executable).resolve()
s.CONFIG=r/'factory.json'
s.IMAGE=r/'native'
s.DROP=Path(drop)
s.STATE=r/'attachment.json'
s.RULE=f'[Service]\nBindReadOnlyPaths={r}/plugins.json:{s.CONFIG}\n'
# The unprivileged user manager cannot read a sibling namespace via
# /proc/PID/root. The dummy itself reports the file it actually opened.
def kind(pid):
    for line in reversed((r/'starts').read_text().splitlines()):
        value,seen=line.split()
        if seen==str(pid):return value
    return 'starting'
s.same_mount=lambda pid,expected:kind(pid)==('stock' if expected==s.CONFIG else 'candidate')
s.loaded=lambda variant=None:kind(s.pid())=='candidate'
s.running_image=lambda pid:s.GUI
s.awake=lambda:False
s.check=lambda:None
s.busy=lambda:False
s.safe_window=s.safety_sample=lambda:()
if sys.argv[1]=='load':
    s.keep(s.start('menu'))
elif sys.argv[1]=='stock':
    s.stock()
elif sys.argv[1]=='die':
    def kill_after_request(*args):
        v=ctl(*args)
        if args[:2]==('--no-block','restart'):
            os._exit(23)
        return v
    s.ctl=kill_after_request
    s.start('menu')
else:
    s.rescue(*sys.argv[1:])
"""


@unittest.skipUnless(os.environ.get("AC204_SYSTEMD_TEST") == "1", "requires an isolated user manager")
class MountIntegration(unittest.TestCase):
    def test_restart_and_rescue(self):
        self.assertNotEqual(os.geteuid(), 0)
        runtime = Path(os.environ.get("XDG_RUNTIME_DIR", "/run/user/" + str(os.getuid())))
        self.assertEqual(runtime.stat().st_uid, os.getuid())
        units = runtime / "systemd/user"
        units.mkdir(parents=True, exist_ok=True)
        name = "ac204-fixture-" + os.urandom(8).hex()
        service = units / (name + ".service")
        drop = units / (name + ".service.d") / "80-test.conf"

        def ctl(*args, check=True):
            return subprocess.run(
                ["systemctl", "--user", *args], capture_output=True, text=True, check=check, timeout=12
            ).stdout.strip()

        with tempfile.TemporaryDirectory(dir=runtime) as folder:
            root = Path(folder)
            shutil.copyfile(Path(__file__).with_name("session.py"), root / "session.py")
            (root / "paths").write_text(name + "\n" + str(drop))
            (root / "runner.py").write_text(RUNNER)
            (root / "dummy.py").write_text(DUMMY)
            for n in ["native", "menu.so"]:
                (root / n).write_bytes(b"fixture")
            config = json.dumps(
                {
                    "plugins_configs": [
                        dict(creator_func_name="gui_image_loader_create", plugin=str(root / "native"))
                    ]
                }
            )
            (root / "factory.json").write_text(config)

            def run(op):
                return subprocess.run(
                    [sys.executable, "-I", "-B", str(root / "runner.py"), op],
                    timeout=45,
                    capture_output=True,
                    text=True,
                )

            def check_stock():
                self.assertFalse(drop.exists())
                self.assertEqual(ctl("show", service.name, "-p", "Restart", "--value"), "always")
                self.assertEqual(ctl("is-active", service.name), "active")
                self.assertEqual((root / "factory.json").read_text(), config)
                self.assertEqual((root / "starts").read_text().splitlines()[-1].split()[0], "stock")

            with service.open("x") as f:
                f.write(
                    "[Service]\nRestart=always\nRestartSec=100ms\nExecStart="
                    + sys.executable
                    + " -I -B "
                    + str(root / "dummy.py")
                    + "\n"
                )
            try:
                ctl("daemon-reload")
                ctl("start", service.name)
                time.sleep(0.5)
                check_stock()
                result = run("load")
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertFalse(drop.exists())
                self.assertEqual(ctl("show", service.name, "-p", "Restart", "--value"), "always")
                self.assertIn("candidate", (root / "starts").read_text())
                result = run("stock")
                self.assertEqual(result.returncode, 0, result.stderr)
                check_stock()
                (root / "fail").touch()
                result = run("load")
                self.assertNotEqual(result.returncode, 0)
                check_stock()
                self.assertEqual((root / "starts").read_text().count("candidate"), 2)
                result = run("die")
                self.assertEqual(result.returncode, 23, result.stderr)
                end = time.monotonic() + 28
                while time.monotonic() < end and (
                    drop.exists() or ctl("is-active", service.name, check=False) != "active"
                ):
                    time.sleep(0.25)
                time.sleep(4)
                check_stock()
                self.assertFalse((root / "attachment.json").exists())
                self.assertEqual((root / "starts").read_text().count("candidate"), 3)
            finally:
                if (root / "timers").exists():
                    for timer in (root / "timers").read_text().splitlines():
                        ctl("stop", timer + ".timer", timer + ".service", check=False)
                ctl("stop", service.name, check=False)
                drop.unlink(missing_ok=True)
                if drop.parent.is_dir():
                    drop.parent.rmdir()
                service.unlink()
                ctl("daemon-reload")
