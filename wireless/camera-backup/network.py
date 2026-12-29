"""AC204 AP -> temporary station -> AP. Runs only for opted-in profiles.
The single lease under /run survives worker restarts, never a device reboot.
"""
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import time

ROOT = Path('/run/ac204-nas-ui')
LEASE = ROOT/'network'
UNIT = 'dji_network.service'
ORIG = Path('/system/etc/wms_feature.json')
WIFI = Path('/data/misc/wifi')
DROP = Path('/run/systemd/system/dji_network.service.d/81-ac204-nas.conf')
RULE = f'[Service]\nBindReadOnlyPaths={LEASE}/features:{ORIG}\nBindPaths={LEASE}/wifi:{WIFI}\n'
GUARD = 'ac204-nas-restore'
RESOLVER = Path('/var/run/resolv.conf')


def run(*args, timeout=6, check=True):
    return subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                          stdin=subprocess.DEVNULL, check=check, timeout=timeout).stdout


def ctl(*args):
    return run('systemctl', *args, timeout=12).strip()


def mode():
    info = run('iw','dev','wlan0','info', check=False)
    m = re.search(rb'(?m)^\s*type (AP|managed)\s*$',info)
    return m[1].decode() if m else 'off'


def verify_ap():
    if mode()!='AP' or b'inet ' not in run('ip','-4','-o','addr','show','dev','wlan0',check=False):
        return False
    status = run('hostapd_cli','-p','/data/misc/wifi/sockets','-i','wlan0','status',check=False)
    return b'state=ENABLED' in status and bool(run('pidof','udhcpd','dnsmasq',check=False).strip())


def wait_for(predicate, seconds):
    end=time.monotonic()+seconds
    while not predicate():
        if time.monotonic()>=end:
            raise TimeoutError('transition')
        time.sleep(.3)


def check_device():
    if os.geteuid() or 'ro.product.name=qcs8550_ac204' not in Path('/build.prop').read_text().splitlines():
        raise RuntimeError('unsupported device')
    if ROOT.is_symlink() or ROOT.stat().st_uid or ROOT.stat().st_mode&0o077:
        raise RuntimeError('runtime permissions')
    for p,h in ((ORIG,'fffae76ee3286658101f7e73bedbb2655460eabae6d3843fd85ab7b0666c32d4'),
                (Path('/usr/bin/dji_network'),'a6134da5cfa564e6f712fb978fb907f2a2a99509e6abf724acdf4ea147d050aa')):
        if hashlib.sha256(p.read_bytes()).hexdigest()!=h:
            raise RuntimeError('network ABI')


def stage():
    if DROP.exists() or ctl('show',UNIT,'--value','-p','DropInPaths'):
        raise RuntimeError('another network override')
    config=json.loads(ORIG.read_bytes())
    config['common_features']['feature_start_sta_mode']=1
    with tempfile.TemporaryDirectory(dir=ROOT) as tmp:
        p=Path(tmp)
        (p/'features').write_text(json.dumps(config))
        (p/'wifi').mkdir()
        for orig in WIFI.iterdir():
            if orig.is_file() and not orig.is_symlink():
                shutil.copyfile(orig,p/'wifi'/orig.name)
        # No persisted networks in the disposable supplicant profile.
        (p/'wifi/wpa_supplicant.conf').write_text('ctrl_interface=/tmp/wpa_supplicant\nupdate_config=0\nap_scan=1\n')
        os.rename(p,LEASE)


def recover():
    if not LEASE.exists():
        if DROP.exists():
            raise RuntimeError('unowned override')
        return
    for p in (DROP,DROP.with_suffix('.tmp')):
        if p.exists():
            if p.read_text()!=RULE:
                raise RuntimeError('override changed')
            p.unlink()
    reset_static()
    ctl('daemon-reload')
    ctl('restart',UNIT)
    pid=int(ctl('show',UNIT,'--value','-p','MainPID'))
    if not os.path.samefile('/proc/%d/root%s'%(pid,ORIG),ORIG):
        raise RuntimeError('original profile unavailable')
    wait_for(verify_ap,15)
    shutil.rmtree(LEASE)
    run('systemctl','stop',GUARD+'.timer',check=False)


def stop_service():
    # Only a managed in-place deployment may preserve an explicit STA lease.
    # Never suppress recovery of a temporary backup connection.
    if (LEASE/'manual').is_file():
        try:
            data=json.loads(Path('/data/ac204-nas/transaction.json').read_text())
            if (data.get('keep_manual') is True and data.get('action')=='install' and
                    data.get('boot_id')==Path('/proc/sys/kernel/random/boot_id').read_text().strip()):
                return
        except (OSError,ValueError,AttributeError):
            pass
    recover()


def start_station():
    # Do not disconnect another STA or an active Mimo session.
    if mode()!='AP' or run('iw','dev','wlan0','station','dump').strip():
        raise RuntimeError('AP is not free')
    stage()
    run('systemd-run','--collect','--unit='+GUARD,'--on-active=4h5min',
        '/usr/bin/python3','-I','-B',str(ROOT/'network.py'),'recover')
    ctl('is-active',GUARD+'.timer')
    DROP.parent.mkdir(exist_ok=True)
    tmp=DROP.with_suffix('.tmp')
    with tmp.open('x') as out:
        out.write(RULE)
    os.link(tmp,DROP)
    tmp.unlink()
    ctl('daemon-reload')
    ctl('restart',UNIT)
    pid=int(ctl('show',UNIT,'--value','-p','MainPID'))
    if not os.path.samefile('/proc/%d/root%s'%(pid,ORIG),LEASE/'features'):
        raise RuntimeError('profile not active')
    if not os.path.samefile('/proc/%d/root%s'%(pid,WIFI),LEASE/'wifi'):
        raise RuntimeError('wifi files not isolated')
    path=Path('/tmp/wpa_supplicant/wlan0')
    wait_for(path.is_socket,10)


def reset_static():
    conf=LEASE/'static.json'
    if not conf.is_file():
        return
    data=json.loads(conf.read_bytes())
    run('ip','addr','del',data['address'],'dev','wlan0',check=False)
    if data['dns'] and RESOLVER.exists() and RESOLVER.read_text()==data['dns']:
        if data['before'] is None:
            RESOLVER.unlink()
        else:
            RESOLVER.write_text(data['before'])


def static_link(profile):
    address=ipaddress.IPv4Interface(profile['Address'])
    gateway=profile.get('Gateway')
    dns=profile.get('DNS')
    if address.ip in (address.network.network_address,address.network.broadcast_address):
        raise ValueError('invalid address')
    if gateway and ipaddress.IPv4Address(gateway) not in address.network:
        raise ValueError('invalid gateway')
    resolver='nameserver '+str(ipaddress.IPv4Address(dns))+chr(10) if dns else ''
    run('arping','-D','-I','wlan0','-c','2','-w','3',str(address.ip))
    before=RESOLVER.read_text() if RESOLVER.exists() else None
    temp=LEASE/'static.tmp'
    temp.write_text(json.dumps(dict(address=str(address),dns=resolver,before=before)))
    temp.rename(LEASE/'static.json')
    run('ip','addr','add',str(address),'dev','wlan0')
    if gateway:
        run('ip','route','add','default','via',gateway,'dev','wlan0','metric','150')
    if resolver:
        RESOLVER.write_text(resolver)


def join(profile, manual=False):
    ssid=profile['SSID'].encode()
    key=profile['WiFiKey'].encode()
    if not (1<=len(ssid)<=32 and (8<=len(key)<=63 or re.fullmatch(rb'[0-9a-fA-F]{64}',key))):
        raise ValueError('invalid credentials')
    # Standard WPA2 station configuration, never passed via argv or saved.
    psk=key.decode('ascii') if len(key)==64 else hashlib.pbkdf2_hmac('sha1',key,ssid,4096,32).hex()
    start_station()
    path=Path('/tmp/wpa_supplicant/wlan0')
    with socket.socket(socket.AF_UNIX,socket.SOCK_DGRAM) as sock:
        sock.settimeout(2)
        sock.bind(str(LEASE/'ctl'))
        sock.connect(str(path))
        def rpc(msg):
            sock.send(msg.encode())
            return sock.recv(1024).strip()
        index=rpc('ADD_NETWORK')
        if not index.isdigit():
            raise RuntimeError('network unavailable')
        i=index.decode()
        for cmd in [f'SET_NETWORK {i} ssid {ssid.hex()}',f'SET_NETWORK {i} key_mgmt WPA-PSK',
                    f'SET_NETWORK {i} psk {psk}',f'SET_NETWORK {i} scan_ssid 1',
                    *([f'SET_NETWORK {i} freq_list '+ ' '.join(str(f) for f in range(5000,5901,5))] if profile.get('Band')=='5' else []),f'ENABLE_NETWORK {i}']:
            if rpc(cmd)!=b'OK':
                raise RuntimeError('network refused')
        wait_for(lambda:b'wpa_state=COMPLETED' in rpc('STATUS').splitlines(),18)
        if profile.get('Address'):
            static_link(profile)
        else:
            run('udhcpc','-i','wlan0','-n','-q','-t','3','-s','/usr/share/udhcpc/default.script',timeout=14)



    if manual:
        (LEASE/'manual').touch()
        run('systemctl','stop',GUARD+'.timer',check=False)


def hotspot():
    if LEASE.exists():
        recover()
        return
    if verify_ap():
        return
    if mode()=='managed' and b'Connected to' in run('iw','dev','wlan0','link',check=False):
        # Only the known lab client can be taken over. Do not kill arbitrary Wi-Fi users.
        pids=run('pidof','wpa_supplicant',check=False).split()
        if len(pids)!=1:
            raise RuntimeError('not our client')
        proc=Path('/proc')/str(int(pids[0]))
        argv=(proc/'cmdline').read_bytes().split(b'\0')
        if b'wlan0' not in argv or b'/blackbox/upgrade/debug-ssh/etc/wpa-debug.conf' not in argv:
            raise RuntimeError('another STA')
        os.kill(int(pids[0]),15)
        time.sleep(1)
    ctl('restart',UNIT)
    wait_for(verify_ap,15)


def scan():
    if mode()=='managed':
        sys.stdout.buffer.write(run('iw','dev','wlan0','scan',timeout=10))
        return
    if mode()=='AP':
        try:
            data=run('iw','dev','wlan0','scan',timeout=10)
            if b'BSS ' in data:
                sys.stdout.buffer.write(data)
                return
        except (subprocess.CalledProcessError,subprocess.TimeoutExpired):
            pass
    if LEASE.exists():
        raise RuntimeError('lease busy')
    try:
        start_station()
        data=run('iw','dev','wlan0','scan',timeout=10)
    finally:
        recover()
    sys.stdout.buffer.write(data)


if __name__=='__main__':
    import ctypes
    os.umask(0o077)
    check_device()
    with (ROOT/'network.lock').open('a') as lock:
        if ctypes.CDLL(None).flock(lock.fileno(),2)!=0:
            raise RuntimeError("network lock")
        if sys.argv[1:] == ['join']:
            join(json.load(sys.stdin))
        elif sys.argv[1:] == ['manual']:
            join(json.load(sys.stdin),True)
        elif sys.argv[1:] == ['ap']:
            hotspot()
        elif sys.argv[1:] == ['scan']:
            scan()
        elif sys.argv[1:] == ['stop']:
            stop_service()
        elif sys.argv[1:] == ['recover']:
            recover()
        else:
            raise SystemExit(2)
