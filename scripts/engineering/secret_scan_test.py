# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
"""A secret that is gone from HEAD is still found, and is not printed."""
import pathlib
import shutil
import subprocess
import sys
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
SCAN = ROOT / 'scripts/engineering/secret_scan.py'
BINARY = ROOT / '.tmp/engineering/bin/gitleaks'


class HistoryScanTests(unittest.TestCase):
    def test_finds_a_secret_removed_from_head_without_printing_it(self):
        # Built in pieces so this source file is not itself a finding.
        token = 'xox' + 'b-' + '123456789012' + '-' + '123456789012' + '-' + 'abcdefghijklmnopqrstuvwx'
        with tempfile.TemporaryDirectory(prefix='secret-scan ') as directory:
            repo = pathlib.Path(directory)
            shutil.copyfile(ROOT / '.gitleaks.toml', repo / '.gitleaks.toml')
            git = ['git', '-c', 'user.email=scan@example.com', '-c', 'user.name=scan', '-C', str(repo)]
            subprocess.run([*git, 'init', '-q'], check=True)
            subprocess.run([*git, 'commit', '-q', '--allow-empty', '-m', 'init'], check=True)
            (repo / 'note.txt').write_text('bot=' + token + '\n')
            subprocess.run([*git, 'add', 'note.txt'], check=True)
            subprocess.run([*git, 'commit', '-q', '-m', 'add'], check=True)
            subprocess.run([*git, 'rm', '-q', 'note.txt'], check=True)
            subprocess.run([*git, 'commit', '-q', '-m', 'remove'], check=True)
            self.assertEqual(subprocess.run([*git, 'grep', '-l', 'xox'], capture_output=True).returncode, 1)
            result = subprocess.run(
                [sys.executable, '-B', str(SCAN), '--root', str(repo), '--gitleaks', str(BINARY)],
                capture_output=True, text=True)
        combined = result.stdout + result.stderr
        self.assertNotEqual(result.returncode, 0, combined)
        self.assertNotIn(token, combined)
        self.assertIn('leaks found', combined)


if __name__ == '__main__':
    unittest.main()
