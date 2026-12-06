#!/usr/bin/env python3
"""bundle_ffmpeg.py <binary> <sha256sums> <out-dir>

Copy a built FFmpeg-Audio binary into out-dir only when its sha256 is listed in the
SHA256SUMS file (lines "hash  name"). Exit 1 and copy nothing otherwise. `--self-test` runs the checks."""
import hashlib, os, shutil, sys, tempfile


def sha(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    return h.hexdigest()


def listed(sums_path):
    out = set()
    with open(sums_path, encoding="utf-8") as f:
        for line in f:
            p = line.split()
            if p:
                out.add(p[0].lower())
    return out


def bundle(binary, sums, out_dir):
    digest = sha(binary)
    if digest not in listed(sums):
        print(f"refused: {digest} is not in {sums}", file=sys.stderr)
        return 1
    os.makedirs(out_dir, exist_ok=True)
    dst = os.path.join(out_dir, os.path.basename(binary))
    shutil.copyfile(binary, dst + ".tmp")
    os.replace(dst + ".tmp", dst)
    shutil.copymode(binary, dst)
    print(f"copied {dst} ({digest})")
    return 0


def self_test():
    with tempfile.TemporaryDirectory() as d:
        b = os.path.join(d, "ffmpeg.exe")
        open(b, "wb").write(b"fake ffmpeg")
        good, bad = os.path.join(d, "good.sums"), os.path.join(d, "bad.sums")
        open(good, "w").write(f"{sha(b)}  ffmpeg.exe\n")
        open(bad, "w").write(f"{'0' * 64}  ffmpeg.exe\n")
        o1, o2 = os.path.join(d, "o1"), os.path.join(d, "o2")
        assert bundle(b, bad, o1) == 1 and not os.path.exists(o1), "wrong hash must copy nothing"
        assert bundle(b, good, o2) == 0 and open(os.path.join(o2, "ffmpeg.exe"), "rb").read() == b"fake ffmpeg"
    print("self-test ok")
    return 0


if __name__ == "__main__":
    if sys.argv[1:] == ["--self-test"]:
        sys.exit(self_test())
    if len(sys.argv) != 4:
        sys.exit(__doc__)
    sys.exit(bundle(*sys.argv[1:]))
