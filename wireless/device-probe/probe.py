"""Read-only Action 5 Pro observations. Emit only allowlisted values as JSONL."""
import argparse
from collections import Counter
import json
import os
from pathlib import Path
import re
import subprocess
import time

MODEL = "qcs8550_ac204"
STORES = ("emulated", "sd")
EXTENSIONS = {"mp4", "mov", "osv", "jpg", "dng", "lrf", "wav"}
ENTRY_LIMIT = 10000


def read(path):
    try:
        return path.read_text(encoding="utf-8", errors="replace").strip()
    except OSError:
        return None


def is_camera(root):
    return ("ro.product.name=" + MODEL) in (read(root / "build.prop") or "").splitlines()


def number(path):
    value = read(path) or ""
    return int(value) if re.fullmatch(r"-?\d{1,9}", value) else None


def query(*args):
    try:
        result = subprocess.run(args, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                                stderr=subprocess.DEVNULL, timeout=2, check=True)
    except (OSError, subprocess.SubprocessError):
        return None
    return result.stdout.decode("utf-8", errors="replace")


def wifi(run):
    # Never emit command output. It may contain network names and addresses.
    info = run("/usr/sbin/iw", "dev", "wlan0", "info") or ""
    mode = re.search(r"(?m)^[ \t]*type[ \t]+(AP|managed)[ \t]*$", info)
    mode = mode.group(1) if mode else None
    associated = None
    if mode == "managed":
        link = (run("/usr/sbin/iw", "dev", "wlan0", "link") or "").strip()
        if link.startswith("Connected to "):
            associated = True
        elif link.startswith("Not connected"):
            associated = False
    addr = run("/sbin/ip", "-4", "-o", "addr", "show", "dev", "wlan0", "scope", "global")
    ipv4 = None
    if addr is not None:
        if not addr.strip():
            ipv4 = False
        elif re.search(r"\binet [0-9.]+/\d+", addr):
            ipv4 = True
    return {"mode": mode, "associated": associated, "has_global_ipv4": ipv4}


def supplies(root):
    try:
        paths = sorted((root / "sys/class/power_supply").iterdir())
    except OSError:
        return None
    rows = []
    for path in paths:
        kind = read(path / "type")
        status = read(path / "status")
        pct = number(path / "capacity")
        online = number(path / "online")
        rows.append({
            "kind": kind if kind in {"Battery", "USB", "USB_C", "USB_PD", "Mains"} else None,
            "status": status if status in {"Charging", "Discharging", "Not charging", "Full"} else None,
            "percent": pct if pct is not None and 0 <= pct <= 100 else None,
            "online": bool(online) if online in (0, 1) else None,
            "temp_raw": number(path / "temp"),
        })
    return rows


def inventory(dcim, limit=ENTRY_LIMIT):
    # One bounded pass, no file contents. Other names and deeper folders are
    # counted explicitly to expose any mismatch with the assumed media layout.
    pending = [(dcim, 0)]
    counts = Counter()
    seen = 0
    errors = 0
    deeper = 0
    while pending:
        directory, depth = pending.pop()
        try:
            with os.scandir(directory) as entries:
                for entry in entries:
                    if seen >= limit:
                        return {"status": "limit", "entries": seen}
                    seen += 1
                    if entry.is_dir(follow_symlinks=False):
                        if depth < 2:
                            pending.append((entry.path, depth + 1))
                        else:
                            deeper += 1
                    elif entry.is_file(follow_symlinks=False):
                        ext = os.path.splitext(entry.name)[1][1:].lower()
                        if ext not in EXTENSIONS:
                            ext = "other"
                        pattern = "standard" if re.fullmatch(
                            r"DJI_[0-9]{14}_[0-9]{4}_.*\.[^.]+", entry.name
                        ) else "other"
                        counts[f"{depth}/{pattern}/{ext}"] += 1
        except OSError:
            errors += 1
    return {"status": "partial" if errors or deeper else "ok", "counts": dict(counts),
            "errors": errors, "deeper": deeper}


def storage(root, include_media):
    mounts = read(root / "proc/self/mountinfo")
    points = {row.split()[4] for row in (mounts or "").splitlines() if len(row.split()) >= 6}
    result = {}
    for store in STORES:
        mount = "/mnt/media_rw/" + store
        dcim = root / mount[1:] / "DCIM"
        item = {"mount_listed": mount in points if points else None}
        try:
            if dcim.is_symlink():
                item["dcim"] = "symlink"
            else:
                with os.scandir(dcim) as entries:
                    item["dcim"] = "empty" if next(entries, None) is None else "nonempty"
        except FileNotFoundError:
            item["dcim"] = "missing"
        except OSError:
            item["dcim"] = "unreadable"
        if include_media and item["dcim"] in {"empty", "nonempty"}:
            item["inventory"] = inventory(dcim)
        result[store] = item
    return result


def observe(root, run, samples, interval, media):
    if not is_camera(root):
        raise SystemExit("Expected Action 5 Pro (AC204) in /build.prop")
    start = time.monotonic()
    for seq in range(samples):
        now = time.monotonic()
        sample = {"schema": 1, "model": MODEL, "seq": seq,
                  "elapsed_ms": round((now - start) * 1000),
                  "wifi": wifi(run), "power": supplies(root),
                  "storage": storage(root, media)}
        sample["duration_ms"] = round((time.monotonic() - now) * 1000)
        yield sample
        if seq + 1 < samples:
            time.sleep(max(0, interval - (time.monotonic() - now)))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--samples", type=int, default=1)
    parser.add_argument("--interval", type=int, default=3, help="seconds between sample starts")
    parser.add_argument("--media", action="store_true", help="one-shot media inventory")
    args = parser.parse_args()
    if not (1 <= args.samples <= 600 and 1 <= args.interval <= 60):
        parser.error("samples 1..600, interval 1..60")
    if args.media and args.samples != 1:
        parser.error("--media requires a single sample")
    for sample in observe(Path("/"), query, args.samples, args.interval, args.media):
        print(json.dumps(sample, sort_keys=True), flush=True)


if __name__ == "__main__":
    main()
