#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Add two builds of PiG to a Buffon checkout: main vs release, or candidate vs base.

Buffon pins every harness it measures in arms/<name>/arm.toml. This script copies its PiG manifests (pig-tip, and pig-ts-node, the ten
TypeScript extensions on Node) under new names and changes only what identifies the build. Buffon still builds each one from its pinned
commit and tree, with its own pinned Go. Run `python3 -m buffon lock` in the checkout afterwards.
"""
import argparse
import pathlib
import re
import subprocess

HEX_SHA = re.compile(r"^[0-9a-fA-F]{40}$")
SAFE_REF = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._/-]*$")


def git(repo, *args):
    return subprocess.run(["git", "-C", str(repo), *args], check=True, capture_output=True, text=True).stdout.strip()


def validate_ref(ref):
    """Reject flags, rev-parse expressions, and unsafe ref syntax before touching git."""
    if not isinstance(ref, str):
        raise SystemExit(f"invalid git ref: {ref!r}")
    ref = ref.strip()
    if not ref or not SAFE_REF.fullmatch(ref):
        raise SystemExit(f"invalid git ref {ref!r}: must be a commit SHA, branch, or tag")
    if ".." in ref or "//" in ref or ref.endswith("/") or ref.endswith(".") or ref.endswith(".lock") or "/." in ref:
        raise SystemExit(f"invalid git ref {ref!r}: disallowed path/range syntax")
    return ref


def resolve_commit(repo, ref):
    """Resolve a commit SHA, branch, or tag to a reachable 40-char commit SHA in repo."""
    clean = validate_ref(ref)
    if HEX_SHA.fullmatch(clean) or clean == "HEAD" or clean.startswith("refs/"):
        candidates = [f"{clean}^{{commit}}"]
    elif clean == "main":
        candidates = [
            "refs/remotes/origin/main^{commit}",
            "refs/heads/main^{commit}",
            "refs/tags/main^{commit}",
        ]
    else:
        candidates = [
            f"refs/tags/{clean}^{{commit}}",
            f"refs/heads/{clean}^{{commit}}",
            f"refs/remotes/origin/{clean}^{{commit}}",
            f"refs/remotes/{clean}^{{commit}}",
            f"{clean}^{{commit}}",
        ]
    commit = None
    for spec in candidates:
        proc = subprocess.run(["git", "-C", str(repo), "rev-parse", "--verify", "--quiet", "--end-of-options", spec], capture_output=True, text=True)
        if proc.returncode == 0 and HEX_SHA.fullmatch(proc.stdout.strip()):
            commit = proc.stdout.strip().lower()
            break
    if commit is None:
        raise SystemExit(f"git ref {ref!r} does not resolve to a commit in {repo}")
    unreached = git(repo, "rev-list", "-n", "1", commit, "--not", "HEAD", "--branches", "--tags", "--remotes=origin")
    if unreached:
        raise SystemExit(f"git ref {ref!r} ({commit}) is not reachable from repository refs in {repo}")
    return commit


def set_key(text, key, value):
    """Replace the one top-of-line `key = "..."` of a manifest. A manifest without exactly one means Buffon changed: stop."""
    text, count = re.subn(rf'^{key} = ".*"$', lambda _: f'{key} = "{value}"', text, flags=re.M)
    if count != 1:
        raise SystemExit(f"Buffon's manifest has {count} `{key}` lines, expected 1: update prepare_arms.py for this Buffon commit")
    return text


def build_manifest(text, name, commit, tree, pi_version, *, comparison="nightly"):
    text = re.sub(r"^previous = .*\n", "", text, flags=re.M)
    role = name.removeprefix("pig-")
    notes = (
        "Built from source for PiG's candidate comparison; not a published binary."
        if comparison == "candidate"
        else "Built from source for PiG's nightly comparison; not a published binary."
    )
    for key, value in {
        "name": name,
        "label": f"PiG {role} ({commit[:10]})",
        "version": f"{commit[:10]}+{pi_version}",
        "notes": notes,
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


def select_builds(args):
    nightly = (args.main is not None) or (args.release is not None)
    candidate = (args.base is not None) or (args.candidate is not None)
    if nightly and candidate:
        raise SystemExit("pass either --main/--release or --base/--candidate, not both")
    if nightly:
        if not (args.main and args.release):
            raise SystemExit("--main and --release must both be provided")
        return "nightly", (("main", args.main), ("release", args.release))
    if candidate:
        if not (args.base and args.candidate):
            raise SystemExit("--base and --candidate must both be provided")
        # Buffon puts the arm ID in the working directory. PiG sends that path in prompts and tool results on every turn.
        return "candidate", (("reference", args.base), ("candidate", args.candidate))
    raise SystemExit("pass either --main and --release, or --base and --candidate")


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--buffon", type=pathlib.Path, help="Buffon checkout to change")
    parser.add_argument("--repo", type=pathlib.Path, required=True, help="PiG clone that holds both commits")
    parser.add_argument("--resolve", help="validate and print the exact 40-char commit SHA for a ref, then exit")
    parser.add_argument("--main", help="commit or ref of the main build")
    parser.add_argument("--release", help="commit or tag of the release build")
    parser.add_argument("--base", help="commit or ref of the baseline build (candidate-only comparison)")
    parser.add_argument("--candidate", help="commit or ref of the candidate build (candidate-only comparison)")
    args = parser.parse_args()
    if args.resolve is not None:
        print(resolve_commit(args.repo, args.resolve))
        return
    if args.buffon is None:
        raise SystemExit("--buffon is required unless --resolve is used")
    comparison, specs = select_builds(args)
    resolved = [(build, resolve_commit(args.repo, ref)) for build, ref in specs]
    if comparison == "candidate" and resolved[0][1] == resolved[1][1]:
        raise SystemExit(f"base and candidate resolve to the same commit ({resolved[0][1]})")
    arms = args.buffon / "arms"
    for build, commit in resolved:
        tree = git(args.repo, "rev-parse", "--verify", "--end-of-options", f"{commit}^{{tree}}")
        pin = dict(line.split("=", 1) for line in git(args.repo, "show", f"{commit}:.upstream/pin").splitlines() if "=" in line and not line.startswith("#"))
        if "package_version" not in pin:
            raise SystemExit(f"{commit}:.upstream/pin has no package_version")
        base, extensions = f"pig-{build}", f"pig-{build}-ts"
        for name, source, text in (
            (base, "pig-tip", build_manifest((arms / "pig-tip" / "arm.toml").read_text(), base, commit, tree, pin["package_version"], comparison=comparison)),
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
