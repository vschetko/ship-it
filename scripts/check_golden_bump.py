#!/usr/bin/env python3
"""Fail a change that rewrites golden files without an engine bump but also changes the engine.

Spec 0004 item 24. Golden files may change without bumping sim.EngineVersion when a level
is retuned (the golden header's level fingerprint changed). That rule would let an engine
change ride along with a retune, so this check closes it: if, between the merge base of
BASE and HEAD, any golden file changed and EngineVersion did not, then no non-test .go file
under server/internal/sim, nor server/go.mod or go.sum, may have changed either.

Usage: python3 scripts/check_golden_bump.py BASE   (run from the repository root)
Exit: 0 fine, 1 violation, 2 bad arguments or a git error.
"""

import re
import subprocess
import sys

SIM = "server/internal/sim/"
TYPES = SIM + "types.go"
VERSION = re.compile(r"^const EngineVersion = (\d+)\s*$", re.MULTILINE)


class Error(Exception):
    pass


def git(*args):
    r = subprocess.run(["git", *args], capture_output=True, text=True)
    if r.returncode != 0:
        raise Error(f"git {' '.join(args)}: {r.stderr.strip()}")
    return r.stdout


def engine_version(rev):
    m = VERSION.search(git("show", f"{rev}:{TYPES}"))
    if not m:
        raise Error(f"no `const EngineVersion = N` in {TYPES} at {rev}")
    return int(m.group(1))


def is_golden(path):
    return path.startswith(SIM) and path.endswith(".golden")


# The engine's behaviour also depends on the Go toolchain and modules it is built with
# (math/rand/v2's PCG, sort.SliceStable): a toolchain bump is an engine change too.
TOOLCHAIN = {"server/go.mod", "server/go.sum"}


def is_core(path):
    if path in TOOLCHAIN:
        return True
    return path.startswith(SIM) and path.endswith(".go") and not path.endswith("_test.go") and "/testdata/" not in path


def main(argv):
    if len(argv) != 1:
        print(__doc__.strip().splitlines()[-2], file=sys.stderr)
        return 2
    try:
        base = git("merge-base", argv[0], "HEAD").strip()
        changed = git("diff", "--name-only", "--no-renames", base, "HEAD").split()
        golden = [p for p in changed if is_golden(p)]
        if not golden:
            return 0
        if engine_version(base) != engine_version("HEAD"):
            return 0
        core = [p for p in changed if is_core(p)]
    except Error as e:
        print(f"check_golden_bump: {e}", file=sys.stderr)
        return 2
    if not core:
        return 0
    print("Golden files changed without a sim.EngineVersion bump, and so did core code.", file=sys.stderr)
    print("A level retune may not carry an engine change: bump EngineVersion and say why in the PR,", file=sys.stderr)
    print("or move the engine change to its own PR. (spec 0004 item 24)", file=sys.stderr)
    print("Golden files:", file=sys.stderr)
    for p in golden:
        print(f"  {p}", file=sys.stderr)
    print("Core files:", file=sys.stderr)
    for p in core:
        print(f"  {p}", file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
