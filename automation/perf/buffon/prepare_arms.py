#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Add two builds of PiG to a Buffon checkout: this commit and the last release.

Buffon pins every harness it measures in arms/<name>/arm.toml. This script copies its PiG manifests (pig-tip, and pig-ts-node, the ten
TypeScript extensions on Node) under new names and changes only what identifies the build. Buffon still builds each one from its pinned
commit and tree, with its own pinned Go. Run `python3 -m buffon lock` in the checkout afterwards.
"""
import argparse
import pathlib
import re
import subprocess

BUILDS = ("main", "release")


def git(repo, *args):
    return subprocess.run(["git", "-C", str(repo), *args], check=True, capture_output=True, text=True).stdout.strip()


def set_key(text, key, value):
    """Replace the one top-of-line `key = "..."` of a manifest. A manifest without exactly one means Buffon changed: stop."""
    text, count = re.subn(rf'^{key} = ".*"$', lambda _: f'{key} = "{value}"', text, flags=re.M)
    if count != 1:
        raise SystemExit(f"Buffon's manifest has {count} `{key}` lines, expected 1: update prepare_arms.py for this Buffon commit")
    return text


def build_manifest(text, name, commit, tree, pi_version):
    text = re.sub(r"^previous = .*\n", "", text, flags=re.M)
    for key, value in {
        "name": name,
        "label": f"PiG {name.removeprefix('pig-')} ({commit[:10]})",
        "version": f"{commit[:10]}+{pi_version}",
        "notes": "Built from source for PiG's nightly comparison; not a published binary.",
        "caveat": f"This build targets Pi {pi_version}.",
        "repo_env": "BUFFON_SOURCE_REPO_PIG",
        "commit": commit,
        "tree": tree,
        "contains": pi_version,
    }.items():
        text = set_key(text, key, value)
    text, count = re.subn(r'"-ldflags", "[^"]*"', '"-ldflags", "-s -w"', text)
    if count != 1:
        raise SystemExit("Buffon's pig-tip manifest has no single -ldflags value: update prepare_arms.py for this Buffon commit")
    return text


def extensions_manifest(text, name, base):
    for key, value in {
        "name": name,
        "label": f"PiG {base.removeprefix('pig-')}, ten TypeScript extensions",
        "notes": "The ten bench extensions as Pi-compatible TypeScript factories on Node.",
        "base": base,
    }.items():
        text = set_key(text, key, value)
    return text


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--buffon", type=pathlib.Path, required=True, help="Buffon checkout to change")
    parser.add_argument("--repo", type=pathlib.Path, required=True, help="PiG clone that holds both commits")
    for build in BUILDS:
        parser.add_argument(f"--{build}", required=True, help=f"commit or tag of the {build} build")
    args = parser.parse_args()
    arms = args.buffon / "arms"
    for build in BUILDS:
        commit = git(args.repo, "rev-parse", f"{getattr(args, build)}^{{commit}}")
        tree = git(args.repo, "rev-parse", f"{commit}^{{tree}}")
        pin = dict(line.split("=", 1) for line in git(args.repo, "show", f"{commit}:.upstream/pin").splitlines() if "=" in line and not line.startswith("#"))
        base, extensions = f"pig-{build}", f"pig-{build}-ts"
        for name, source, text in (
            (base, "pig-tip", build_manifest((arms / "pig-tip" / "arm.toml").read_text(), base, commit, tree, pin["package_version"])),
            (extensions, "pig-ts-node", extensions_manifest((arms / "pig-ts-node" / "arm.toml").read_text(), extensions, base)),
        ):
            target = arms / name
            target.mkdir()
            for path in (arms / source).glob("*.py"):
                (target / path.name).write_bytes(path.read_bytes())
            (target / "arm.toml").write_text(text)
        print(f"{base}: {commit} (Pi {pin['package_version']})")


if __name__ == "__main__":
    main()
