# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
"""Fail when a production npm advisory is high or critical."""
import argparse
import pathlib
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parents[2]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--directory', type=pathlib.Path, default=ROOT / 'frontend')
    args = parser.parse_args()
    directory = args.directory.resolve()
    if not (directory / 'package-lock.json').is_file():
        sys.exit(f'frontend-audit: {directory} has no package-lock.json')
    try:
        result = subprocess.run(
            ['npm', 'audit', '--omit=dev', '--audit-level=high'],
            cwd=directory, timeout=180)
    except subprocess.TimeoutExpired:
        sys.exit('frontend-audit: npm audit exceeded 3 minutes')
    except OSError as error:
        sys.exit(f'frontend-audit: {error}')
    sys.exit(result.returncode)


if __name__ == '__main__':
    main()
