#!/bin/sh
# Run from anywhere in the worktree. Python handles Git's NUL-delimited paths
# and go list's stream of package objects without shell word splitting.
set -eu
cd "$(git rev-parse --show-toplevel)"
exec python3 - "$@" <<'PY'
import argparse
import json
import os
from pathlib import Path
import subprocess
import sys


def output(*command):
    try:
        return subprocess.check_output(command)
    except subprocess.CalledProcessError as error:
        sys.exit(error.returncode)


def paths(*command):
    return {Path(os.fsdecode(name)) for name in output(*command).split(b"\0") if name}


def packages():
    stream = output("go", "list", "-e", "-json", "./...").decode()
    decoder = json.JSONDecoder()
    while stream := stream.lstrip():
        package, end = decoder.raw_decode(stream)
        if package.get("Dir") and (package.get("Module") or {}).get("Main"):
            yield package
        stream = stream[end:]


def impacted_packages(changed):
    root = Path.cwd()
    by_dir = {}
    by_asset = {}
    imports = {}
    module = None
    for package in packages():
        directory = Path(package["Dir"]).resolve().relative_to(root)
        name = package["ImportPath"]
        module = package["Module"]["Path"]
        by_dir[directory] = name
        imports[name] = set()
        for key in ("Imports", "TestImports", "XTestImports"):
            imports[name].update(package.get(key, []))
        for key in ("EmbedFiles", "TestEmbedFiles", "XTestEmbedFiles"):
            for asset in package.get(key, []):
                by_asset.setdefault(directory / asset, set()).add(name)

    if module is None:
        sys.exit("gate: go list found no packages in the main module")

    owners = set()
    for file in changed:
        owners.update(by_asset.get(file, ()))
        if file.suffix == ".go":
            # Keep the import path of a fully deleted package so its current
            # importers are still checked.
            owners.add(by_dir.get(file.parent, f"{module}/{file.parent.as_posix()}"))
        elif file not in by_asset:
            for directory in file.parents:
                if directory in by_dir:
                    owners.add(by_dir[directory])
                    break

    dependents = {name for name, uses in imports.items() if uses & owners}
    selected = (owners | dependents) & imports.keys()
    if any(file.suffix in (".go", ".json") for file in changed):
        selected.add(by_dir[Path(".")])
    return sorted("." if name == by_dir.get(Path(".")) else name for name in selected)


parser = argparse.ArgumentParser(prog="scripts/gate.sh", description="Format and check changed Go packages.")
scope = parser.add_mutually_exclusive_group()
scope.add_argument("--base", default="origin/main", help="compare against this Git ref")
scope.add_argument("--all", action="store_true", help="format and check the full repo")
args = parser.parse_args()

os.environ.setdefault("GOWORK", "off")
os.environ.setdefault("GOFLAGS", "-trimpath")
untracked = paths("git", "ls-files", "-z", "--others", "--exclude-standard")
if args.all:
    changed = untracked | paths("git", "ls-files", "-z")
    selected = ["./..."]
else:
    base = output("git", "rev-parse", "--verify", "--end-of-options", f"{args.base}^{{commit}}").decode().strip()
    changed = untracked
    changed |= paths("git", "diff", "--no-renames", "--name-only", "-z", f"{base}...HEAD", "--")
    changed |= paths("git", "diff", "--no-renames", "--cached", "--name-only", "-z", "--")
    changed |= paths("git", "diff", "--no-renames", "--name-only", "-z", "--")
    selected = impacted_packages(changed) if changed else []

go_files = sorted(f"./{file}" for file in changed if file.suffix == ".go" and file.is_file())
try:
    if go_files:
        subprocess.run(["gofmt", "-w", *go_files], check=True)
    if not selected:
        print("gate: no affected Go packages")
        sys.exit(0)
    print("gate: " + " ".join(selected), flush=True)
    subprocess.run(["go", "vet", *selected], check=True)
    subprocess.run(["go", "test", "-count=1", *selected], check=True)
except subprocess.CalledProcessError as error:
    sys.exit(error.returncode)
PY
