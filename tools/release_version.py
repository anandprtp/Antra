#!/usr/bin/env python3
"""release_version.py <github.ref> <dispatch tag> <wails.json>

Prints "version=<v>" for $GITHUB_OUTPUT and writes the numeric part into wails.json's
info.productVersion (the Windows manifest needs a plain a.b.c). The version comes from a
v* tag ref, else the dispatch input, else "0.0.0-ci" (pull requests, branch runs).
`--self-test` runs the checks."""
import json, re, sys, tempfile, os

SEMVER = re.compile(r"^(\d+\.\d+\.\d+)([-+][0-9A-Za-z.\-]+)?$")


def pick(ref, tag):
    for cand in (ref[len("refs/tags/"):] if ref.startswith("refs/tags/") else "", tag or ""):
        v = cand.strip().removeprefix("v")
        if v:
            if not SEMVER.match(v):
                raise SystemExit(f"not a release version: {cand!r}")
            return v
    return "0.0.0-ci"


def write(path, version):
    with open(path, encoding="utf-8") as f:
        cfg = json.load(f)
    cfg.setdefault("info", {})["productVersion"] = SEMVER.match(version).group(1)
    with open(path, "w", encoding="utf-8", newline="\n") as f:
        json.dump(cfg, f, indent=2)
        f.write("\n")


def self_test():
    ok = True
    def check(name, cond):
        nonlocal ok
        print(("PASS " if cond else "FAIL ") + name)
        ok &= cond
    check("tag ref", pick("refs/tags/v3.0.0", "") == "3.0.0")
    check("dispatch input", pick("refs/heads/main", "v3.1.0-rc.1") == "3.1.0-rc.1")
    check("pull request", pick("refs/pull/1/merge", "") == "0.0.0-ci")
    try:
        pick("refs/tags/vbad", ""); check("bad tag refused", False)
    except SystemExit:
        check("bad tag refused", True)
    with tempfile.TemporaryDirectory() as d:
        p = os.path.join(d, "wails.json")
        with open(p, "w") as f:
            json.dump({"name": "Antra", "info": {"productName": "Antra", "productVersion": "3.0.0"}}, f)
        write(p, "3.2.1-rc.2")
        with open(p) as f:
            cfg = json.load(f)
        check("numeric productVersion", cfg["info"]["productVersion"] == "3.2.1" and cfg["name"] == "Antra")
    return 0 if ok else 1


if __name__ == "__main__":
    if sys.argv[1:] == ["--self-test"]:
        sys.exit(self_test())
    if len(sys.argv) != 4:
        print(__doc__)
        sys.exit(2)
    v = pick(sys.argv[1], sys.argv[2])
    write(sys.argv[3], v)
    print(f"version={v}")
