"""Tests for no_private_copy.py. Run: python tools/test_no_private_copy.py"""
import os, subprocess, sys, tempfile, textwrap

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import no_private_copy as npc  # noqa: E402

LINES = [f"value{i} := compute(alpha{i}, beta{i})" for i in range(8)]
BLOCK = "\n".join(LINES) + "\n"


def write(root, rel, text, crlf=False):
    p = os.path.join(root, *rel.split("/"))
    os.makedirs(os.path.dirname(p), exist_ok=True)
    with open(p, "wb") as f:
        f.write((text.replace("\n", "\r\n") if crlf else text).encode())


def scan(go, repo):
    return npc.find_copies(go, repo)


def case(name, ok):
    print(("PASS " if ok else "FAIL ") + name)
    return ok


def main():
    res = []
    with tempfile.TemporaryDirectory() as d:
        go, repo = os.path.join(d, "go"), os.path.join(d, "repo")
        os.makedirs(go); os.makedirs(repo)

        # identical file after line-ending + trailing-space normalising
        write(go, "a.go", "package a\nfunc A() {}  \n")
        write(repo, "b.go", "package a\nfunc A() {}\n", crlf=True)
        res.append(case("identical file reported", len(scan(go, repo)) == 1))

        # 8-line run, embedded in different surroundings
        write(go, "run.go", "package x\nfoo()\n" + BLOCK + "bar()\n")
        write(repo, "run2.go", "package y\nother()\n" + BLOCK + "more()\n")
        hits = [h for h in scan(go, repo) if "run2.go" in h[0]]
        res.append(case("8-line run reported", len(hits) == 1))

        # one line changed -> not reported
        changed = LINES[:]; changed[3] = "totally := different(thing)"
        write(repo, "run3.go", "package z\nq()\n" + "\n".join(changed) + "\nr()\n")
        res.append(case("changed run not reported", not [h for h in scan(go, repo) if "run3.go" in h[0]]))

        # trivial lines only (brackets, import, package, comments, blank) -> not reported
        triv = "package p\nimport \"x\"\n// c\n\n{\n}\n)\n(\n" * 3
        write(go, "t.go", triv); write(repo, "t2.go", triv + "x := 1\n")
        res.append(case("trivial lines ignored", not [h for h in scan(go, repo) if "t2.go" in h[0]]))

        # F-1: a Go import block of 8+ standard-library paths is not a copy...
        imps = "import (\n" + "".join(f'\t"pkg{i}/sub"\n' for i in range(10)) + '\n\tal "mod/x"\n)\n'
        write(go, "imp.go", "package g\n" + imps + "func G() {}\n")
        write(repo, "imp2.go", "package r\n" + imps + "func R() {}\n")
        res.append(case("go import block ignored", not [h for h in scan(go, repo) if "imp2.go" in h[0]]))
        # ...but a real copied block is still caught, next to an import block or hidden behind an unclosed one
        write(repo, "imp3.go", "package r\n" + imps + BLOCK)
        res.append(case("copy after import block reported", len([h for h in scan(go, repo) if "imp3.go" in h[0]]) == 1))
        write(repo, "imp4.go", "package r\nimport (\n" + BLOCK)
        res.append(case("copy inside unclosed import still reported", len([h for h in scan(go, repo) if "imp4.go" in h[0]]) == 1))
        quoted = "\n".join(f'"line{i} value"' for i in range(8)) + "\n"
        write(go, "q.go", "package q\n" + quoted); write(repo, "q2.go", "package q\nfunc f() {\n" + quoted + "}\n")
        res.append(case("quoted lines outside an import block still counted", len([h for h in scan(go, repo) if "q2.go" in h[0]]) == 1))

        # ignored paths
        for rel in ["node_modules/m/x.js", "desktop/frontend/dist/x.js", "go.sum", "package-lock.json", "LICENSE.txt"]:
            write(go, rel, BLOCK); write(repo, rel, BLOCK)
        bad = [h for h in scan(go, repo) if any(s in h[0] for s in ("node_modules", "dist", "go.sum", "package-lock", "LICENSE"))]
        res.append(case("ignored paths", not bad))

        # skip lists: private block must still be caught in look-alike dirs, ignored only at exact generated paths
        for rel in ["desktop/internal/build/x.go", "desktop/dist/x.go", "desktop/frontend/dist2/x.go", "desktop/x.html", "tools/y.go"]:
            write(go, "priv.go", BLOCK)
            write(repo, rel, "package p\n" + BLOCK)
            found = [h for h in scan(go, repo) if h[0].startswith("repo/" + rel + ":")]
            res.append(case("reported: " + rel, len(found) == 1))
        for rel in ["desktop/frontend/dist/x.js", "desktop/build/bin/x.go", "desktop/frontend/wailsjs/x.js"]:
            write(repo, rel, BLOCK)
            found = [h for h in scan(go, repo) if h[0].startswith("repo/" + rel + ":")]
            res.append(case("ignored: " + rel, not found))
        # LEGACY top-level skip must not hide desktop/ or tools/
        write(repo, "antra/legacy.go", "package l\n" + BLOCK)
        hits = scan(go, repo)
        res.append(case("legacy skipped", not [h for h in hits if h[0].startswith("repo/antra/")]))
        res.append(case("LEGACY excludes desktop/tools", not ({"desktop", "tools"} & npc.LEGACY)))
        # go-side from-antra is not indexed
        write(go, "from-antra/z.go", "package z\n" + "\n".join(f"zz{i} := uniq(a{i})" for i in range(8)) + "\n")
        write(repo, "desktop/zcopy.go", "package z\n" + "\n".join(f"zz{i} := uniq(a{i})" for i in range(8)) + "\n")
        res.append(case("go from-antra not indexed", not [h for h in scan(go, repo) if "zcopy" in h[0]]))
        write(repo, "desktop/m.mjs", "x\n" + BLOCK)
        res.append(case("mjs scanned", any("m.mjs" in h[0] for h in scan(go, repo))))

        # CLI exit codes
        script = os.path.join(HERE, "no_private_copy.py")
        r = subprocess.run([sys.executable, script, go, repo], capture_output=True, text=True)
        res.append(case("cli exits 1 on copy", r.returncode == 1 and "<-" in r.stdout))
        clean = os.path.join(d, "clean"); write(clean, "z.go", "package z\nfunc Z() int { return 42 }\n")
        r = subprocess.run([sys.executable, script, go, clean], capture_output=True, text=True)
        res.append(case("cli exits 0 when clean", r.returncode == 0))
    sys.exit(0 if all(res) else 1)


main()
