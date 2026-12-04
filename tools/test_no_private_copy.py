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

        # ignored paths
        for rel in ["node_modules/m/x.js", "frontend/dist/x.js", "go.sum", "package-lock.json", "LICENSE.txt"]:
            write(go, rel, BLOCK); write(repo, rel, BLOCK)
        bad = [h for h in scan(go, repo) if any(s in h[0] for s in ("node_modules", "dist", "go.sum", "package-lock", "LICENSE"))]
        res.append(case("ignored paths", not bad))

        # CLI exit codes
        script = os.path.join(HERE, "no_private_copy.py")
        r = subprocess.run([sys.executable, script, go, repo], capture_output=True, text=True)
        res.append(case("cli exits 1 on copy", r.returncode == 1 and "<-" in r.stdout))
        clean = os.path.join(d, "clean"); write(clean, "z.go", "package z\nfunc Z() int { return 42 }\n")
        r = subprocess.run([sys.executable, script, go, clean], capture_output=True, text=True)
        res.append(case("cli exits 0 when clean", r.returncode == 0))
    sys.exit(0 if all(res) else 1)


main()
