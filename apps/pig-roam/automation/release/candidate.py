# SPDX-License-Identifier: MIT
"""Package staged bytes and assemble a closed, independently verifiable release set."""

import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import sys
import tarfile
import urllib.parse
import zipfile

TARGETS = ('source', 'linux-amd64', 'linux-arm64', 'darwin-amd64', 'darwin-arm64',
           'windows-amd64', 'windows-arm64', 'android-arm64')
REPORTS = ('spdx.json', 'cyclonedx.json', 'grype.sarif', 'inventory.json', 'licenses.csv')


def digest(path):
    if not path.is_file() or path.is_symlink() or not path.stat().st_size:
        raise ValueError(f'missing or invalid candidate file: {path}')
    with path.open('rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def sums(root, names):
    return ''.join(f'{digest(root / name)}  {name}\n' for name in sorted(names))


def assets(version, target):
    base = f'pig-roam-{version}-{target}'
    if target == 'source':
        return [base + '.tar.gz', 'install.sh', 'install.ps1']
    if target.startswith('windows-'):
        return [base + '.zip', base + '-setup.exe']
    names = [base + '.tar.gz']
    if target.startswith('darwin-'):
        names.append(base + '.dmg')
    return names


def package(version, target):
    root = Path('out')
    root.mkdir(exist_ok=True)
    names = assets(version, target)
    archive = root / names[0]
    if target == 'source':
        missing = [name for name in names[1:] if not (root / name).exists()]
        if missing:
            prefix = f'pig-roam-{version}-source/'
            with tarfile.open(archive) as tar:
                for name in missing:
                    member = tar.getmember(prefix + name)
                    data = tar.extractfile(member)
                    if data is None:
                        raise ValueError(f'missing {name} in {archive}')
                    (root / name).write_bytes(data.read())
    stage = Path('stage')
    if target != 'source':
        win = target.startswith('windows-')
        ext = '.exe' if win else ''
        required = ['LICENSE', 'NOTICE', 'THIRD_PARTY_NOTICES.md', 'pig-roam-cli' + ext]
        if target != 'android-arm64':
            required.append('pig-roam' + ext)
        if target.startswith('linux-'):
            required += ['pig-roam.desktop', 'pig-roam.png']
        if win:
            shutil.copyfile('installer/PiGRoamSetup.exe', stage / 'PiGRoamSetup.exe')
            shutil.move('installer/PiGRoamSetup.exe', root / names[1])
        if target.startswith('darwin-'):
            required.append('PiG Roam.app/Contents/MacOS/PiG Roam')
            shutil.move(stage / 'PiGRoam.dmg', root / names[1])
        for name in required:
            digest(stage / name)
        base = f'pig-roam-{version}-{target}'
        if win:
            with zipfile.ZipFile(archive, 'w', zipfile.ZIP_DEFLATED) as z:
                for file in sorted(stage.rglob('*')):
                    if file.is_file():
                        z.write(file, Path(base) / file.relative_to(stage))
        else:
            with tarfile.open(archive, 'w:gz') as tar:
                tar.add(stage, arcname=base)
    (root / 'CHECKSUMS').write_text(sums(root, names), encoding='ascii', newline='\n')


def verify(root, version, target):
    names = assets(version, target)
    if (root / 'CHECKSUMS').read_bytes() != sums(root, names).encode():
        raise ValueError(f'checksum mismatch: {target}')
    return names


def evidence(version, target, names):
    return ([name + '.sigstore.json' for name in names] +
            [f'pig-roam-{version}-{target}.{report}' for report in REPORTS])


def assemble(version):
    dest = Path('release')
    dest.mkdir()
    archives = []
    binaries = {}
    for target in TARGETS:
        root = Path('inputs') / ('pig-roam-candidate-' + target)
        names = verify(root, version, target)
        archives.extend(names)
        reports = evidence(version, target, names)
        if (root / 'EVIDENCE-SHA256SUMS').read_bytes() != sums(root, reports).encode():
            raise ValueError(f'evidence checksum mismatch: {target}')
        for item in names + reports:
            shutil.copyfile(root / item, dest / item)
        if target != 'source':
            tag = urllib.parse.quote(f'apps/pig-roam/v{version}', safe='')
            binaries[target.replace('-', '/')] = {
                'url': f'https://github.com/Pi-in-Go/PiG/releases/download/{tag}/{names[0]}',
                'sha256': digest(dest / names[0]),
            }
    (dest / 'SHA256SUMS').write_text(sums(dest, archives))
    manifest = {'version': version, 'packageName': 'pig-roam', 'binaries': binaries}
    (dest / 'update.json').write_text(json.dumps(manifest, indent=2, sort_keys=True) + '\n')


def main():
    operation, version, *args = sys.argv[1:]
    if not re.fullmatch(r'\d+\.\d+\.\d+(?:-[A-Za-z0-9]+(?:[.-][A-Za-z0-9]+)*)?', version, re.ASCII):
        raise SystemExit('Expected a version like 0.2.0 or 0.2.0-rc.1')
    if operation == 'assemble':
        assemble(version)
        return
    target, = args
    if target not in TARGETS:
        raise SystemExit('Unknown platform')
    if operation == 'package':
        package(version, target)
        return
    names = verify(Path('out'), version, target)
    if operation == 'extract':
        archive = Path('out') / names[0]
        if archive.suffix == '.zip':
            with zipfile.ZipFile(archive) as z:
                z.extractall('scan')
        else:
            with tarfile.open(archive) as tar:
                tar.extractall('scan', filter='data')
        with open(os.environ['GITHUB_OUTPUT'], 'a') as out:
            print('archive=' + str(archive), file=out)
    elif operation == 'bundle':
        for name in names:
            shutil.copyfile(os.environ['BUNDLE'], Path('out') / (name + '.sigstore.json'))
        reports = evidence(version, target, names)
        Path('out/EVIDENCE-SHA256SUMS').write_text(sums(Path('out'), reports), encoding='ascii')
    else:
        raise SystemExit('Unknown operation')


if __name__ == '__main__':
    main()
