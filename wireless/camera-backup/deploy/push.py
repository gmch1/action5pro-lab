"""Build first. Deploy one release through the already authorized SSH connection."""
import argparse
import sys
import hashlib
import json
from pathlib import Path
import re
import subprocess
import tempfile
from manage import FILES

parser=argparse.ArgumentParser()
parser.add_argument('--check',action='store_true',help='compare the local build with the installed manifest without uploading')
parser.add_argument('--boot',action='store_true',help='also start after reboot')
parser.add_argument('--camera',required=True)
parser.add_argument('--port',type=int,help='SSH port, e.g. 2222 for the on-camera switch')
args=parser.parse_args()
if args.port is not None and not 1<=args.port<=65535:
    parser.error('invalid SSH port')
if args.camera.startswith('-'):
    parser.error('invalid camera address')
root=Path(__file__).resolve().parents[2]
files={}
for name in FILES:
    src=next((p/name for p in (root/'camera-backup/deploy',root/'camera-backup',root/'camera-gui',root/'artifacts/gui') if (p/name).is_file()),None)
    if not src:
        raise SystemExit('Missing '+name)
    files[name]=src
ssh=['ssh','-oBatchMode=yes','-oConnectTimeout=5',*(['-p',str(args.port)] if args.port else []),args.camera]
manifest_bytes=json.dumps({n:hashlib.sha256(p.read_bytes()).hexdigest() for n,p in files.items()},sort_keys=True).encode()
if args.check:
    current=subprocess.check_output([*ssh,'readlink /data/ac204-nas/current'],text=True).strip()
    candidate='release-'+hashlib.sha256(manifest_bytes).hexdigest()[:16]
    print('installed',Path(current).name,'local',candidate,'match',candidate==Path(current).name)
    sys.exit(0)
stage=subprocess.check_output([*ssh,"set -e; grep -qx ro.product.name=qcs8550_ac204 /build.prop; umask 077; mkdir -p /data/ac204-nas; test ! -L /data/ac204-nas; test \"$(stat -c %a /data/ac204-nas)\" = 700; mktemp -d /data/ac204-nas/stage.XXXXXX"],text=True).strip()
if not re.fullmatch('/data/ac204-nas/stage[.][A-Za-z0-9]{6}',stage):
    raise SystemExit('unexpected staging directory')
with tempfile.TemporaryDirectory() as tmp:
    manifest=Path(tmp)/'manifest.json'
    manifest.write_bytes(manifest_bytes)
    subprocess.run(['scp','-O','-oBatchMode=yes',*(['-P',str(args.port)] if args.port else []),*files.values(),manifest,args.camera+':'+stage+'/'],check=True)
    action='enable' if args.boot else 'install'
    subprocess.run([*ssh,f'cd {stage} && chmod 700 camerad && python3 -I -B manage.py {action}'],check=True)
