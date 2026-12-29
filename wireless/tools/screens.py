"""Verify published screenshots, or regenerate only local previews and web pages."""

import argparse
import hashlib
import json
import os
import re
import shutil
import struct
import subprocess
import sys
import tempfile
from html import escape
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
INDEX = ROOT / "device-evidence/screens.json"
GUI = ROOT / "camera-gui"
WEB = ROOT / "camera-web"
SITE = ROOT / "camera-backup/cmd/camerad/site.zip"
PHONE_TEST = ROOT / "camera-backup/test_phone.py"
PREVIEWS = ("quick", "quick-new", "quick-upload", "quick-setup", "ssh-on", "ssh-off", "target")
PAGES = {
    "pair": "pair",
    "desktop": "console-1440-0",
    "phone": "console-390-0",
    "camera": "console-390-2",
    "media": "console-390-1",
    "settings": "console-390-4",
    "network": "console-390-3",
    "empty": "empty",
}
# The display frame and icons below are stand-ins for the vendor's widgets.
STYLE = """<meta charset="utf-8"><style>
*{box-sizing:border-box}body{margin:0;color:white;font-family:'Noto Sans CJK SC',sans-serif;font-weight:600}
div{position:absolute;display:flex;align-items:center;white-space:pre;overflow:hidden;line-height:1.1}
svg{width:38px;height:38px;fill:none;stroke:white;stroke-width:3;stroke-linecap:round;stroke-linejoin:round}
</style>"""
ICONS = {
    "wifi": '<svg viewBox="0 0 40 40"><path d="M8 32a16 16 0 1 1 24 0 M13 27a10 10 0 1 1 14 0"/><circle cx="20" cy="20" r="2" fill="white"/></svg>',
    "back": '<svg viewBox="0 0 40 40"><path d="M27 4 10 20 27 36"/></svg>',
}


def render_preview(browser, binary, name, dest):
    lines = subprocess.check_output([binary, name], text=True).splitlines()
    quick = name.startswith("quick")
    html = STYLE + ('<body style="background:black">' if quick else '<body style="background:#161616">')
    if quick:
        html += """<div style="top:16px;left:349px;border-radius:50%;width:14px;height:14px;background:white;box-shadow:-44px 0 #333,44px 0 #333"></div>
        <div style="left:320px;top:376px;width:72px;height:8px;border-radius:6px;background:#333"></div>"""
    for line in lines:
        kind, x, y, w, h, color, font, align, label = line.split("\t", 8)
        paint = "background" if kind == "box" else "color"
        side = {"17": "start", "20": "end"}.get(align, "center")
        html += (
            f'<div style="left:{x}px;top:{y}px;width:{w}px;height:{h}px;{paint}:#{color};'
            f'font-size:{font}px;justify-content:{side}">{ICONS.get(kind, escape(label))}</div>'
        )
    page = browser.new_page(viewport={"width": 712, "height": 400})
    page.set_content(html)
    page.evaluate("document.fonts.ready")
    if page.evaluate(
        "Boolean([...document.querySelectorAll('div')].find(el => el.scrollWidth > el.clientWidth + 1))"
    ):
        raise RuntimeError("clipped text in preview: " + name)
    page.screenshot(path=dest)
    page.close()


def web_sources():
    files = [
        WEB / p
        for p in ("styles.css", "next.config.mjs", "pack.py", "package.json", "package-lock.json")
    ]
    for folder in ("components", "pages", "public"):
        files.extend(p for p in (WEB / folder).rglob("*") if p.is_file())
    return files


def generate(tmp):
    from playwright.sync_api import sync_playwright

    env = {**os.environ, "NEXT_TELEMETRY_DISABLED": "1", "ACTION_SCREENSHOTS": str(tmp)}
    # Keep the embedded site and screenshots together. A failed export or
    # browser test must leave the last published set intact.
    web = tmp / WEB.name
    site = tmp / SITE.relative_to(ROOT)
    site.parent.mkdir(parents=True)
    for src in [*web_sources(), PHONE_TEST]:
        dest = tmp / src.relative_to(ROOT)
        dest.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(src, dest)
    # A symlink to node_modules changes webpack's module IDs and chunk hashes.
    shutil.copytree(WEB / "node_modules", web / "node_modules", symlinks=True)
    subprocess.run(["npm", "run", "build"], cwd=web, env=env, check=True)
    subprocess.run(
        [sys.executable, "-B", "-m", "unittest", "test_phone"],
        cwd=tmp / "camera-backup",
        env=env,
        check=True,
    )
    binary = tmp / "preview"
    subprocess.run(
        [
            os.getenv("CC", "cc"),
            "-std=c11",
            "-Wall",
            "-Wextra",
            "-Werror",
            "-pthread",
            "tools/preview.c",
            "camera-gui/wifi.c",
            "-ldl",
            "-o",
            binary,
        ],
        cwd=ROOT,
        check=True,
    )
    outputs = {WEB / f"screens/{name}.png": tmp / (image + ".png") for name, image in PAGES.items()}
    outputs[SITE] = site
    with sync_playwright() as api:
        browser = api.chromium.launch(executable_path=os.getenv("CHROMIUM"))
        for name in PREVIEWS:
            path = tmp / f"preview-{name}.png"
            render_preview(browser, binary, name, path)
            outputs[GUI / "screens" / path.name] = path
        browser.close()
    return outputs


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def hashes(paths, replacements):
    return {str(p.relative_to(ROOT)): digest(replacements.get(p, p)) for p in sorted(paths)}


def hardware_inputs():
    layout = [
        *GUI.glob("*.inc"),
        *(GUI / name for name in ("ui.c", "gui.h", "wifi.h", "wifi.c", "job.c")),
    ]
    images = [p for p in GUI.glob("screens/*.png") if not p.name.startswith("preview-")]
    return layout, images


def index(replacements):
    layout, hardware = hardware_inputs()
    images = (
        set(GUI.glob("screens/*.png")) | set(WEB.glob("screens/*.png")) | (replacements.keys() - {SITE})
    )
    previews = {GUI / f"screens/preview-{n}.png" for n in PREVIEWS}
    browser = {WEB / f"screens/{n}.png" for n in PAGES}
    if images != previews | browser | set(hardware):
        raise RuntimeError("missing or unexpected screenshots")
    for path in images:
        header = replacements.get(path, path).read_bytes()[:24]
        if len(header) < 24 or header[:8] != b"\x89PNG\r\n\x1a\n":
            raise RuntimeError("invalid PNG: " + path.name)
        expected = (400, 712) if path.name.startswith("portrait-") else (712, 400)
        if path in browser:
            expected = (1440 if path.stem == "desktop" else 390, 900)
        if struct.unpack(">II", header[16:24]) != expected:
            raise RuntimeError("wrong viewport: " + path.name)
    docs = [ROOT.parent / "README.md", ROOT / "README.md", *GUI.glob("*.md"), WEB / "README.md"]
    refs = {
        (doc.parent / m).resolve()
        for doc in docs
        for m in re.findall(r'(?:\]\(|(?:src|href)=")([^"\s)]+\.png)', doc.read_text(encoding="utf-8"))
    }
    if refs != images:
        raise RuntimeError("missing or unreferenced: " + str(sorted(str(p) for p in refs ^ images)))
    return {
        "web": hashes([*web_sources(), SITE, PHONE_TEST, *browser], replacements),
        "preview": hashes(
            [
                *layout,
                GUI / "test_controls.c",
                ROOT / "tools/preview.c",
                Path(__file__).resolve(),
                *previews,
            ],
            replacements,
        ),
        "hardware": hashes([*layout, *hardware], {}),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--write", action="store_true", help="rebuild the web export and render local images"
    )
    parser.add_argument(
        "--accept-hardware",
        action="store_true",
        help="confirm a manual review of the native screenshots",
    )
    args = parser.parse_args()
    old = json.loads(INDEX.read_text()) if INDEX.exists() else {}
    if args.accept_hardware and not args.write:
        parser.error("--accept-hardware requires --write")
    if args.write:
        layout, hardware = hardware_inputs()
        if hashes([*layout, *hardware], {}) != old.get("hardware") and not args.accept_hardware:
            raise SystemExit("Review the real camera screenshots before adding --accept-hardware.")
        with tempfile.TemporaryDirectory() as tmp:
            outputs = generate(Path(tmp))
            current = index(outputs)
            for dest, src in outputs.items():
                if not dest.exists() or digest(dest) != digest(src):
                    shutil.copyfile(src, dest)
            INDEX.write_text(json.dumps(current, indent=2, sort_keys=True) + "\n")
    current = index({})
    if not INDEX.exists() or json.loads(INDEX.read_text()) != current:
        for group, entries in current.items():
            prev = old.get(group, {})
            for key in sorted(set(entries) | set(prev)):
                if entries.get(key) != prev.get(key):
                    print(group, key, "changed")
        raise SystemExit("Screenshot evidence is stale. See camera-gui/SCREENS.md.")
    print("Screenshots and layout sources match the reviewed index.")


if __name__ == "__main__":
    main()
