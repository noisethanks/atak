#!/usr/bin/env python3
"""Binary-level validator for ATAK profile size limits (optional, not run by go test).

Runs the bundled Linux encoders on synthetic RGBA fixtures through the same two
production routes ATAK uses, then checks each output independently of the Go code:

  compressonator+texconv  texconv resamples to R8G8B8A8 when a resize is needed,
                          then compressonator-bc7e encodes BC7 (CPU).
  texconv                 texconv alone encodes BC7.

Checks per output:
  - header (struct): DDS magic, header sizes, DX10 DXGI 98 (BC7_UNORM), dims, mips
  - payload: file length equals header plus BC7 blocks x 16 over the mip chain
  - channels (NumPy): decoded through texconv, compared with a box-filtered
    reference computed from the fixture formula; no channel may correlate better
    with another source channel than with its own.

Expected sizes come from a second implementation of the sizing rules in this file,
so the Go literal table is cross-checked rather than copied.

Requirements (optional; only this script needs them):
  Python 3.9+ and NumPy. Nothing else. No Go test imports or runs this file.

Usage (from the repository root, Linux x86-64):
  python3 tools/validate/atak_validate.py              # temp dir, removed on success
  python3 tools/validate/atak_validate.py --keep DIR   # keep outputs in DIR for inspection
  ATAK_BIN_DIR=/path/to/bins python3 tools/validate/atak_validate.py

Exit status 0 when all cases pass; 1 when any case fails or setup fails (missing
binaries, NumPy not installed).
"""
import argparse
import math
import os
import shutil
import struct
import subprocess
import sys
import tempfile

try:
    import numpy as np
except ImportError:
    sys.exit("atak_validate: NumPy is required (pip install numpy)")

REPO = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
BIN_DIR = os.environ.get("ATAK_BIN_DIR", os.path.join(REPO, "internal", "tools", "bin"))
TEXCONV = os.path.join(BIN_DIR, "texconv-linux")
COMPRESS = os.path.join(BIN_DIR, "compressonator-bc7e-linux")


def ramp(v, n):
    return 0 if n <= 1 else (v * 255) // (n - 1)


def pattern(kind, w, h):
    """Return H x W x 4 uint8 RGBA. Each channel carries its own content."""
    y, x = np.mgrid[0:h, 0:w]
    if kind == "square":
        r = (x * 255) // max(w - 1, 1)
        g = (y * 255) // max(h - 1, 1)
        b = np.where(((x // 32) + (y // 32)) % 2 == 0, 255, 0)
        a = np.full((h, w), 255)
    elif kind == "packed":
        r = (x * 255) // max(w - 1, 1)
        g = (y * 255) // max(h - 1, 1)
        b = np.where(((x + y) // 16) % 2 == 0, 230, 25)
        a = ((x + y) * 255) // max(w + h - 2, 1)
    elif kind == "alpha":
        r = (x * 255) // max(w - 1, 1)
        g = (y * 255) // max(h - 1, 1)
        b = np.full((h, w), 128)
        a = 255 - r
    else:
        raise ValueError(kind)
    return np.stack([r, g, b, a], axis=-1).astype(np.uint8)


def legacy_dds(rgba):
    """Legacy 32-bit DDS with BGRA masks, the layout the corpus uses."""
    h, w = rgba.shape[:2]
    header = struct.pack("<7I11I", 124, 0x100F, h, w, w * 4, 0, 1, *([0] * 11))
    pf = struct.pack("<8I", 32, 0x41, 0, 32, 0x00FF0000, 0x0000FF00, 0x000000FF, 0xFF000000)
    caps = struct.pack("<5I", 0x1000, 0, 0, 0, 0)
    return b"DDS " + header + pf + caps + rgba[..., [2, 1, 0, 3]].tobytes()


def parse_dds(path):
    """Read the header with struct."""
    with open(path, "rb") as f:
        data = f.read()
    if data[:4] != b"DDS ":
        raise ValueError("bad magic")
    size, _flags, h, w, _pitch, _depth, mips = struct.unpack_from("<7I", data, 4)
    pf_size = struct.unpack_from("<I", data, 76)[0]
    if size != 124 or pf_size != 32:
        raise ValueError("bad header sizes")
    fourcc = data[84:88]
    dxgi, start = None, 128
    if fourcc == b"DX10":
        dxgi = struct.unpack_from("<I", data, 128)[0]
        start = 148
    return {"w": w, "h": h, "mips": max(mips, 1), "dxgi": dxgi,
            "payload": len(data) - start, "data": data, "start": start}


def blocks(w, h):
    return math.ceil(w / 4) * math.ceil(h / 4)


def expected_payload(w, h, levels):
    return sum(blocks(max(1, w >> i), max(1, h >> i)) * 16 for i in range(levels))


def levels_for(w, h):
    n, m = 1, max(w, h)
    while m > 1:
        n += 1
        m //= 2
    return n


def half_up(v):
    return math.floor(v + 0.5)


def expected_size(w, h, pct, cap, minimum):
    """Second implementation of the sizing rules: scale, cap, floor, then BC alignment."""
    if minimum and max(w, h) <= minimum:
        pct, cap = 100, 0
    nw, nh = w, h
    if 0 < pct < 100:
        nw, nh = half_up(w * pct / 100), half_up(h * pct / 100)
    if cap and (nw > cap or nh > cap):
        if nw >= nh:
            nh, nw = half_up(nh * cap / nw), cap
        else:
            nw, nh = half_up(nw * cap / nh), cap
    nw, nh = max(nw, min(4, w)), max(nh, min(4, h))

    def align(v):
        if v % 4 == 0:
            return v
        up = v + 4 - v % 4
        if cap and up > cap and v - v % 4 >= 4:
            return v - v % 4
        return up

    return align(nw), align(nh)


def box_reference(src, tw, th):
    """Area-average the source into tw x th. This is the filter-consistent reference."""
    sh, sw = src.shape[:2]
    out = np.zeros((th, tw, 4), dtype=np.float64)
    for oy in range(th):
        y0 = oy * sh // th
        y1 = max((oy + 1) * sh // th, y0 + 1)
        for ox in range(tw):
            x0 = ox * sw // tw
            x1 = max((ox + 1) * sw // tw, x0 + 1)
            out[oy, ox] = src[y0:y1, x0:x1].reshape(-1, 4).mean(axis=0)
    return out


def corr(a, b):
    if a.std() == 0 or b.std() == 0:
        return float("nan")
    return float(np.corrcoef(a, b)[0, 1])


def run(cmd):
    p = subprocess.run(cmd, capture_output=True, text=True)
    if p.returncode != 0:
        raise RuntimeError(f"{os.path.basename(cmd[0])} failed: {p.stdout}{p.stderr}")


def decode(out_dir, path):
    os.makedirs(out_dir, exist_ok=True)
    run([TEXCONV, "-f", "R8G8B8A8_UNORM", "-m", "1", "-y", "-nologo", "-o", out_dir, "--", path])
    base = os.path.splitext(os.path.basename(path))[0] + ".dds"
    info = parse_dds(os.path.join(out_dir, base))
    px = np.frombuffer(info["data"][info["start"]:info["start"] + info["w"] * info["h"] * 4], dtype=np.uint8)
    return px.reshape(info["h"], info["w"], 4)


def encode(pipeline, src_path, w, h, tw, th, mips, work):
    """Run one production route and return the output DDS path."""
    name = os.path.splitext(os.path.basename(src_path))[0]
    resized = (tw, th) != (w, h)
    out_dir = os.path.join(work, "tex")
    os.makedirs(out_dir, exist_ok=True)
    if pipeline == "texconv":
        args = [TEXCONV, "-f", "BC7_UNORM", "-m", "0" if mips else "1", "-if", "CUBIC",
                "-gpu", "0", "-y", "-nologo", "-o", out_dir]
        if resized:
            args += ["-w", str(tw), "-h", str(th)]
        run(args + ["--", src_path])
        return os.path.join(out_dir, name + ".dds")
    encode_in = src_path
    if resized:
        rdir = os.path.join(work, "resample")
        os.makedirs(rdir, exist_ok=True)
        run([TEXCONV, "-f", "R8G8B8A8_UNORM", "-m", "1", "-if", "CUBIC", "-y", "-nologo",
             "-o", rdir, "-w", str(tw), "-h", str(th), "--", src_path])
        encode_in = os.path.join(rdir, name + ".dds")
    out = os.path.join(out_dir, name + ".dds")
    args = [COMPRESS, "-fd", "BC7", "-EncodeWith", "CPU", "-Quality", "1.0", "-noprogress"]
    args += ["-mipsize", "1"] if mips else ["-nomipmap"]
    run(args + [encode_in, out])
    return out


# (label, fixture kind, w, h, scalePercent, maxTextureSize, minTextureSize, mips)
CASES = [
    ("square 100", "square", 256, 256, 100, 0, 0, False),
    ("square 75", "square", 256, 256, 75, 0, 0, False),
    ("square 50 mips", "square", 256, 256, 50, 0, 0, True),
    ("square 25", "square", 256, 256, 25, 0, 0, False),
    ("rect 75", "square", 512, 128, 75, 0, 0, False),
    ("rect 50", "square", 512, 128, 50, 0, 0, False),
    ("rect 25", "square", 512, 128, 25, 0, 0, False),
    ("odd 100", "square", 269, 271, 100, 0, 0, False),
    ("odd 75", "square", 269, 271, 75, 0, 0, False),
    ("odd 50", "square", 269, 271, 50, 0, 0, False),
    ("odd 25", "square", 269, 271, 25, 0, 0, False),
    ("small 75", "square", 12, 10, 75, 0, 0, False),
    ("small 25 floor", "square", 12, 10, 25, 0, 0, False),
    ("packed min protects", "packed", 256, 256, 50, 0, 256, False),
    ("packed min below", "packed", 256, 256, 50, 0, 128, False),
    ("alpha 50", "alpha", 128, 64, 50, 0, 0, False),
    ("alpha 75 mips", "alpha", 128, 64, 75, 0, 0, True),
    ("rect cap 256", "square", 512, 128, 100, 256, 0, False),
    ("rect 50 cap 100", "square", 512, 128, 50, 100, 0, False),
    ("odd cap 128", "square", 269, 271, 100, 128, 0, False),
]


def check_case(label, kind, w, h, pct, cap, minimum, mips, pipeline, work):
    rgba = pattern(kind, w, h)
    src_path = os.path.join(work, "src.dds")
    with open(src_path, "wb") as f:
        f.write(legacy_dds(rgba))
    tw, th = expected_size(w, h, pct, cap, minimum)
    problems = []
    out = encode(pipeline, src_path, w, h, tw, th, mips, work)
    hdr = parse_dds(out)
    if (hdr["w"], hdr["h"]) != (tw, th):
        problems.append(f"dims {hdr['w']}x{hdr['h']} != {tw}x{th}")
    if hdr["dxgi"] != 98:
        problems.append(f"DXGI {hdr['dxgi']} != 98 (BC7_UNORM)")
    levels = levels_for(tw, th) if mips else 1
    if hdr["mips"] != levels:
        problems.append(f"mips {hdr['mips']} != {levels}")
    want_payload = expected_payload(tw, th, levels)
    if hdr["payload"] != want_payload:
        problems.append(f"payload {hdr['payload']} != {want_payload}")
    dec = decode(os.path.join(work, "dec"), out).astype(np.float64)
    ref = box_reference(rgba.astype(np.float64), tw, th)
    maes, cors = [], []
    tol = 40.0 if tw * th <= 16 else 32.0
    for k in range(4):
        mae = float(np.abs(dec[..., k] - ref[..., k]).mean())
        maes.append(mae)
        own = corr(dec[..., k].ravel(), ref[..., k].ravel())
        cors.append(own)
        if mae > tol:
            problems.append(f"ch{k} MAE {mae:.1f} > {tol}")
        if math.isnan(own):
            continue
        if own < 0.85:
            problems.append(f"ch{k} corr {own:.3f} < 0.85")
        for j in range(4):
            if j == k:
                continue
            oj = corr(dec[..., k].ravel(), ref[..., j].ravel())
            if not math.isnan(oj) and oj >= own:
                problems.append(f"ch{k} matches src ch{j} better: channels swapped")
    return (label, pipeline, f"{tw}x{th}", str(hdr["mips"]), str(hdr["payload"]),
            " ".join(f"{m:.2f}" for m in maes), " ".join(f"{c:.3f}" for c in cors),
            "FAIL" if problems else "PASS", "; ".join(problems))


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--keep", metavar="DIR", help="keep case outputs under DIR")
    args = ap.parse_args()
    for b in (TEXCONV, COMPRESS):
        if not os.path.isfile(b):
            sys.exit(f"atak_validate: missing encoder {b} (set ATAK_BIN_DIR)")
    base = args.keep or tempfile.mkdtemp(prefix="atak_validate_")
    os.makedirs(base, exist_ok=True)
    rows, failures = [], 0
    for label, kind, w, h, pct, cap, minimum, mips in CASES:
        for pipeline in ("compressonator", "texconv"):
            work = tempfile.mkdtemp(prefix="case_", dir=base)
            row = check_case(label, kind, w, h, pct, cap, minimum, mips, pipeline, work)
            failures += row[7] == "FAIL"
            rows.append(row)
    print(f"{'case':18} {'pipeline':14} {'expect':9} {'mips':4} {'payload':>8} {'MAE R G B A':24} {'corr R G B A':30} result")
    for r in rows:
        print(f"{r[0]:18} {r[1]:14} {r[2]:9} {r[3]:4} {r[4]:>8} {r[5]:24} {r[6]:30} {r[7]} {r[8]}")
    print(f"\n{len(rows) - failures}/{len(rows)} passed")
    if not args.keep:
        shutil.rmtree(base, ignore_errors=True)
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
