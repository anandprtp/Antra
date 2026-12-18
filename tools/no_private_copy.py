"""Fail if repo files copy private code. Usage: no_private_copy.py <antra-go-dir> <repo-dir>

Reports identical files and any run of 8 identical significant lines
(blank, bracket-only, import/package and comment lines don't count, nor the
lines inside a Go `import ( ... )` block: those are standard-library and module paths).
"""
import os, re, sys

EXTS = {".go", ".ts", ".tsx", ".svelte", ".js", ".mjs", ".cjs", ".css", ".scss", ".html", ".py"}
ALWAYS_SKIP = {"node_modules", ".git"}
# Antra-Go side only: generated dirs, and from-antra (archive of this repo's own public code).
GO_SKIP = ALWAYS_SKIP | {"dist", "build", "wailsjs", "from-antra"}
# Repo side: generated output only at these exact paths, so private code can't hide in a dir that is merely named "build".
REPO_SKIP_PATHS = ("desktop/frontend/dist", "desktop/build/bin", "desktop/frontend/wailsjs",
                   # UI copied from Antra-GO with the owner's OK (2026-12-06); Go stays guarded
                   "desktop/frontend/src", "desktop/frontend/public/fonts")
SKIP_NAMES = {"go.sum", "package-lock.json"}
WINDOW = 8
# Public pre-rewrite trees the private repo was itself derived from; porting from them is allowed.
LEGACY = {"antra", "antra-wails", "antra_shared"}
_TRIVIAL = re.compile(r"^[\s{}()\[\];,]*$")
_IMPORT_SPEC = re.compile(r'^(?:[A-Za-z_][A-Za-z0-9_]*\s+|[._]\s+)?"[^"\s]+"$')


def ignored(path, go_side):
    parts = path.replace("\\", "/").split("/")
    name = parts[-1].lower()
    if name in SKIP_NAMES or name.startswith(("license", "licence", "copying")):
        return True
    if any(p in ALWAYS_SKIP for p in parts[:-1]):
        return True
    if go_side:
        return any(p in GO_SKIP for p in parts[:-1])
    return any(path.replace("\\", "/").startswith(d + "/") for d in REPO_SKIP_PATHS)


def significant(text):
    """[(lineno, normalised line)] for non-trivial lines."""
    out = []
    in_imports = False
    for i, raw in enumerate(text.splitlines(), 1):
        s = raw.strip()
        if in_imports:  # only quoted paths, optionally aliased (`x "a/b"`, `_ "a"`, `. "a"`), until `)`
            if s == ")":
                in_imports = False
                continue
            if _IMPORT_SPEC.match(s) or not s or s.startswith("//"):
                continue
            in_imports = False  # anything else ends the block: never hide real code behind an unclosed import
        if s == "import (":
            in_imports = True
            continue
        if _TRIVIAL.match(s) or s.startswith(("//", "#", "/*", "*", "<!--")):
            continue
        if re.match(r"^(import|package)\b", s):
            continue
        out.append((i, s))
    return out


def files(root, go_side=False):
    for dp, dns, fns in os.walk(root):
        dns[:] = [d for d in dns if d not in (GO_SKIP if go_side else ALWAYS_SKIP)]
        for fn in fns:
            full = os.path.join(dp, fn)
            rel = os.path.relpath(full, root).replace("\\", "/")
            if os.path.splitext(fn)[1].lower() in EXTS and not ignored(rel, go_side):
                yield rel, full


def read(full):
    try:
        with open(full, encoding="utf-8", errors="replace") as f:
            return f.read()
    except OSError:
        return ""


def index(root):
    whole, windows = {}, {}
    for rel, full in files(root, True):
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
