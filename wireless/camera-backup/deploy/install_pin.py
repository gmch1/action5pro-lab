"""Run in a private staging directory with the two trusted build hashes."""
import hashlib
import os
from pathlib import Path
import shutil
import sys
import tempfile

BASE = Path('/data/ac204-nas/ssh')


def install(sums):
    if os.geteuid() or len(sums) != 2:
        raise RuntimeError('run as root with dropbear and module SHA256 arguments')
    for d in (BASE.parent, BASE, Path.cwd()):
        if d.is_symlink() or d.stat().st_uid or d.stat().st_mode & 0o077:
            raise RuntimeError('unsafe directory')
    target = BASE / 'pin'
    if target.exists() or not (BASE / 'host').is_file():
        raise RuntimeError('requires prepared SSH and no prior PIN installation')
    os.umask(0o077)
    tmp = Path(tempfile.mkdtemp(dir=BASE))
    try:
        for name, digest in zip(('dropbear', 'pam_camera.so'), sums):
            src = Path(name)
            if src.is_symlink() or not src.is_file() or src.stat().st_uid or src.stat().st_mode & 0o022:
                raise RuntimeError('unsafe source')
            data = src.read_bytes()
            if not data or hashlib.sha256(data).hexdigest() != digest:
                raise RuntimeError('build mismatch')
            (tmp / name).write_bytes(data)
            (tmp / name).chmod(0o700)
        (tmp / 'manifest').write_text(' '.join(sums))
        policy = tmp / 'pam.d'
        policy.mkdir()
        for service, module in [('sshd', target / 'pam_camera.so'), ('other', '/lib/security/pam_deny.so')]:
            (policy / service).write_text(f'auth required {module}\naccount required {module}\n')
        tmp.rename(target)
    finally:
        if tmp.exists():
            shutil.rmtree(tmp)


if __name__ == '__main__':
    install(sys.argv[1:])
