# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
"""Scan full git history with the pinned gitleaks binary. Findings fail."""
import argparse
import pathlib
import shutil
import subprocess
import sys

import provision

ROOT = pathlib.Path(__file__).resolve().parents[2]
ENV = {'PATH': '/usr/bin:/bin', 'LANG': 'C', 'GIT_CONFIG_NOSYSTEM': '1',
       'GIT_CONFIG_GLOBAL': '/dev/null', 'GIT_OPTIONAL_LOCKS': '0'}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--root', type=pathlib.Path, default=ROOT)
    parser.add_argument('--gitleaks', type=pathlib.Path, help='explicit binary; defaults to gitleaks on PATH')
    args = parser.parse_args()
    try:
        root = args.root.resolve()
        selected = args.gitleaks or shutil.which('gitleaks')
        provision.require(selected, 'gitleaks missing; explicitly provision it and put it on PATH')
        binary = pathlib.Path(selected).resolve()
        artifact = provision.read_policy(ROOT)[2]['tools']['gitleaks']
        provision.check_binary(binary, artifact['platforms'][provision.host_platform()]['executable_sha256'],
                               artifact['version'], 'version')
        config = root / '.gitleaks.toml'
        provision.require(config.is_file(), '.gitleaks.toml is required')
        # `git log -p --full-history --all` is gitleaks' own git scan. No
        # --log-opts, so a secret removed from HEAD is still visible.
        result = subprocess.run(
            [str(binary), 'git', '--no-banner', '--no-color', '--redact=100',
             '--config', str(config), str(root)],
            cwd=root, env=ENV, text=True, timeout=600)
        if result.stdout:
            sys.stdout.write(result.stdout)
        if result.stderr:
            sys.stderr.write(result.stderr)
        if result.returncode != 0:
            sys.exit(result.returncode)
    except subprocess.TimeoutExpired:
        sys.exit('secret-scan: gitleaks exceeded 10 minutes')
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        sys.exit(f'secret-scan: {error}')


if __name__ == '__main__':
    main()
