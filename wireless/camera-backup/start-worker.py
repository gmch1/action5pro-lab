"""Start the transient AC204 worker. Credentials go via SSH stdin and a root-only FIFO."""
import argparse
import getpass
import subprocess
import shlex

parser=argparse.ArgumentParser()
parser.add_argument('--lab',action='store_true')
parser.add_argument('--camera',required=True)
args=parser.parse_args()
if args.camera.startswith('-'):
    parser.error('invalid camera address')
fields=[input(label+': ') for label in ('NAS IPv4','SMB share','Backup folder','Wi-Fi name')]
user=input('SMB user: ')
secret=getpass.getpass('SMB password: ')
if not user or not secret or '\n' in secret or '\r' in secret:
    raise SystemExit('missing or invalid credential')
cmd="""set -eu
cd /run/ac204-nas-ui
test "$(stat -c %a .)" = 700
test ! -e backup.sock
test -x ./camerad
grep -qx ro.product.name=qcs8550_ac204 /build.prop
umask 077
mkfifo auth.pipe
trap 'unlink auth.pipe' EXIT
systemd-run --collect -p WorkingDirectory="$PWD" -p LimitCORE=0 -p UMask=0077 \
    -p TimeoutStopSec=45 --unit=ac204-videos /bin/sh -c 'exec ./camerad ARG < auth.pipe'
timeout 6 sh -c 'cat >auth.pipe'
sleep 1
test -S backup.sock
systemctl is-active ac204-videos
""".replace('ARG','--lab' if args.lab else '')
subprocess.run(['ssh','-T','-oBatchMode=yes',args.camera,'sh -c '+shlex.quote(cmd)],
               check=True,input=('\n'.join(fields+[user,secret])+'\n').encode(),timeout=18)
