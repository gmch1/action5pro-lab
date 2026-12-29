"""One-time local import on an authorized AC204. No key data leaves the camera."""
import hashlib
import os
from pathlib import Path
import shutil
import tempfile

BASE=Path('/data/ac204-nas')
SOURCE=Path('/blackbox/upgrade/debug-ssh')
# The reviewed AC204 build has password authentication compiled out.
BUILD='e10051b18e8e218bc61cf3570192990892c437e79b7fbbe3e84eb00c94cbf712'


def checked(path):
    info=path.lstat()
    if not path.is_file() or path.is_symlink() or info.st_uid or info.st_mode&0o077 or not 0<info.st_size<=65536:
        raise RuntimeError('unsafe key file')
    return path.read_bytes()


def install():
    if os.geteuid() or 'ro.product.name=qcs8550_ac204' not in Path('/build.prop').read_text().splitlines():
        raise RuntimeError('unsupported camera')
    if BASE.is_symlink() or BASE.stat().st_uid or BASE.stat().st_mode&0o077:
        raise RuntimeError('unsafe install location')
    binary=(SOURCE/'bin/dropbearmulti').read_bytes()
    if hashlib.sha256(binary).hexdigest()!=BUILD:
        raise RuntimeError('unexpected Dropbear build')
    keys=checked(SOURCE/'home-root/.ssh/authorized_keys')
    host=checked(SOURCE/'etc/dropbear_ed25519_host_key')
    if not any(line.startswith(b'ssh-ed25519 ') for line in keys.splitlines()):
        raise RuntimeError('no authorized Ed25519 keys')
    dst=BASE/'ssh'
    if dst.exists():
        raise RuntimeError('already installed; do not overwrite existing keys')
    os.umask(0o077)
    tmp=Path(tempfile.mkdtemp(dir=BASE))
    try:
        (tmp/'home/.ssh').mkdir(parents=True)
        (tmp/'home/.ssh/authorized_keys').write_bytes(keys)
        (tmp/'host').write_bytes(host)
        (tmp/'dropbear').write_bytes(binary)
        (tmp/'dropbear').chmod(0o700)
        (tmp/'scp').symlink_to('dropbear')
        (tmp/'home/.profile').write_text('export PATH=/data/ac204-nas/ssh:/usr/bin:/bin:/usr/sbin:/sbin\n')
        tmp.rename(dst)
    finally:
        if tmp.exists():
            shutil.rmtree(tmp)
    print('SSH controls prepared; service remains off')


if __name__=='__main__':
    install()
