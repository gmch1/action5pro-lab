"""AC204 host installer. The SSH and USB transports share one device manager."""

import argparse
import hashlib
import json
import os
import re
import secrets
import shlex
import shutil
import subprocess
import sys
import tempfile
import time
import zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
if __package__:
    from . import diagnose as d
else:
    sys.path.insert(0, str(HERE))
    import diagnose as d

ROOT = HERE.parent.parent
STAGE = re.compile(r"/data/ac204-nas/stage\.[a-zA-Z0-9_-]{6,40}")
DIAG = (HERE / "diagnose.py").read_bytes()
PRELUDE = DIAG.rsplit(b"\nif __name__", 1)[0] + b"\n"
PY = "/usr/bin/python3"


def run(argv, data=None, timeout=60, check=True):
    result = subprocess.run(
        argv, input=data, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout
    )
    if check and result.returncode:
        # Avoid echoing full command lines or device data in support reports.
        raise RuntimeError(
            Path(argv[0]).name + " failed: " + result.stderr.decode(errors="replace").strip()[-240:]
        )
    return result


def usb_device(serial):
    """Require a specific *USB* device. Never select a TCP test phone."""
    if serial is None:
        p = run(["adb", "-d", "get-serialno"], check=False)
        d.require(p.returncode == 0, "connect exactly one authorized USB camera or specify --serial")
        serial = p.stdout.decode().strip()
    d.require(
        re.fullmatch("[A-Za-z0-9_-][A-Za-z0-9_.-]{0,127}", serial)
        and serial not in ("unknown", "offline", "unauthorized"),
        "invalid USB serial",
    )
    adb = ["adb", "-s", serial]
    d.require(run(adb + ["get-state"]).stdout.strip() == b"device", "ADB device offline")
    path = run(adb + ["get-devpath"], check=False)
    if path.returncode != 0 or not path.stdout.strip().startswith(b"usb:"):
        only = run(["adb", "-d", "get-serialno"], check=False)
        d.require(
            only.returncode == 0 and only.stdout.decode().strip() == serial,
            "cannot verify USB device; disconnect other USB devices",
        )
    return adb


class Transport:
    def __init__(self, args):
        self.adb = None
        if args.adb:
            d.require(args.port is None, "--port is for SSH only")
            self.adb = usb_device(args.serial)
        else:
            d.require(not args.serial, "--serial requires --adb")
            self.camera = args.camera
            d.require(
                self.camera and re.fullmatch(r"(?:root@)?[a-zA-Z0-9_][a-zA-Z0-9._-]*", self.camera),
                "expected root@camera, IPv4 or SSH alias",
            )
            port = args.port or 22
            d.require(1 <= port <= 65535 and args.port != 0, "invalid SSH port")
            opts = [
                "-oBatchMode=yes",
                "-oStrictHostKeyChecking=yes",
                "-oConnectTimeout=5",
                "-oServerAliveInterval=5",
                "-oServerAliveCountMax=2",
            ]
            self.ssh = ["ssh", *opts, "-p", str(port), self.camera]
            self.scp = ["scp", "-O", *opts, "-P", str(port)]

    def invoke(self, cmd, data=None, timeout=45, check=True):
        prefix = self.adb + ["shell", "-T"] if self.adb else self.ssh
        return run(prefix + [cmd], data, timeout, check)

    def script(self, body, *args, timeout=45):
        p = self.invoke(shlex.join([PY, "-I", "-B", "-", *args]), PRELUDE + body.encode(), timeout)
        return p.stdout.decode().strip()

    def upload(self, source, stage):
        d.require(STAGE.fullmatch(stage), "invalid staging path")
        files = [str(source / name) for name in (*d.FILES, "manifest.json")]
        if self.adb:
            run(self.adb + ["push", *files, stage + "/"], timeout=150)
        else:
            run(self.scp + files + [self.camera + ":" + stage + "/"], timeout=150)

    def report(self, expected="", policy="any", plugin=""):
        p = self.invoke(shlex.join([PY, "-I", "-B", "-", expected, policy, plugin]), DIAG, check=False)
        if p.returncode not in (0, 1) or not p.stdout:
            raise RuntimeError("diagnostics unavailable: check USB/root or SSH host key and public key")
        result = json.loads(p.stdout)
        d.require(
            isinstance(result, dict) and isinstance(result.get("issues"), list), "invalid diagnostics"
        )
        return result


def sources():
    payload = HERE / "payload"
    if payload.exists():
        paths = {name: payload / name for name in d.FILES}
    else:
        paths = {}
        for name in d.FILES:
            choices = [
                folder / name
                for folder in (HERE, ROOT / "camera-backup", ROOT / "camera-gui", ROOT / "artifacts/gui")
                if (folder / name).is_file()
            ]
            d.require(len(choices) == 1, "missing or ambiguous build output: " + name)
            paths[name] = choices[0]
    for name, path in paths.items():
        d.require(path.is_file() and not path.is_symlink(), "invalid payload: " + name)
        if name in ("camerad", "menu.so"):
            with path.open("rb") as f:
                header = f.read(20)
            d.require(
                header[:6] == b"\x7fELF\x02\x01" and header[18:20] == b"\xb7\x00",
                "expected a Linux ARM64 build: " + name,
            )
    raw = json.dumps({n: d.digest(p) for n, p in paths.items()}, sort_keys=True).encode()
    if payload.exists():
        d.require(
            not payload.is_symlink() and (payload / "manifest.json").read_bytes() == raw,
            "package checksum mismatch",
        )
    return paths, raw


def copy_payload(dest, paths, raw):
    for n, path in paths.items():
        shutil.copyfile(path, dest / n)
        (dest / n).chmod(0o700 if n in ("camerad", "menu.so") else 0o600)
    (dest / "manifest.json").write_bytes(raw)


def bundle(dest):
    paths, raw = sources()
    d.require(not os.path.lexists(dest), "output directory exists")
    dest.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=dest.parent) as tmp:
        folder = Path(tmp) / "bundle"
        payload = folder / "payload"
        payload.mkdir(parents=True)
        copy_payload(payload, paths, raw)
        for name in ("push.py", "diagnose.py", "install.sh", "install.ps1", "USB.md"):
            shutil.copyfile(HERE / name, folder / name)
        (folder / "install.sh").chmod(0o755)
        listing = "".join(
            f"{d.digest(p)}  {p.relative_to(folder).as_posix()}\n"
            for p in sorted(folder.rglob("*"))
            if p.is_file()
        )
        (folder / "SHA256SUMS").write_bytes(listing.encode())
        if dest.suffix.lower() == ".zip":
            temp = Path(tmp) / "install.zip"
            with zipfile.ZipFile(temp, "x", compression=zipfile.ZIP_DEFLATED) as z:
                for p in sorted(folder.rglob("*")):
                    if p.is_file():
                        f = zipfile.ZipInfo("Action5Pro-Lab/" + p.relative_to(folder).as_posix())
                        f.create_system = 3
                        f.external_attr = (0o100755 if p.name == "install.sh" else 0o100644) << 16
                        z.writestr(f, p.read_bytes(), compress_type=zipfile.ZIP_DEFLATED)
            os.link(temp, dest)
        else:
            folder.rename(dest)
    return {"result": "packaged", "release": d.release_id(raw)}


# These checks run before copying any files. No shell expansion of a path or
# command read from the camera. Both transports revalidate the chosen device.
PREPARE = """
model()
firmware()
conflicts()
require(not exists(TXN),'unfinished transaction: use --recover')
require(not exists(RUN/'attachment.json'),'panel recovery pending')
require(not exists(RUN/'trial-stopped'),'trial recovery pending')
if exists(BASE):
    private_dir(BASE)
old=current()
if old:
    m=manifest(old)
    info=check_release(old,m)
    require(not info.get('busy') and not info.get('pending') and not info.get('fault'),'worker unavailable')
else:
    require(not exists(UNIT) and boot_kind(HOOK.read_bytes())=='off','unowned install remnants')
import tempfile
BASE.mkdir(mode=0o700,exist_ok=True)
private_dir(BASE)
v=os.statvfs(BASE)
require(v.f_bavail*v.f_frsize>int(sys.argv[1])+(5<<20),'insufficient staging space')
print(tempfile.mkdtemp(prefix='stage.',dir=BASE))
"""
LAUNCH = """
model()
private_dir(BASE)
job,action,policy,stage,expected=sys.argv[1:]
require(re.fullmatch('[a-f0-9]{16}',job),'unexpected job id')
if action=='install' and stage=='-':
    path=current()
    require(path and digest(path/'manifest.json')==expected,'release changed before applying policy')
    manifest(path)
elif action=='install':
    path=Path(stage)
    require(path.parent==BASE and re.fullmatch(r'stage\\.[a-zA-Z0-9_-]{6,40}',path.name),'bad stage')
    private_dir(path)
    for name in (*FILES,'manifest.json'):
        file=path/name
        st=file.lstat()
        require(stat.S_ISREG(st.st_mode) and st.st_uid==0 and st.st_nlink==1,'unexpected staged file')
        file.chmod(0o700 if name in ('camerad','menu.so') else 0o600)
    require(digest(path/'manifest.json')==expected,'wrong package')
    manifest(path,staging=True)
else:
    path=helper()
command('/usr/bin/systemd-run','--quiet','--collect','--unit=ac204-deploy-'+job,
        '--property=UMask=0077','--property=LimitCORE=0',
        '/usr/bin/python3','-I','-B',str(path/'manage.py'),'job',job,action,policy)
print('started')
"""
CLEAN = """
model()
private_dir(BASE)
path=Path(sys.argv[1])
require(path.parent==BASE and re.fullmatch(r'stage\\.[a-zA-Z0-9_-]{6,40}',path.name),'bad stage')
if exists(path):
    private_dir(path)
    files=list(path.iterdir())
    require(all(f.name in (*FILES,'manifest.json') and stat.S_ISREG(f.lstat().st_mode) for f in files),'foreign files')
    for f in files:
        f.unlink()
    path.rmdir()
"""


def operate(transport, action, policy, package=None, *, reuse=False):
    job = secrets.token_hex(8)
    stage = expected = "-"
    if reuse:
        expected = hashlib.sha256(package[1]).hexdigest()
    elif package:
        paths, raw = package
        total = sum(p.stat().st_size for p in paths.values())
        stage = transport.script(PREPARE, str(total))
        d.require(STAGE.fullmatch(stage), "unexpected staging directory")
        try:
            with tempfile.TemporaryDirectory() as tmp:
                copy_payload(Path(tmp), paths, raw)
                transport.upload(Path(tmp), stage)
        except Exception:
            transport.script(CLEAN, stage)
            raise
        expected = hashlib.sha256(raw).hexdigest()
    print("AC204 job " + job + " (" + action + ")", file=sys.stderr)
    d.require(
        transport.script(LAUNCH, job, action, policy, stage, expected) == "started", "not launched"
    )
    # systemd owns the job across cable/SSH loss. Do not blindly resubmit.
    path = "/run/ac204-nas-ui/deploy-" + job + ".json"
    deadline = time.monotonic() + 200
    while time.monotonic() < deadline:
        time.sleep(0.8)
        p = transport.invoke("if test -f " + path + "; then cat " + path + "; fi", timeout=10)
        if p.stdout.strip():
            result = json.loads(p.stdout)
            if "error" in result:
                raise RuntimeError(
                    str(result["error"]) + ("; --recover required" if result.get("pending") else "")
                )
            transport.invoke("unlink " + path, check=False)
            return result
    raise RuntimeError("completion not confirmed; use --doctor before retrying")


def parse(argv):
    p = argparse.ArgumentParser(description=__doc__)
    target = p.add_mutually_exclusive_group(required=True)
    target.add_argument("--camera", help="root@camera or trusted SSH alias")
    target.add_argument("--adb", action="store_true", help="use authorized USB ADB")
    target.add_argument(
        "--bundle", type=Path, help="create a portable installer in a new folder or .zip"
    )
    p.add_argument("--serial", help="select a specific USB device")
    p.add_argument("--port", type=int)
    p.add_argument("--json", action="store_true", help="emit machine-readable results")
    operations = p.add_mutually_exclusive_group()
    for flag in ("doctor", "check", "plan", "rollback", "uninstall", "repair", "recover"):
        operations.add_argument("--" + flag, dest="action", action="store_const", const=flag)
    p.set_defaults(action="install")
    boot = p.add_mutually_exclusive_group()
    boot.add_argument("--boot", action="store_const", dest="boot", const="on")
    boot.add_argument("--no-boot", action="store_const", dest="boot", const="off")
    args = p.parse_args(argv)
    if args.bundle and (args.serial or args.port or args.boot or args.action != "install"):
        p.error("bundle creation is local only")
    if args.boot and args.action not in ("install", "check", "plan"):
        p.error("boot policy applies to deployment or inspection")
    return args


def forecast(report, expected):
    """Advisory, read-only. The on-device transaction repeats all gates."""
    diff = {"release mismatch", "boot policy mismatch"}
    if report.get("panel") == "stock":
        diff.add("unexpected panel state")
    if report.get("quarantined") is True and report.get("installed") != expected:
        diff.add("menu quarantined")
    # Older installers could leave an intact helper for a different release
    # after a rejected update. A new version replaces it at commit. Missing
    # or modified helpers have their own fatal diagnosis and stay blocked.
    if report.get("installed") and report["installed"] != expected and report.get("disk") == "match":
        diff.add("recovery helper version mismatch")
    problems = [i for i in report["issues"] if i not in diff]
    if problems:
        return "blocked", problems
    if report.get("installed") is None:
        return "first-install", []
    if report.get("installed") == expected and "unexpected panel state" not in report["issues"]:
        return ("boot-only" if "boot policy mismatch" in report["issues"] else "unchanged"), []
    if report.get("worker", {}).get("busy"):
        return "blocked", ["maintenance window busy"]
    if report.get("compatible_menu") is True and report.get("worker", {}).get("protocol") == 1:
        return "backend", []
    if report.get("panel") == "stock" and report.get("disabled") and not report.get("quarantined"):
        return "backend", []
    return "full", []


def main(argv):
    args = parse(argv)
    if args.bundle:
        return bundle(args.bundle)
    t = Transport(args)
    if args.action == "doctor":
        return t.report()
    package = sources() if args.action in ("install", "check", "plan") else None
    reuse = False
    if package:
        expected = d.release_id(package[1])
        report = t.report(expected, args.boot or "any", json.loads(package[1])["menu.so"])
        if args.action == "check":
            return report
        plan, problems = forecast(report, expected)
        if args.action == "plan" or problems:
            report["differences"] = [v for v in report["issues"] if v not in problems]
            report["issues"] = problems
            report["plan"] = plan
            return report
        if plan == "unchanged":
            report["operation"] = {"result": plan, "release": expected, "upload": False}
            return report
        reuse = plan == "boot-only"
    result = operate(t, args.action, args.boot or "keep", package, reuse=reuse)
    if args.action in ("install", "repair", "rollback"):
        expected = d.release_id(package[1]) if package else result.get("release", "")
        report = t.report(expected, args.boot or "any")
        if reuse and result.get("result") == "unchanged":
            result.update(result="boot-only", upload=False)
        report["operation"] = result
        return report
    return result


def describe(report):
    actions = {
        "packaged": "已生成安装包",
        "first-install": "首次安装，需要重新加载后屏",
        "unchanged": "当前版本一致，无需上传或重启",
        "boot-only": "仅调整开机启动设置",
        "full": "更新后台并重新加载后屏",
        "backend": "只更新后台，保留后屏进程",
        "blocked": "未执行变更，请先处理以下问题",
        "restored": "已恢复上一个确认版本",
        "completed": "已完成上一次升级",
        "nothing-pending": "没有待恢复的事务",
        "uninstalled": "已卸载，保留用户配置和备份记录",
        "disabled": "菜单已停用",
        "attached": "菜单已加载",
        "restored-stock": "已恢复原厂界面",
    }
    info = report.get("operation", report)
    lines = []
    if report.get("plan"):
        lines.append("预计操作  " + actions[report["plan"]])
    elif info.get("result"):
        op = info["result"]
        text = actions.get(op, op)
        if op == "unchanged" and "upload" not in info:
            text = "版本与菜单一致"
        lines.append("执行结果  " + text)
    if "installed" in report or info.get("release"):
        lines.append("安装版本  " + str(report.get("installed") or info.get("release") or "未安装"))
    if report.get("requested") and report["requested"] != report.get("installed"):
        lines.append("本地版本  " + report["requested"])
    if "firmware" in report:
        lines.append("固件校验  " + ("匹配" if report["firmware"] == "match" else "未通过"))
        lines.append(
            "开机启动  "
            + {"off": "关闭", "managed": "开启", "legacy": "旧版开启"}.get(report.get("boot"), "待检查")
        )
    if isinstance(report.get("worker"), dict):
        lines.append(
            "后台服务  "
            + (
                "正在验证版本"
                if report["worker"].get("pending")
                else "任务进行中"
                if report["worker"].get("busy")
                else "运行中"
            )
        )
    if "panel" in report:
        lines.append(
            "后屏界面  "
            + {
                "menu": "正式菜单",
                "stock": "原厂界面",
                "trial": "试验版",
                "stale": "版本待核对",
                "absent": "未运行",
            }.get(report["panel"], "未知")
        )
    if isinstance(report.get("guard"), dict):
        state = report["guard"]["state"]
        lines.append(
            "菜单守护  "
            + {
                "healthy": "正常",
                "asleep": "息屏",
                "deploying": "正在交接",
                "observing": "观察中",
                "menu-missing": "菜单缺失，空闲时可执行 --repair",
                "disabled": "已禁用",
                "stalled": "心跳异常",
                "deferred": "等待空闲",
            }.get(state, state)
        )
    if report.get("transaction"):
        lines.append("恢复进度  " + report["transaction"] + "。若安装任务已退出，请运行 --recover")
    if "recovery helper version mismatch" in report.get("differences", []):
        lines.append("恢复脚本  与当前版本不同，更新成功后将一起切换")
    for issue in report.get("issues", []):
        if issue == "recovery helper version mismatch":
            issue = "恢复脚本与当前版本不同。空闲时执行 --repair 并重新检查"
        lines.append("需要检查  " + issue)
    return "\n".join(lines)


if __name__ == "__main__":
    try:
        result = main(sys.argv[1:])
    except (OSError, ValueError, subprocess.SubprocessError, RuntimeError) as exc:
        print("AC204: " + str(exc), file=sys.stderr)
        sys.exit(2)
    print(
        json.dumps(result, sort_keys=True, ensure_ascii=False)
        if "--json" in sys.argv or not sys.stdout.isatty()
        else describe(result)
    )
    sys.exit(1 if result.get("issues") else 0)
