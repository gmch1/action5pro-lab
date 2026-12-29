"""Package only the static entry point and chunks, with stable timestamps."""
from pathlib import Path
from zipfile import ZipFile, ZipInfo, ZIP_DEFLATED
root = Path(__file__).resolve().parent
dist = root / 'out'
archive = root.parent / 'camera-backup/cmd/camerad/site.zip'
with ZipFile(archive.with_suffix('.tmp'), 'w') as z:
    for f in [dist/'index.html', dist/'en.html', *sorted((dist/'_next/static').rglob('*'))]:
        if f.suffix in {'.js', '.css', '.html', '.woff2'}:
            z.writestr(ZipInfo(f.relative_to(dist).as_posix()), f.read_bytes(), ZIP_DEFLATED, compresslevel=9)
archive.with_suffix('.tmp').replace(archive)
print('Embedded web UI:', archive.stat().st_size, 'bytes')
