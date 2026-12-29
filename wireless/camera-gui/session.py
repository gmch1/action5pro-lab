"""One-boot rear GUI experiment on the verified AC204 build only."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import time

ROOT = Path('/run/ac204-nas-ui')
CONFIG = Path('/etc/disp0_plugins_config.json')
GUI = Path('/usr/bin/dji_gui_on_disp0')
IMAGE = Path('/usr/lib/libgui_image_loader.so')
DROP = Path('/run/systemd/system/gui.service.d/80-nas-ui.conf')
RULE = f'[Service]\nBindReadOnlyPaths={ROOT}/plugins.json:{CONFIG}\n'
TIMER = 'nas-ui-rollback'
HASHES = {GUI:'30eb933b1c2315984e150885124d277c13c1cef3194ba6c08cb3d4d1f6656db1',
          IMAGE:'4774cc379c3cdbcc11242b7bde1b7490f3061c11c09ed79f05e2f0afd7c53c82',
          CONFIG:'b196b2bd7415a2c4a4970a9292aac7e3b5b01e7f822aad4098aceed2ba6a41cf'}


def require(test, message):
    if not test:
        raise RuntimeError(message)


def ctl(*args):
    return subprocess.check_output(['systemctl', *args], timeout=15, text=True).strip()


def pid():
    return int(ctl('show', 'gui.service', '-p', 'MainPID', '--value'))


def busy():
    for fd in Path('/proc').glob('[0-9]*/fd/*'):
        try:
            target = os.readlink(fd)
            if target.startswith('/mnt/media_rw/') and '/DCIM/' in target:
                return True
        except FileNotFoundError:
            continue
    return False


def check():
    require('ro.product.name=qcs8550_ac204' in Path('/build.prop').read_text().splitlines(), 'model')
    for path, digest in HASHES.items():
        require(hashlib.sha256(path.read_bytes()).hexdigest() == digest, path.name)
    require(not ctl('show','gui.service','-p','DropInPaths','--value'), 'other GUI override')
    require(not busy(), 'media active')
    require(int(Path('/sys/class/power_supply/battery/capacity').read_text()) >= 40, 'battery')
    require(pid() and Path(f'/proc/{pid()}/exe').resolve() == GUI, 'rear service')


def config(raw, library):
    data=json.loads(raw)
    slots=[x for x in data['plugins_configs'] if x['creator_func_name']=='gui_image_loader_create']
    require(len(slots)==1 and slots[0]['plugin']==str(IMAGE),'loader mismatch')
    slots[0]['plugin']=str(library)
    return json.dumps(data)


def detach():
    if DROP.exists():
        require(DROP.read_text()==RULE, 'not our override')
        DROP.unlink()
    ctl('daemon-reload')
    require(not ctl('show','gui.service','-p','DropInPaths','--value'), 'override remains')


def loaded():
    current = pid()
    if not current:
        return False
    try:
        return str(ROOT)+'/' in Path(f'/proc/{current}/maps').read_text()
    except FileNotFoundError:
        return False


def rollback():
    detach()
    if loaded() or not pid():
        if busy():
            print('Media active, GUI restart deferred')
            return False
        ctl('restart','gui.service')
        time.sleep(2)
    require(pid() and not loaded(),'stock GUI not restored')
    return True


def arm():
    subprocess.run(['systemd-run','--collect','--unit='+TIMER,'--on-active=180s',
                    '--timer-property=AccuracySec=200ms','/usr/bin/python3','-I','-B',
                    str(ROOT/'session.py'),'rollback'],timeout=8,check=True)
    require(ctl('is-active',TIMER+'.timer')=='active','guard')


def start(variant):
    check()
    require(not loaded(),'already loaded')
    lib=ROOT/(variant+'.so')
    require(lib.is_file() and not lib.is_symlink() and lib.stat().st_uid==0,'missing library')
    require(not lib.stat().st_mode & 0o022,'insecure library')
    require(not (ROOT/'plugins.json').is_symlink(), 'invalid staging path')
    (ROOT/'plugins.json').write_text(config(CONFIG.read_text(),lib))
    for name in ('command','status.json'):
        (ROOT/name).unlink(missing_ok=True)
    arm()
    DROP.parent.mkdir(exist_ok=True)
    try:
        with DROP.open('x') as fp:
            fp.write(RULE)
        ctl('daemon-reload')
        require(not busy(), 'media active')
        ctl('restart','gui.service')
        for _ in range(25):
            time.sleep(.4)
            if (ROOT/'status.json').is_file():
                state=json.loads((ROOT/'status.json').read_text())
                if state['root_ready'] and state['callback_ticks']>4 and state['pid']==pid():
                    require(not state['error'] and state['attached'] and loaded(),'callback')
                    print(json.dumps(state))
                    break
        else:
            raise RuntimeError('no heartbeat')
    finally:
        # Any later restart uses the original plugin, even if SSH goes away.
        detach()


if __name__=='__main__':
    os.umask(0o077)
    require(ROOT.is_dir() and not ROOT.is_symlink() and ROOT.stat().st_uid==0
            and ROOT.stat().st_mode & 0o077==0,'private root-owned directory required')
    action=sys.argv[1]
    if action in ('menu','trial'):
        start(action)
    elif action=='rollback':
        if not rollback():
            sys.exit(2)
    elif action=='check':
        check()
        print('baseline OK')
    elif action=='keep':
        check()
        require(loaded() and str(ROOT/'menu.so') in Path(f'/proc/{pid()}/maps').read_text(),'not release')
        state=json.loads((ROOT/'status.json').read_text())
        require(state['pid']==pid() and not state['error'] and state['root_ready'],'GUI unhealthy')
        ctl('stop',TIMER+'.timer')
    else:
        sys.exit('unknown action')
