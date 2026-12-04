"""Fail if repo files copy private code. Usage: no_private_copy.py <antra-go-dir> <repo-dir>

Reports identical files and any run of 8 identical significant lines
(blank, bracket-only, import/package and comment lines don't count).
"""
import os, re, sys

EXTS = {".go", ".ts", ".svelte", ".js", ".css", ".py"}
SKIP_DIRS = {"node_modules", "dist", ".git", "build", "wailsjs", "from-antra"}  # from-antra: Antra-Go archive of this repo's own public code
SKIP_NAMES = {"go.sum", "package-lock.json"}
WINDOW = 8
# Public pre-rewrite trees the private repo was itself derived from; porting from them is allowed.
LEGACY = {"antra", "antra-wails", "antra_shared"}
_TRIVIAL = re.compile(r"^[\s{}()\[\];,]*$")


def ignored(path):
    parts = path.replace("\\", "/").split("/")
    name = parts[-1].lower()
    if name in SKIP_NAMES or name.startswith(("license", "licence", "copying")):
        return True
    return any(p in SKIP_DIRS for p in parts[:-1])


def significant(text):
    """[(lineno, normalised line)] for non-trivial lines."""
    out = []
    for i, raw in enumerate(text.splitlines(), 1):
        s = raw.strip()
        if _TRIVIAL.match(s) or s.startswith(("//", "#", "/*", "*", "<!--")):
            continue
        if re.match(r"^(import|package)\b", s):
            continue
        out.append((i, s))
    return out


def files(root):
    for dp, dns, fns in os.walk(root):
        dns[:] = [d for d in dns if d not in SKIP_DIRS]
        for fn in fns:
            full = os.path.join(dp, fn)
            rel = os.path.relpath(full, root).replace("\\", "/")
            if os.path.splitext(fn)[1].lower() in EXTS and not ignored(rel):
                yield rel, full


def read(full):
    try:
        with open(full, encoding="utf-8", errors="replace") as f:
            return f.read()
    except OSError:
        return ""


def index(root):
    whole, windows = {}, {}
    for rel, full in files(root):
        sig = significant(read(full))
        if not sig:
            continue
        whole.setdefault(hash(tuple(s for _, s in sig)), (rel, sig[0][0]))
        for k in range(len(sig) - WINDOW + 1):
            key = hash(tuple(s for _, s in sig[k:k + WINDOW]))
            windows.setdefault(key, (rel, sig[k][0]))
    return whole, windows


def find_copies(go_dir, repo_dir):
    """[(repo 'path:line', go 'path:line')], one per repo file location."""
    whole, windows = index(go_dir)
    hits = []
    for rel, full in files(repo_dir):
        if rel.split("/")[0] in LEGACY:
            continue
        sig = significant(read(full))
        if not sig:
            continue
        w = whole.get(hash(tuple(s for _, s in sig)))
        if w:
            hits.append((f"repo/{rel}:{sig[0][0]}", f"antra-go/{w[0]}:{w[1]}"))
            continue
        last = -WINDOW
        for k in range(len(sig) - WINDOW + 1):
            w = windows.get(hash(tuple(s for _, s in sig[k:k + WINDOW])))
            if w and k > last + WINDOW - 1:  # skip overlapping windows of one run
                hits.append((f"repo/{rel}:{sig[k][0]}", f"antra-go/{w[0]}:{w[1]}"))
                last = k
    return hits


def main(argv):
    if len(argv) != 3:
        print(__doc__)
        return 2
    hits = find_copies(argv[1], argv[2])
    for a, b in hits:
        print(f"{a} <- {b}")
    return 1 if hits else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
