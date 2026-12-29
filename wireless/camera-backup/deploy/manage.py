"""Versioned installation for one known AC204 build. Never modify vendor GUI files."""
from pathlib import Path
import hashlib
import json
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import time

BASE = Path('/data/ac204-nas')
RUN = Path('/run/ac204-nas-ui')
APP = BASE/'current'
UNIT = Path('/etc/systemd/system/ac204-nas.service')
HOOK = Path('/etc/init.post_boot.sh')
SELF = Path(__file__).resolve().parent
RUNTIME = ('camera_state.py','power.py','session.py','menu.so','network.py')
FILES = RUNTIME + ('camerad','manage.py','ac204-nas.service','LICENSE.AlliotTech')
BLOCK = b"""
# >>> AC204 NAS managed boot >>>
(systemctl daemon-reload && systemctl --no-block start ac204-nas.service) || :
# <<< AC204 NAS managed boot <<<
"""


def require(value, reason):
    if not value:
        raise RuntimeError(reason)


def run(*args, check=True, timeout=35):
    return subprocess.run(args, stdout=subprocess.PIPE, check=check, timeout=timeout).stdout.strip()


def ctl(*args, **kw):
    return run('systemctl',*args,**kw)


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def baseline(path):
    require(path.is_dir() and not path.is_symlink() and path.stat().st_uid==0 and
            not path.stat().st_mode & 0o077, 'directory permissions')


def atomic(path,content,mode=0o600):
    fd,name=tempfile.mkstemp(dir=path.parent)
    try:
        with os.fdopen(fd,'wb') as f:
            os.fchmod(fd,mode)
            f.write(content)
            f.flush()
            os.fsync(fd)
        os.replace(name,path)
        d=os.open(path.parent,os.O_DIRECTORY)
        try:
            os.fsync(d)
        finally:
            os.close(d)
    finally:
        Path(name).unlink(missing_ok=True)


def boot(data,enable):
    require(data.count(BLOCK)<=1,'duplicate boot block')
    plain=data.replace(BLOCK,b'')
    require(b'AC204 NAS managed boot' not in plain,'foreign boot edits')
    return plain+BLOCK if enable else plain


def set_boot(enable):
    require(HOOK.is_file() and not HOOK.is_symlink(),'boot hook missing')
    before=HOOK.read_bytes()
    after=boot(before,enable)
    if after!=before:
        run('sh','-n',str(HOOK))
        atomic(HOOK,after,HOOK.stat().st_mode&0o777)
        try:
            run('sh','-n',str(HOOK))
        except Exception:
            atomic(HOOK,before,HOOK.stat().st_mode&0o777)
            raise


def verify(release):
    baseline(release)
    manifest=json.loads((release/'manifest.json').read_text())
    require(set(manifest)==set(FILES),'bad manifest')
    for name in FILES:
        f=release/name
        require(not f.is_symlink() and digest(f)==manifest[name],name)
    require(digest(Path('/usr/bin/dji_gui_on_disp0'))=='30eb933b1c2315984e150885124d277c13c1cef3194ba6c08cb3d4d1f6656db1','firmware changed')
    require(digest(Path('/etc/disp0_plugins_config.json'))=='b196b2bd7415a2c4a4970a9292aac7e3b5b01e7f822aad4098aceed2ba6a41cf','GUI config changed')


def stage():
    verify(APP.resolve())
    RUN.mkdir(mode=0o700,exist_ok=True)
    baseline(RUN)
    for name in RUNTIME:
        atomic(RUN/name,(APP/name).read_bytes(),0o700 if name=='menu.so' else 0o600)
    (RUN/'pair').unlink(missing_ok=True)


def gui(action):
    return run('/usr/bin/python3','-I','-B',str(RUN/'session.py'),action)


def active_gui():
    pid=int(ctl('show','gui','--value','-p','MainPID'))
    return bool(pid and str(RUN)+'/' in Path(f'/proc/{pid}/maps').read_text())


def status():
    with socket.socket(socket.AF_UNIX) as peer:
        peer.settimeout(2)
        peer.connect(str(RUN/'backup.sock'))
        peer.sendall(b'status\n')
        response=peer.recv(128).split()
        require(len(response)==6 and response[0]==b'v1','backend protocol')
        return response[1].decode()


def panel():
    if active_gui():
        return
    status()
    gui('check')
    state=run('/usr/bin/python3','-I','-B',str(RUN/'camera_state.py'))
    require(b'"state": [3, 0]' in state,'camera busy')
    try:
        gui('menu')
        a=json.loads((RUN/'status.json').read_text())
        retire=Path('/sys/class/drm/sde-crtc-0/retire_frame_event')
        first=retire.read_text()
        time.sleep(2)
        b=json.loads((RUN/'status.json').read_text())
        require(b['pid']==a['pid'] and b['callback_ticks']>a['callback_ticks'] and
                retire.read_text()!=first and not b['error'],'display inactive')
        gui('keep')
    except Exception:
        gui('rollback')
        raise


def link(release):
    temp=BASE/'.next'
    temp.unlink(missing_ok=True)
    temp.symlink_to(release)
    os.replace(temp,APP)


def idle():
    if (RUN/'backup.sock').exists():
        require(status() not in ('connecting','scan','upload','verify','recheck','restoring','stopping','pairing','countdown','validating','powerdown'),'backup busy')
    if (RUN/'session.py').exists():
        gui('check')


def retire_guard():
    # A trial's timer may outlive rollback. Never disarm a still-loaded overlay.
    timer='nas-ui-rollback.timer'
    if ctl('is-active',timer,check=False) not in (b'active',b'activating'):
        return
    require(not active_gui(),'GUI still loaded')
    command=ctl('show','nas-ui-rollback.service','-p','ExecStart','--value')
    require(b'argv[]=/usr/bin/python3 -I -B /run/ac204-nas-ui/session.py rollback ;' in command,
            'unrecognized rollback timer')
    ctl('stop',timer)


def stop_worker(keep_manual):
    # The normal stop hook restores the AP. During an in-place upgrade it
    # would cut the very SSH connection being used for deployment.
    if not keep_manual:
        ctl('stop',UNIT.name,timeout=100)
        return
    drop=Path('/run/systemd/system')/(UNIT.name+'.d')/'91-ac204-upgrade.conf'
    drop.parent.mkdir(exist_ok=True)
    with drop.open('x') as f:
        f.write('[Service]\nExecStopPost=\n')
    try:
        ctl('daemon-reload')
        require(not ctl('show',UNIT.name,'-p','ExecStopPost','--value'),'unexpected stop hook')
        ctl('stop',UNIT.name,timeout=100)
    finally:
        drop.unlink()
        ctl('daemon-reload')


def stop(keep_manual=False):
    for name in ('ac204-nas-panel.timer','ac204-nas-panel.service'):
        if ctl('is-active',name,check=False) in (b'active',b'activating'):
            ctl('stop',name)
    if active_gui():
        gui('rollback')
    retire_guard()
    if UNIT.exists():
        stop_worker(keep_manual)
    if ctl('is-active','ac204-videos',check=False)==b'active':
        ctl('stop','ac204-videos',timeout=100)
    require(not (RUN/'network').exists() or keep_manual and (RUN/'network/manual').is_file(),'network recovery pending')


def install(enable):
    verify(SELF)
    idle()
    old=APP.resolve() if APP.is_symlink() else None
    if old:
        verify(old)
    if UNIT.exists():
        require(old and UNIT.read_bytes()==(old/UNIT.name).read_bytes(),'foreign system unit')
    require(not APP.exists() or old,'unexpected install path')
    release=BASE/('release-'+digest(SELF/'manifest.json')[:16])
    if not release.exists():
        os.rename(SELF,release)
    verify(release)
    if SELF.parent==BASE and SELF.name.startswith('stage.') and SELF.exists():
        for name in (*FILES,'manifest.json'):
            (SELF/name).unlink()
        SELF.rmdir()
    prior=HOOK.read_bytes()
    keep_manual=bool(old and (RUN/'network/manual').is_file())
    stop(keep_manual)
    try:
        link(release)
        atomic(UNIT,(release/UNIT.name).read_bytes(),0o644)
        ctl('daemon-reload')
        ctl('start',UNIT.name)
        for _ in range(40):
            if (RUN/'backup.sock').is_socket():
                break
            time.sleep(.25)
        print('backend',status())
        ctl('stop','ac204-nas-panel.timer',check=False)
        panel()
        set_boot(enable)
        if old and old!=release:
            atomic(BASE/'previous',old.name.encode())
        print('active',release.name,'boot',enable)
        # Limit on-device space use, retaining only verified managed releases.
        for older in BASE.glob('release-*'):
            if older in (old,release) or older.is_symlink():
                continue
            if (BASE/'previous').is_file() and older.name==(BASE/'previous').read_text():
                continue
            try:
                verify(older)
                if set(f.name for f in older.iterdir())==set(FILES)|{'manifest.json'}:
                    shutil.rmtree(older)
            except (OSError,ValueError,RuntimeError):
                print('retained unrecognized release')
    except Exception:
        ctl('stop','ac204-nas-panel.timer',check=False)
        stop_worker(keep_manual)
        if active_gui():
            gui('rollback')
        if HOOK.read_bytes()!=prior and HOOK.read_bytes()==boot(prior,enable):
            atomic(HOOK,prior,HOOK.stat().st_mode&0o777)
        if old:
            link(old)
            atomic(UNIT,(old/UNIT.name).read_bytes(),0o644)
        else:
            APP.unlink(missing_ok=True)
            UNIT.unlink(missing_ok=True)
        ctl('daemon-reload')
        if old:
            ctl('start',UNIT.name)
        raise


def uninstall():
    idle()
    verify(APP.resolve())
    require(UNIT.read_bytes()==(APP/UNIT.name).read_bytes(),'modified unit')
    set_boot(False)
    stop()
    UNIT.unlink()
    ctl('daemon-reload')
    APP.unlink()
    for old in BASE.glob('release-*'):
        if old.is_dir() and not old.is_symlink():
            verify(old)
            for name in (*FILES,'manifest.json'):
                (old/name).unlink()
            old.rmdir()
    (BASE/'previous').unlink(missing_ok=True)
    for name in (*RUNTIME,'status.json','plugins.json','network.lock','pair','camerad'):
        (RUN/name).unlink(missing_ok=True)
    print('Uninstalled. NAS profile and task state retained.')


if __name__=='__main__':
    os.umask(0o077)
    require(os.geteuid()==0 and 'ro.product.name=qcs8550_ac204' in Path('/build.prop').read_text().splitlines(),'unsupported device')
    baseline(BASE)
    operation=sys.argv[1]
    if operation=='stage':
        stage()
    elif operation=='panel':
        panel()
    elif operation in ('install','enable'):
        install(operation=='enable')
    elif operation=='rollback':
        prev=(BASE/'previous').read_text()
        require(prev.startswith('release-') and Path(prev).name==prev,'invalid release')
        SELF=BASE/prev
        install(BLOCK in HOOK.read_bytes())
    elif operation=='uninstall':
        uninstall()
    else:
        sys.exit('unknown operation')
